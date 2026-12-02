package smk

import (
	"context"
	"encoding/json"
	"net/url"
	"testing"

	"github.com/boden/grafana-artwork-panel/pkg/artwork"
	"github.com/boden/grafana-artwork-panel/pkg/providers"
)

const currentRecord = `{"items":[{"id":"1170000001_object","object_number":"KKS5261","titles":[{"title":"Augustus"}],"artist":["Antonio da Trento"],"production":[{"creator":"Trento, Antonio da","creator_nationality":"Italiensk"}],"production_date":[{"start":"1500-01-01T00:00:00.000Z","end":"1550-01-01T00:00:00.000Z","period":"1500-1550"}],"object_names":[{"name":"Grafik"}],"techniques":["Clairobscur"],"credit_line":["Gift of the Royal Collection"],"public_domain":true,"rights":"https://creativecommons.org/publicdomain/mark/1.0/","image_iiif_id":"https://iip.smk.dk/iiif/jp2/example.jp2","image_width":4992,"image_height":6287}]}`

type currentClient struct {
	path  string
	query url.Values
}

func (client *currentClient) GetJSON(_ context.Context, path string, query url.Values, target any) error {
	client.path = path
	client.query = query
	return json.Unmarshal([]byte(currentRecord), target)
}

func TestCurrentRecordAndMetadataEndpoint(t *testing.T) {
	client := &currentClient{}
	adapter := NewWithClient(client)
	item, err := adapter.Get(context.Background(), "KKS5261")
	if err != nil {
		t.Fatal(err)
	}
	if client.path != "/api/v1/art" || client.query.Get("object_number") != "KKS5261" {
		t.Fatalf("metadata request = %s?%s", client.path, client.query.Encode())
	}
	if item.Artist != "Antonio da Trento" || item.DateDisplay != "1500-1550" {
		t.Fatalf("normalized artist/date = %q/%q", item.Artist, item.DateDisplay)
	}
	if len(item.ArtistCountries) != 1 || item.ArtistCountries[0] != "IT" {
		t.Fatalf("artist countries = %#v", item.ArtistCountries)
	}
	request, err := adapter.ResolveImage(context.Background(), item, providers.ImageSize{Width: 640, Fit: "contain"})
	if err != nil {
		t.Fatal(err)
	}
	if request.URL.Hostname() != "iip.smk.dk" || request.URL.Path != "/iiif/jp2/example.jp2/full/640,/0/default.jpg" {
		t.Fatalf("resolved image = %s", request.URL)
	}
	if err := item.Validate(); err != nil {
		t.Fatal(err)
	}
	if item.PublicDomain == nil || !*item.PublicDomain || item.Image.Kind != artwork.ImageIIIF {
		t.Fatal("current record lost public-domain or IIIF metadata")
	}
}
