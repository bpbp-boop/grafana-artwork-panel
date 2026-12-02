// Package imageproxy securely fetches and caches provider-owned image assets.
package imageproxy

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/boden/grafana-artwork-panel/pkg/artwork"
	"github.com/boden/grafana-artwork-panel/pkg/cache"
	"github.com/boden/grafana-artwork-panel/pkg/netguard"
	"github.com/boden/grafana-artwork-panel/pkg/observability"
	"github.com/boden/grafana-artwork-panel/pkg/providers"
)

const DefaultMaxBytes int64 = 25 << 20
const DefaultCacheBytes int64 = 256 << 20

type Resolver interface {
	Get(context.Context, string, string) (artwork.Artwork, error)
	ResolveImage(context.Context, string, artwork.Artwork, providers.ImageSize) (providers.ImageRequest, error)
}
type Response struct {
	Body         []byte
	ContentType  string
	ETag         string
	CacheControl string
}
type Metrics struct {
	Requests, Failures, Bytes, Coalesced uint64
	Cache                                cache.Stats
}
type Proxy struct {
	resolver  Resolver
	guard     *netguard.Guard
	client    *http.Client
	cache     *cache.Cache[string, Response]
	coalescer cache.Coalescer[Response]
	maxBytes  int64
	requests  atomic.Uint64
	failures  atomic.Uint64
	bytes     atomic.Uint64
	coalesced atomic.Uint64
}

type Options struct {
	CacheBytes       int64
	CacheEntries     int
	CacheTTL         time.Duration
	MaxResponseBytes int64
	AllowedHosts     []string
}

func New(resolver Resolver, options Options) (*Proxy, error) {
	if resolver == nil {
		return nil, fmt.Errorf("image resolver is required")
	}
	if options.CacheBytes <= 0 {
		options.CacheBytes = DefaultCacheBytes
	}
	if options.CacheEntries <= 0 {
		options.CacheEntries = 2048
	}
	if options.CacheTTL <= 0 {
		options.CacheTTL = 24 * time.Hour
	}
	if options.MaxResponseBytes <= 0 {
		options.MaxResponseBytes = DefaultMaxBytes
	}
	guard, client, err := netguard.New(netguard.Options{AllowedHosts: options.AllowedHosts, TotalTimeout: 20 * time.Second})
	if err != nil {
		return nil, err
	}
	return &Proxy{resolver: resolver, guard: guard, client: client, maxBytes: options.MaxResponseBytes, cache: cache.New[string, Response](options.CacheEntries, options.CacheBytes, options.CacheTTL, func(response Response) int64 { return int64(len(response.Body)) })}, nil
}
func (p *Proxy) Fetch(ctx context.Context, provider, id string, size providers.ImageSize) (Response, error) {
	p.requests.Add(1)
	if provider == "" || id == "" {
		p.failures.Add(1)
		observability.ObserveImageFailure(metricProvider(provider), "invalid_request")
		return Response{}, fmt.Errorf("provider and artwork ID are required")
	}
	if err := validateSize(size); err != nil {
		p.failures.Add(1)
		observability.ObserveImageFailure(metricProvider(provider), "invalid_request")
		return Response{}, err
	}
	key := provider + ":" + id + ":" + strconv.Itoa(size.Width) + ":" + strconv.Itoa(size.Height) + ":" + size.Fit
	if hit, ok := p.cache.Get(key); ok {
		observability.ObserveCache("image", "hit")
		return hit, nil
	}
	observability.ObserveCache("image", "miss")
	response, err, shared := p.coalescer.Do(ctx, key, func(callContext context.Context) (Response, error) {
		if hit, ok := p.cache.Get(key); ok {
			observability.ObserveCache("image", "hit")
			return hit, nil
		}
		item, err := p.resolver.Get(callContext, provider, id)
		if err != nil {
			p.observeCandidateFailure(provider, "metadata")
			return Response{}, fmt.Errorf("resolve artwork metadata: %w", err)
		}
		request, err := p.resolver.ResolveImage(callContext, provider, item, size)
		if err != nil {
			p.observeCandidateFailure(provider, "resolution")
			return Response{}, fmt.Errorf("resolve provider image: %w", err)
		}
		result, err := p.download(callContext, request)
		if err != nil {
			p.observeCandidateFailure(provider, imageFailureReason(err))
			return Response{}, err
		}
		observability.ObserveImageBytes(provider, len(result.Body))
		before := p.cache.Stats().Evictions
		if !p.cache.Set(key, result) {
			observability.ObserveCache("image", "rejected")
		} else if after := p.cache.Stats().Evictions; after > before {
			observability.ObserveCacheN("image", "eviction", after-before)
		}
		return result, nil
	})
	if shared {
		p.coalesced.Add(1)
	}
	if err != nil {
		p.failures.Add(1)
		return Response{}, err
	}
	return response, nil
}
func (p *Proxy) observeCandidateFailure(provider, reason string) {
	observability.ObserveImageFailure(metricProvider(provider), reason)
	observability.ObserveQuarantine(metricProvider(provider))
}

func metricProvider(provider string) string {
	if provider == "" {
		return "unknown"
	}
	return provider
}

func imageFailureReason(err error) string {
	text := strings.ToLower(err.Error())
	switch {
	case strings.Contains(text, "size limit"), strings.Contains(text, "exceeds"):
		return "size"
	case strings.Contains(text, "content type"), strings.Contains(text, "mime"), strings.Contains(text, "truncated"):
		return "mime"
	case strings.Contains(text, "redirect"), strings.Contains(text, "host"), strings.Contains(text, "scheme"), strings.Contains(text, "url"):
		return "security"
	case strings.Contains(text, "http "):
		return "upstream_status"
	default:
		return "transport"
	}
}
func (p *Proxy) download(ctx context.Context, image providers.ImageRequest) (Response, error) {
	if err := p.guard.ValidateURL(image.URL); err != nil {
		return Response{}, err
	}
	allowed := make(map[string]struct{}, len(image.AllowedHosts))
	for _, host := range image.AllowedHosts {
		allowed[strings.ToLower(strings.TrimSuffix(host, "."))] = struct{}{}
	}
	if _, ok := allowed[strings.ToLower(image.URL.Hostname())]; !ok {
		return Response{}, fmt.Errorf("provider did not allow image host")
	}
	client := *p.client
	client.CheckRedirect = func(request *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return fmt.Errorf("too many image redirects")
		}
		if err := p.guard.ValidateURL(request.URL); err != nil {
			return err
		}
		if _, ok := allowed[strings.ToLower(request.URL.Hostname())]; !ok {
			return fmt.Errorf("redirect host is not allowed by provider")
		}
		return nil
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, image.URL.String(), nil)
	if err != nil {
		return Response{}, err
	}
	request.Header.Set("Accept", "image/avif,image/webp,image/jpeg,image/png,image/gif;q=0.8")
	for key, values := range image.Headers {
		if len(values) == 1 && values[0] == "" {
			request.Header[key] = []string{""}
			continue
		}
		request.Header.Del(key)
		for _, value := range values {
			request.Header.Add(key, value)
		}
	}
	upstream, err := client.Do(request)
	if err != nil {
		return Response{}, fmt.Errorf("image request failed: %w", err)
	}
	defer upstream.Body.Close()
	if upstream.StatusCode < 200 || upstream.StatusCode >= 300 {
		return Response{}, fmt.Errorf("image provider returned HTTP %d", upstream.StatusCode)
	}
	if upstream.ContentLength > p.maxBytes {
		return Response{}, fmt.Errorf("image exceeds response size limit")
	}
	declared, _, _ := mime.ParseMediaType(upstream.Header.Get("Content-Type"))
	if !allowedMIME(declared) {
		return Response{}, fmt.Errorf("provider returned unsupported image content type")
	}
	body, err := io.ReadAll(io.LimitReader(upstream.Body, p.maxBytes+1))
	if err != nil {
		return Response{}, fmt.Errorf("read image response: %w", err)
	}
	if int64(len(body)) > p.maxBytes {
		return Response{}, fmt.Errorf("image exceeds response size limit")
	}
	if len(body) < 12 {
		return Response{}, fmt.Errorf("image response is truncated")
	}
	detected := http.DetectContentType(body[:min(len(body), 512)])
	if !mimeCompatible(declared, detected) {
		return Response{}, fmt.Errorf("image payload content type mismatch")
	}
	sum := sha256.Sum256(body)
	p.bytes.Add(uint64(len(body)))
	return Response{Body: body, ContentType: declared, ETag: `"` + hex.EncodeToString(sum[:]) + `"`, CacheControl: "public, max-age=86400, stale-while-revalidate=3600"}, nil
}
func (p *Proxy) Metrics() Metrics {
	return Metrics{Requests: p.requests.Load(), Failures: p.failures.Load(), Bytes: p.bytes.Load(), Coalesced: p.coalesced.Load(), Cache: p.cache.Stats()}
}
func validateSize(size providers.ImageSize) error {
	if size.Width < 0 || size.Height < 0 || size.Width > 4096 || size.Height > 4096 {
		return fmt.Errorf("image dimensions must be between 0 and 4096")
	}
	if size.Fit == "" {
		size.Fit = "contain"
	}
	if size.Fit != "contain" && size.Fit != "cover" && size.Fit != "natural" {
		return fmt.Errorf("invalid image fit")
	}
	return nil
}
func allowedMIME(value string) bool {
	switch strings.ToLower(value) {
	case "image/jpeg", "image/jpg", "image/png", "image/webp", "image/gif", "image/avif":
		return true
	}
	return false
}
func mimeCompatible(declared, detected string) bool {
	declared = strings.ToLower(declared)
	detected = strings.ToLower(detected)
	if declared == "image/jpg" {
		declared = "image/jpeg"
	}
	if declared == detected {
		return true
	}
	return declared == "image/avif" && detected == "application/octet-stream"
}
func min(left, right int) int {
	if left < right {
		return left
	}
	return right
}

// ValidateResolvedURL applies the production URL policy and is exposed for security tests.
func ValidateResolvedURL(raw string, allowedHosts []string) error {
	target, err := url.Parse(raw)
	if err != nil {
		return err
	}
	guard, _, err := netguard.New(netguard.Options{AllowedHosts: allowedHosts})
	if err != nil {
		return err
	}
	return guard.ValidateURL(target)
}
