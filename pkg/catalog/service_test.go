package catalog

import (
	"context"
	"fmt"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/boden/grafana-artwork-panel/pkg/artwork"
	"github.com/boden/grafana-artwork-panel/pkg/providers"
)

type mutableProvider struct {
	records     []artwork.Artwork
	getCalls    int
	searchCalls int
}

func (provider *mutableProvider) ID() string          { return "test" }
func (provider *mutableProvider) DisplayName() string { return "Test Museum" }
func (provider *mutableProvider) Capabilities() providers.Capabilities {
	return providers.Capabilities{}
}
func (provider *mutableProvider) Search(context.Context, artwork.Filter, providers.Cursor) (providers.Page, error) {
	provider.searchCalls++
	return providers.Page{Artworks: append([]artwork.Artwork(nil), provider.records...)}, nil
}
func (provider *mutableProvider) Get(context.Context, string) (artwork.Artwork, error) {
	provider.getCalls++
	return artwork.Artwork{}, fmt.Errorf("unexpected direct provider lookup")
}
func (provider *mutableProvider) ResolveImage(context.Context, artwork.Artwork, providers.ImageSize) (providers.ImageRequest, error) {
	return providers.ImageRequest{URL: &url.URL{}}, nil
}

func TestCreateReusesPinnedSnapshotUntilExpiry(t *testing.T) {
	adapter := &mutableProvider{records: []artwork.Artwork{catalogArtwork("1")}}
	registry, err := providers.NewRegistry(adapter)
	if err != nil {
		t.Fatal(err)
	}
	service := New(registry)
	filter := artwork.Filter{Providers: []string{"test"}, CatalogLimit: 10}
	first, err := service.Create(context.Background(), filter)
	if err != nil {
		t.Fatal(err)
	}
	second, err := service.Create(context.Background(), filter)
	if err != nil {
		t.Fatal(err)
	}
	if first.ID != second.ID {
		t.Fatalf("unchanged catalog changed snapshot ID: %q != %q", first.ID, second.ID)
	}
	if adapter.searchCalls != 1 {
		t.Fatalf("cached catalog made %d provider searches; want 1", adapter.searchCalls)
	}

	adapter.records = append(adapter.records, catalogArtwork("2"))
	// Simulate expiry/eviction of the pinned snapshot. The fingerprint index may
	// briefly outlive it, which must safely fall back to a fresh provider build.
	service.snapshots.Delete(first.ID)
	changed, err := service.Create(context.Background(), filter)
	if err != nil {
		t.Fatal(err)
	}
	if changed.ID == first.ID || changed.Total() != 2 {
		t.Fatalf("changed catalog reused stale snapshot: id=%q total=%d", changed.ID, changed.Total())
	}
}

func TestPreviewReusesPinnedSnapshot(t *testing.T) {
	adapter := &mutableProvider{records: []artwork.Artwork{catalogArtwork("1"), catalogArtwork("2")}}
	registry, err := providers.NewRegistry(adapter)
	if err != nil {
		t.Fatal(err)
	}
	service := New(registry)
	filter := artwork.Filter{Providers: []string{"test"}, CatalogLimit: 10}
	if _, err := service.Create(context.Background(), filter); err != nil {
		t.Fatal(err)
	}
	preview, err := service.Preview(context.Background(), filter, 1)
	if err != nil {
		t.Fatal(err)
	}
	if adapter.searchCalls != 1 || preview.EligibleCount != 2 || len(preview.Samples) != 1 {
		t.Fatalf("cached preview = calls %d, count %d, samples %d", adapter.searchCalls, preview.EligibleCount, len(preview.Samples))
	}
}

type gatedProvider struct {
	id      string
	started *atomic.Int32
	release chan struct{}
	once    *sync.Once
}

func (provider *gatedProvider) ID() string          { return provider.id }
func (provider *gatedProvider) DisplayName() string { return provider.id }
func (provider *gatedProvider) Capabilities() providers.Capabilities {
	return providers.Capabilities{}
}
func (provider *gatedProvider) Search(ctx context.Context, _ artwork.Filter, _ providers.Cursor) (providers.Page, error) {
	if provider.started.Add(1) == 2 {
		provider.once.Do(func() { close(provider.release) })
	}
	select {
	case <-provider.release:
		return providers.Page{Artworks: []artwork.Artwork{catalogArtworkFor(provider.id, "1")}}, nil
	case <-ctx.Done():
		return providers.Page{}, ctx.Err()
	}
}
func (provider *gatedProvider) Get(context.Context, string) (artwork.Artwork, error) {
	return artwork.Artwork{}, fmt.Errorf("unexpected direct provider lookup")
}
func (provider *gatedProvider) ResolveImage(context.Context, artwork.Artwork, providers.ImageSize) (providers.ImageRequest, error) {
	return providers.ImageRequest{URL: &url.URL{}}, nil
}

func TestBuildFetchesProviderPagesConcurrently(t *testing.T) {
	var started atomic.Int32
	var once sync.Once
	release := make(chan struct{})
	first := &gatedProvider{id: "first", started: &started, release: release, once: &once}
	second := &gatedProvider{id: "second", started: &started, release: release, once: &once}
	registry, err := providers.NewRegistry(first, second)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	snapshot, err := New(registry).Create(ctx, artwork.Filter{Providers: []string{"first", "second"}, CatalogLimit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Total() != 2 || started.Load() != 2 {
		t.Fatalf("concurrent build returned %d artworks after %d searches", snapshot.Total(), started.Load())
	}
}

type subjectProvider struct{ searches [][]string }

func (provider *subjectProvider) ID() string          { return "met" }
func (provider *subjectProvider) DisplayName() string { return "Subjects" }
func (provider *subjectProvider) Capabilities() providers.Capabilities {
	return providers.Capabilities{}
}
func (provider *subjectProvider) Search(_ context.Context, filter artwork.Filter, _ providers.Cursor) (providers.Page, error) {
	provider.searches = append(provider.searches, append([]string(nil), filter.Subjects...))
	item := catalogArtworkFor(provider.ID(), filter.Subjects[0])
	item.Subjects = nil
	return providers.Page{Artworks: []artwork.Artwork{item}}, nil
}
func (provider *subjectProvider) Get(context.Context, string) (artwork.Artwork, error) {
	return artwork.Artwork{}, fmt.Errorf("unexpected direct provider lookup")
}
func (provider *subjectProvider) ResolveImage(context.Context, artwork.Artwork, providers.ImageSize) (providers.ImageRequest, error) {
	return providers.ImageRequest{URL: &url.URL{}}, nil
}

func TestBuildUnionsIndependentSubjectSearches(t *testing.T) {
	adapter := &subjectProvider{}
	registry, err := providers.NewRegistry(adapter)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := New(registry).Create(context.Background(), artwork.Filter{Providers: []string{adapter.ID()}, Subjects: []string{"landscape", "maritime"}, CatalogLimit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Total() != 2 || len(adapter.searches) != 2 {
		t.Fatalf("subject union returned %d artworks from searches %#v", snapshot.Total(), adapter.searches)
	}
	for _, subjects := range adapter.searches {
		if len(subjects) != 1 {
			t.Fatalf("combined upstream subject search: %#v", subjects)
		}
	}
}

func TestImageMetadataRequiresRecentCatalogAdmission(t *testing.T) {
	adapter := &mutableProvider{records: []artwork.Artwork{catalogArtwork("1")}}
	registry, err := providers.NewRegistry(adapter)
	if err != nil {
		t.Fatal(err)
	}
	service := New(registry)
	if _, err := service.Get(context.Background(), "test", "1"); err == nil {
		t.Fatal("uncatalogued provider object was accepted for image resolution")
	}
	if adapter.getCalls != 0 {
		t.Fatalf("uncatalogued object triggered %d provider lookups", adapter.getCalls)
	}
	if _, err := service.Create(context.Background(), artwork.Filter{Providers: []string{"test"}, CatalogLimit: 10}); err != nil {
		t.Fatal(err)
	}
	item, err := service.Get(context.Background(), "test", "1")
	if err != nil || item.Key != "test:1" {
		t.Fatalf("catalogued object was not available: item=%q err=%v", item.Key, err)
	}
}

func TestRefreshPreservesSnapshotIDWhenRevisionUnchanged(t *testing.T) {
	adapter := &mutableProvider{records: []artwork.Artwork{catalogArtwork("1"), catalogArtwork("2")}}
	registry, err := providers.NewRegistry(adapter)
	if err != nil {
		t.Fatal(err)
	}
	service := New(registry)
	filter := artwork.Filter{Providers: []string{"test"}, CatalogLimit: 10}
	initial, err := service.Create(context.Background(), filter)
	if err != nil {
		t.Fatal(err)
	}
	canonical, _ := filter.Canonical()
	service.refresh(canonical, initial.Fingerprint)
	after, err := service.Create(context.Background(), filter)
	if err != nil {
		t.Fatal(err)
	}
	if after.ID != initial.ID {
		t.Fatalf("refresh minted new snapshot ID %q != %q for unchanged revision", after.ID, initial.ID)
	}
}

func catalogArtwork(id string) artwork.Artwork {
	return catalogArtworkFor("test", id)
}

func catalogArtworkFor(provider, id string) artwork.Artwork {
	item := artwork.Artwork{
		Key:             artwork.NewKey(provider, id),
		Provider:        provider,
		ProviderID:      id,
		Title:           "Artwork " + id,
		ArtistCountries: []string{},
		ArtistRegions:   []string{},
		WorkTypes:       []string{"painting"},
		Media:           []string{},
		Subjects:        []string{},
		RawTags:         []artwork.NamespacedTag{},
		Places:          []string{},
		Styles:          []string{},
		PublicDomain:    artwork.Bool(true),
		SourceURL:       "https://museum.example/object/" + id,
		Attribution:     "Test Museum",
		Image:           artwork.ImageDescriptor{Kind: artwork.ImageDirect, ProviderAssetID: id},
	}
	item.Image.SetUpstreamURL("https://images.example/" + id + ".jpg")
	return item
}
