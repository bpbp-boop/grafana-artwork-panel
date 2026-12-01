package met

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/boden/grafana-artwork-panel/pkg/artwork"
	"github.com/boden/grafana-artwork-panel/pkg/providers"
)

func TestMapRecordRestrictsCanonicalSourceURL(t *testing.T) {
	adapter := &Adapter{taxonomy: artwork.DefaultTaxonomy()}
	source := record{
		ObjectID:     42,
		PrimaryImage: "https://images.metmuseum.org/example.jpg",
		Title:        "Example",
		ObjectName:   "Painting",
		ObjectURL:    "https://evil.example/phishing",
	}
	item, ok := adapter.mapRecord(source)
	if !ok {
		t.Fatal("valid record did not map")
	}
	if item.SourceURL != "https://www.metmuseum.org/art/collection/search/42" {
		t.Fatalf("untrusted object URL was not replaced: %q", item.SourceURL)
	}
	source.ObjectURL = "https://www.metmuseum.org/art/collection/search/42"
	item, ok = adapter.mapRecord(source)
	if !ok || item.SourceURL != source.ObjectURL {
		t.Fatalf("canonical Met URL was not retained: %q", item.SourceURL)
	}
}

type countingClient struct {
	objectCalls int
}

func (c *countingClient) GetJSON(_ context.Context, path string, _ url.Values, target any) error {
	switch output := target.(type) {
	case *searchResponse:
		output.Total = 20
		for id := 1; id <= 20; id++ {
			output.ObjectIDs = append(output.ObjectIDs, id)
		}
	case *record:
		c.objectCalls++
		id, _ := strconv.Atoi(path[strings.LastIndexByte(path, '/')+1:])
		*output = record{
			ObjectID:     id,
			PublicDomain: artwork.Bool(true),
			PrimaryImage: "https://images.metmuseum.org/example.jpg",
			Title:        "Example",
			ObjectName:   "Painting",
		}
	}
	return nil
}

func TestSearchLimitsObjectHydrationToRequestedPageSize(t *testing.T) {
	client := &countingClient{}
	adapter := NewWithClient(client)
	page, err := adapter.Search(context.Background(), artwork.Filter{
		Providers:        []string{"met"},
		PublicDomainOnly: true,
		CatalogLimit:     3,
	}, providers.Cursor{})
	if err != nil {
		t.Fatal(err)
	}
	if client.objectCalls != 3 {
		t.Fatalf("hydrated %d objects, want 3", client.objectCalls)
	}
	if len(page.Artworks) != 3 {
		t.Fatalf("returned %d artworks, want 3", len(page.Artworks))
	}
	if page.Next == nil || page.Next.Offset != 3 {
		t.Fatalf("next cursor = %#v, want offset 3", page.Next)
	}
}
