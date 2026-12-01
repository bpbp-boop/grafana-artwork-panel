package providers_test

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"sync"
	"testing"

	appdata "github.com/boden/grafana-artwork-panel/data"
	"github.com/boden/grafana-artwork-panel/pkg/artwork"
	"github.com/boden/grafana-artwork-panel/pkg/providers"
	"github.com/boden/grafana-artwork-panel/pkg/providers/artic"
	"github.com/boden/grafana-artwork-panel/pkg/providers/cleveland"
	"github.com/boden/grafana-artwork-panel/pkg/providers/met"
	"github.com/boden/grafana-artwork-panel/pkg/providers/smk"
	"github.com/boden/grafana-artwork-panel/pkg/providers/vam"
)

type fixtureClient struct {
	provider    string
	search, get json.RawMessage
	mu          sync.Mutex
	queries     []url.Values
}

func loadFixture(t *testing.T, provider string) *fixtureClient {
	t.Helper()
	raw, err := appdata.Files.ReadFile("provider-fixtures/" + provider + "/contract.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Search json.RawMessage `json:"search"`
		Get    json.RawMessage `json:"get"`
	}
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	return &fixtureClient{provider: provider, search: fixture.Search, get: fixture.Get}
}
func (c *fixtureClient) GetJSON(_ context.Context, path string, query url.Values, target any) error {
	c.mu.Lock()
	copyQuery := url.Values{}
	for key, values := range query {
		copyQuery[key] = append([]string(nil), values...)
	}
	c.queries = append(c.queries, copyQuery)
	c.mu.Unlock()
	useGet := false
	switch c.provider {
	case "cleveland":
		useGet = path != "/api/artworks/"
	case "smk":
		useGet = query.Get("object_number") != ""
	case "artic":
		useGet = !strings.HasSuffix(path, "/search")
	case "met":
		useGet = strings.Contains(path, "/objects/")
	case "vam":
		useGet = strings.Contains(path, "/museumobject/")
	}
	raw := c.search
	if useGet {
		raw = c.get
	}
	return json.Unmarshal(raw, target)
}
func TestProviderContract(t *testing.T) {
	tests := []struct {
		name, id, imageHost string
		new                 func(providers.JSONClient) providers.Provider
	}{{"cleveland", "123", "openaccess-cdn.clevelandart.org", func(client providers.JSONClient) providers.Provider { return cleveland.NewWithClient(client) }}, {"smk", "KMS1", "iip.smk.dk", func(client providers.JSONClient) providers.Provider { return smk.NewWithClient(client) }}, {"artic", "456", "www.artic.edu", func(client providers.JSONClient) providers.Provider { return artic.NewWithClient(client) }}, {"met", "789", "images.metmuseum.org", func(client providers.JSONClient) providers.Provider { return met.NewWithClient(client) }}, {"vam", "O123", "framemark.vam.ac.uk", func(client providers.JSONClient) providers.Provider { return vam.NewWithClient(client) }}}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			client := loadFixture(t, test.name)
			adapter := test.new(client)
			filter := artwork.Filter{PublicDomainOnly: true, CatalogLimit: 50}
			page, err := adapter.Search(context.Background(), filter, providers.Cursor{})
			if err != nil {
				t.Fatal(err)
			}
			if len(page.Artworks) != 1 {
				t.Fatalf("expected one normalized artwork, got %d", len(page.Artworks))
			}
			if page.Next != nil {
				t.Fatal("single-page fixture must terminate pagination")
			}
			item := page.Artworks[0]
			if item.Provider != test.name || item.ProviderID != test.id || item.Key != artwork.NewKey(test.name, test.id) {
				t.Fatalf("unstable identity: %#v", item)
			}
			if err := item.Validate(); err != nil {
				t.Fatal(err)
			}
			if item.PublicDomain == nil || !*item.PublicDomain {
				t.Fatal("fixture rights did not map to public domain")
			}
			if item.Rights == nil || item.Rights.Label == "" {
				t.Fatal("rights statement is required")
			}
			if len(item.WorkTypes) == 0 || item.SourceURL == "" || item.Attribution == "" {
				t.Fatal("required canonical metadata missing")
			}
			fetched, err := adapter.Get(context.Background(), test.id)
			if err != nil {
				t.Fatal(err)
			}
			if fetched.Key != item.Key {
				t.Fatalf("Get identity %q differs from Search %q", fetched.Key, item.Key)
			}
			image, err := adapter.ResolveImage(context.Background(), fetched, providers.ImageSize{Width: 1200, Fit: "contain"})
			if err != nil {
				t.Fatal(err)
			}
			if image.URL.Hostname() != test.imageHost {
				t.Fatalf("unexpected image host %q", image.URL.Hostname())
			}
			allowed := false
			for _, host := range image.AllowedHosts {
				allowed = allowed || host == test.imageHost
			}
			if !allowed {
				t.Fatal("resolved host absent from adapter allowlist")
			}
			encoded, err := json.Marshal(fetched)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(encoded), fetched.Image.UpstreamURL()) {
				t.Fatal("upstream image URL leaked through canonical JSON")
			}
			if len(client.queries) == 0 {
				t.Fatal("adapter made no fixture request")
			}
		})
	}
}
func TestCanonicalModelAllowsSparseOptionalMetadata(t *testing.T) {
	item := artwork.Artwork{Key: "example:1", Provider: "example", ProviderID: "1", Title: "Untitled", ArtistCountries: []string{}, ArtistRegions: []string{}, WorkTypes: []string{"painting"}, Media: []string{}, Subjects: []string{}, RawTags: []artwork.NamespacedTag{}, Places: []string{}, Styles: []string{}, SourceURL: "https://museum.example/object/1", Attribution: "Example Museum", Image: artwork.ImageDescriptor{Kind: artwork.ImageDirect, ProviderAssetID: "1"}}
	if err := item.Validate(); err != nil {
		t.Fatal(err)
	}
}
