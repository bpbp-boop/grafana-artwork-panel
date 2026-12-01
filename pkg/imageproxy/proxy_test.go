package imageproxy

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/boden/grafana-artwork-panel/pkg/artwork"
	"github.com/boden/grafana-artwork-panel/pkg/cache"
	"github.com/boden/grafana-artwork-panel/pkg/netguard"
	"github.com/boden/grafana-artwork-panel/pkg/providers"
)

type testResolver struct{ target string }

func (r *testResolver) Get(context.Context, string, string) (artwork.Artwork, error) {
	item := artwork.Artwork{Key: "test:1", Provider: "test", ProviderID: "1", Title: "Test", ArtistCountries: []string{}, ArtistRegions: []string{}, WorkTypes: []string{}, Media: []string{}, Subjects: []string{}, RawTags: []artwork.NamespacedTag{}, Places: []string{}, Styles: []string{}, SourceURL: "https://museum.example/1", Attribution: "Test", Image: artwork.ImageDescriptor{Kind: artwork.ImageDirect, ProviderAssetID: "1"}}
	item.Image.SetUpstreamURL(r.target)
	return item, nil
}
func (r *testResolver) ResolveImage(_ context.Context, _ string, item artwork.Artwork, _ providers.ImageSize) (providers.ImageRequest, error) {
	parsed, _ := url.Parse(item.Image.UpstreamURL())
	return providers.ImageRequest{URL: parsed, AllowedHosts: []string{"127.0.0.1"}}, nil
}
func testProxy(t *testing.T, target string, max int64) *Proxy {
	t.Helper()
	guard, client, err := netguard.New(netguard.Options{AllowedHosts: []string{"127.0.0.1"}, AllowHTTP: true, AllowPrivateIPs: true, TotalTimeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	return &Proxy{resolver: &testResolver{target: target}, guard: guard, client: client, maxBytes: max, cache: cache.New[string, Response](8, 1024, time.Minute, func(response Response) int64 { return int64(len(response.Body)) })}
}
func TestProxyValidatesMIMEBytesSizeAndRedirects(t *testing.T) {
	png := append([]byte("\x89PNG\r\n\x1a\n"), []byte{0, 0, 0, 0, 0, 0, 0, 0}...)
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/ok":
			writer.Header().Set("Content-Type", "image/png")
			writer.Write(png)
		case "/html":
			writer.Header().Set("Content-Type", "image/jpeg")
			writer.Write([]byte("<html>not an image</html>"))
		case "/wrong":
			writer.Header().Set("Content-Type", "image/jpeg")
			writer.Write(png)
		case "/binary":
			writer.Header().Set("Content-Type", "image/jpeg")
			writer.Write([]byte("\x00\x01\x02\x03\x04\x05\x06\x07\x08\x09\x0a\x0b\x0c"))
		case "/big":
			writer.Header().Set("Content-Type", "image/png")
			writer.Write(append(png, make([]byte, 64)...))
		case "/redirect":
			http.Redirect(writer, request, "http://example.com/trap", http.StatusFound)
		}
	}))
	defer server.Close()
	tests := []struct {
		path      string
		max       int64
		wantError bool
	}{{"/ok", 64, false}, {"/html", 64, true}, {"/wrong", 64, true}, {"/binary", 64, true}, {"/big", 20, true}, {"/redirect", 64, true}}
	for _, test := range tests {
		t.Run(test.path, func(t *testing.T) {
			proxy := testProxy(t, server.URL+test.path, test.max)
			response, err := proxy.Fetch(context.Background(), "test", "1", providers.ImageSize{Width: 100, Fit: "contain"})
			if (err != nil) != test.wantError {
				t.Fatalf("error=%v, wantError=%v", err, test.wantError)
			}
			if !test.wantError && (response.ContentType != "image/png" || response.ETag == "" || len(response.Body) == 0) {
				t.Fatalf("invalid proxy response: %#v", response)
			}
		})
	}
}
func TestProxyCoalescesAndCaches(t *testing.T) {
	png := append([]byte("\x89PNG\r\n\x1a\n"), []byte{0, 0, 0, 0, 0, 0, 0, 0}...)
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		time.Sleep(20 * time.Millisecond)
		writer.Header().Set("Content-Type", "image/png")
		writer.Write(png)
	}))
	defer server.Close()
	proxy := testProxy(t, server.URL, 64)
	const workers = 8
	var group sync.WaitGroup
	group.Add(workers)
	for range workers {
		go func() {
			defer group.Done()
			if _, err := proxy.Fetch(context.Background(), "test", "1", providers.ImageSize{Width: 100, Fit: "contain"}); err != nil {
				t.Errorf("Fetch: %v", err)
			}
		}()
	}
	group.Wait()
	if requests.Load() != 1 {
		t.Fatalf("upstream received %d requests", requests.Load())
	}
	if _, err := proxy.Fetch(context.Background(), "test", "1", providers.ImageSize{Width: 100, Fit: "contain"}); err != nil {
		t.Fatal(err)
	}
	if requests.Load() != 1 {
		t.Fatal("cached request reached upstream")
	}
}
func TestProductionURLValidationFailsClosed(t *testing.T) {
	allowed := []string{"images.metmuseum.org"}
	for _, raw := range []string{"http://images.metmuseum.org/a.jpg", "https://127.0.0.1/a.jpg", "https://evil.example/a.jpg", "https://images.metmuseum.org.evil.example/a.jpg", "https://user@images.metmuseum.org/a.jpg"} {
		if err := ValidateResolvedURL(raw, allowed); err == nil {
			t.Errorf("unsafe URL accepted: %s", raw)
		}
	}
	if err := ValidateResolvedURL("https://images.metmuseum.org/a.jpg", allowed); err != nil {
		t.Fatal(err)
	}
}
