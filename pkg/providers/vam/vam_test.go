package vam

import (
	"context"
	"encoding/json"
	"net/url"
	"testing"

	"github.com/boden/grafana-artwork-panel/pkg/artwork"
	"github.com/boden/grafana-artwork-panel/pkg/providers"
)

const currentSearch = `{"info":{"record_count":1,"pages":1,"page":1},"records":[{"systemNumber":"O507242","objectType":"Textile design","_primaryTitle":"","_primaryMaker":{"name":"Joseph Neil Paton","association":"designer"},"_primaryDate":"mid 19th century","_primaryPlace":"Scotland","_images":{"_primary_thumbnail":"https://framemark.vam.ac.uk/collections/2016JL6700/full/!100,100/0/default.jpg","_iiif_image_base_url":"https://framemark.vam.ac.uk/collections/2016JL6700/"}}]}`

const currentDetail = `{"meta":{"images":{"_primary_thumbnail":"https://framemark.vam.ac.uk/collections/2016JL6700/full/!100,100/0/default.jpg","_iiif_image":"https://framemark.vam.ac.uk/collections/2016JL6700/","_images_meta":[{"copyright":"©Victoria and Albert Museum, London"}]}},"record":{"systemNumber":"O507242","objectType":"Textile design","briefDescription":"Design for a damask cloth","artistMakerPerson":[{"name":{"text":"Joseph Neil Paton"},"association":{"text":"designer"}}],"materials":[{"text":"paper"}],"techniques":[{"text":"drawing"}],"categories":[{"text":"Textiles"}],"placesOfOrigin":[{"place":{"text":"Scotland"}}],"productionDates":[{"date":{"text":"mid 19th century"}}]}}`

type liveSchemaClient struct {
	lastQuery url.Values
}

func (client *liveSchemaClient) GetJSON(_ context.Context, path string, query url.Values, target any) error {
	client.lastQuery = query
	if path == "/v2/objects/search" {
		return json.Unmarshal([]byte(currentSearch), target)
	}
	return json.Unmarshal([]byte(currentDetail), target)
}

func TestCurrentSearchAndDetailSchemas(t *testing.T) {
	client := &liveSchemaClient{}
	adapter := NewWithClient(client)
	filter, err := (artwork.Filter{Providers: []string{"vam"}, PublicDomainOnly: true, CatalogLimit: 1}).Canonical()
	if err != nil {
		t.Fatal(err)
	}
	page, err := adapter.Search(context.Background(), filter, providers.Cursor{})
	if err != nil {
		t.Fatal(err)
	}
	if client.lastQuery.Get("image_reuse") != "1" || len(page.Artworks) != 1 {
		t.Fatalf("search query/artworks = %q/%d", client.lastQuery.Get("image_reuse"), len(page.Artworks))
	}
	if page.Artworks[0].PublicDomain == nil || !*page.Artworks[0].PublicDomain {
		t.Fatal("server-filtered reusable search record was not admitted")
	}
	item, err := adapter.Get(context.Background(), "O507242")
	if err != nil {
		t.Fatal(err)
	}
	if err := item.Validate(); err != nil {
		t.Fatal(err)
	}
	if item.Title != "Design for a damask cloth" || item.Artist != "Joseph Neil Paton" || item.DateDisplay != "mid 19th century" {
		t.Fatalf("normalized detail = title %q artist %q date %q", item.Title, item.Artist, item.DateDisplay)
	}
	request, err := adapter.ResolveImage(context.Background(), page.Artworks[0], providers.ImageSize{Width: 640, Fit: "contain"})
	if err != nil {
		t.Fatal(err)
	}
	if request.URL.Hostname() != "framemark.vam.ac.uk" {
		t.Fatalf("image host = %q", request.URL.Hostname())
	}
}
