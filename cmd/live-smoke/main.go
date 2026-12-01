// Command live-smoke performs a deliberately small, opt-in check against the
// five production museum adapters. It is never invoked by the offline test target.
package main

import (
	"context"
	"flag"
	"fmt"
	"mime"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/boden/grafana-artwork-panel/internal/providerbundle"
	"github.com/boden/grafana-artwork-panel/pkg/artwork"
	"github.com/boden/grafana-artwork-panel/pkg/imageproxy"
	"github.com/boden/grafana-artwork-panel/pkg/providers"
)

const livePageSize = 5

type admittedResolver struct {
	registry *providers.Registry
	item     artwork.Artwork
	mu       sync.Mutex
	host     string
}

func (r *admittedResolver) Get(_ context.Context, provider, id string) (artwork.Artwork, error) {
	if provider != r.item.Provider || id != r.item.ProviderID {
		return artwork.Artwork{}, fmt.Errorf("artwork was not admitted by this smoke search")
	}
	return r.item, nil
}

func (r *admittedResolver) ResolveImage(ctx context.Context, provider string, item artwork.Artwork, size providers.ImageSize) (providers.ImageRequest, error) {
	request, err := r.registry.ResolveImage(ctx, provider, item, size)
	if err != nil {
		return providers.ImageRequest{}, err
	}
	r.mu.Lock()
	r.host = request.URL.Hostname()
	r.mu.Unlock()
	return request, nil
}

func (r *admittedResolver) imageHost() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.host
}

type result struct {
	provider       string
	id             string
	title          string
	searchRecords  int
	estimatedTotal int
	imageHost      string
	contentType    string
	imageBytes     int
}

func main() {
	live := flag.Bool("live", false, "confirm that real upstream API and image requests are intended")
	timeout := flag.Duration("timeout", 5*time.Minute, "overall live smoke deadline")
	flag.Parse()
	if !*live {
		fmt.Fprintln(os.Stderr, "live smoke is opt-in; run `mage LiveSmoke` or pass -live")
		os.Exit(2)
	}

	registry, err := providerbundle.NewRegistry()
	if err != nil {
		fmt.Fprintf(os.Stderr, "initialize default providers: %v\n", err)
		os.Exit(1)
	}
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()

	failed := false
	for _, id := range artwork.DefaultProviders {
		providerCtx, providerCancel := context.WithTimeout(ctx, 60*time.Second)
		providerResult, err := smoke(providerCtx, registry, id)
		providerCancel()
		if err != nil {
			failed = true
			fmt.Printf("provider=%s status=FAIL error=%q\n", id, compact(err.Error(), 240))
			continue
		}
		fmt.Printf("provider=%s status=PASS id=%s title=%q search_records=%d estimated_total=%d metadata=valid image_host=%s mime=%s bytes=%d\n",
			providerResult.provider,
			providerResult.id,
			compact(providerResult.title, 100),
			providerResult.searchRecords,
			providerResult.estimatedTotal,
			providerResult.imageHost,
			providerResult.contentType,
			providerResult.imageBytes,
		)
	}
	if failed {
		os.Exit(1)
	}
}

func smoke(ctx context.Context, registry *providers.Registry, id string) (result, error) {
	filter, err := (artwork.Filter{
		Providers:        []string{id},
		PublicDomainOnly: true,
		CatalogLimit:     livePageSize,
	}).Canonical()
	if err != nil {
		return result{}, fmt.Errorf("canonical filter: %w", err)
	}
	page, err := registry.Search(ctx, id, filter, providers.Cursor{})
	if err != nil {
		return result{}, fmt.Errorf("one-page search: %w", err)
	}
	if len(page.Artworks) == 0 {
		return result{}, fmt.Errorf("one-page search returned no normalized public-domain artwork")
	}
	searchItem := page.Artworks[0]
	if err := validateNormalized(id, searchItem, true); err != nil {
		return result{}, fmt.Errorf("search normalization: %w", err)
	}

	item, err := registry.Get(ctx, id, searchItem.ProviderID)
	if err != nil {
		return result{}, fmt.Errorf("metadata: %w", err)
	}
	if err := validateNormalized(id, item, false); err != nil {
		return result{}, fmt.Errorf("metadata normalization: %w", err)
	}
	if item.ProviderID != searchItem.ProviderID {
		return result{}, fmt.Errorf("metadata returned provider ID %q for search ID %q", item.ProviderID, searchItem.ProviderID)
	}

	resolver := &admittedResolver{registry: registry, item: searchItem}
	proxy, err := imageproxy.New(resolver, imageproxy.Options{
		CacheBytes:       32 << 20,
		CacheEntries:     1,
		CacheTTL:         time.Minute,
		MaxResponseBytes: imageproxy.DefaultMaxBytes,
		AllowedHosts:     providerbundle.ImageHosts(),
	})
	if err != nil {
		return result{}, fmt.Errorf("image proxy setup: %w", err)
	}
	image, err := proxy.Fetch(ctx, id, searchItem.ProviderID, providers.ImageSize{Width: 640, Height: 640, Fit: "contain"})
	if err != nil {
		return result{}, fmt.Errorf("image proxy: %w", err)
	}
	mediaType, _, err := mime.ParseMediaType(image.ContentType)
	if err != nil || !strings.HasPrefix(mediaType, "image/") {
		return result{}, fmt.Errorf("image proxy returned invalid MIME %q", image.ContentType)
	}
	if len(image.Body) == 0 || image.ETag == "" {
		return result{}, fmt.Errorf("image proxy returned incomplete response metadata")
	}
	host := resolver.imageHost()
	if host == "" {
		return result{}, fmt.Errorf("image resolver did not record an allowlisted host")
	}
	return result{
		provider:       id,
		id:             searchItem.ProviderID,
		title:          searchItem.Title,
		searchRecords:  len(page.Artworks),
		estimatedTotal: page.EstimatedTotal,
		imageHost:      host,
		contentType:    mediaType,
		imageBytes:     len(image.Body),
	}, nil
}

func validateNormalized(provider string, item artwork.Artwork, requirePublicDomain bool) error {
	if err := item.Validate(); err != nil {
		return err
	}
	if item.Provider != provider {
		return fmt.Errorf("provider is %q", item.Provider)
	}
	if requirePublicDomain && (item.PublicDomain == nil || !*item.PublicDomain) {
		return fmt.Errorf("default public-domain contract is not true")
	}
	source, err := url.Parse(item.SourceURL)
	if err != nil || source.Scheme != "https" || source.Hostname() == "" {
		return fmt.Errorf("source URL is not canonical HTTPS")
	}
	return nil
}

func compact(value string, limit int) string {
	value = strings.Join(strings.Fields(value), " ")
	if len(value) > limit {
		return value[:limit]
	}
	return value
}
