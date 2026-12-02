package catalogpack

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/boden/grafana-artwork-panel/pkg/artwork"
	"github.com/boden/grafana-artwork-panel/pkg/providers"
)

func TestCatalogPackLoadFilterAndIIIFResolve(t *testing.T) {
	pack := Pack{
		Version:      "1",
		ID:           "aus-test",
		DisplayName:  "Australian Test Pack",
		AllowedHosts: []string{"upload.wikimedia.org", "api.nga.gov"},
		Records: []PackRecord{
			{
				ID:              "garling-1839",
				Title:           "Circular Quay, Sydney",
				Artist:          "Frederick Garling Jr.",
				ArtistCountries: []string{"AU"},
				DateDisplay:     "1839",
				WorkTypes:       []string{"Watercolour"},
				Subjects:        []string{"harbour", "vessel", "city"},
				Places:          []string{"Sydney, New South Wales"},
				SourceURL:       "https://commons.wikimedia.org/wiki/File:Example.jpg",
				Attribution:     "State Library of New South Wales",
				ImageURL:        "https://upload.wikimedia.org/wikipedia/commons/a/ab/Example.jpg",
				ImageKind:       "direct",
				Width:           1600,
				Height:          1000,
			},
			{
				ID:              "nga-ship",
				Title:           "Dutch Ships in a Calm Sea",
				Artist:          "Willem van de Velde",
				ArtistCountries: []string{"NL"},
				DateDisplay:     "1665",
				WorkTypes:       []string{"Oil painting"},
				Subjects:        []string{"maritime", "vessel"},
				SourceURL:       "https://www.nga.gov/collection/art-object-page.1.html",
				Attribution:     "National Gallery of Art, Washington",
				ImageURL:        "https://api.nga.gov/iiif/abc-123",
				ImageKind:       "iiif",
				Width:           2000,
				Height:          1400,
			},
			{
				ID:              "bad-host",
				Title:           "Should Be Ignored",
				SourceURL:       "https://evil.example/1",
				Attribution:     "Untrusted",
				ImageURL:        "https://evil.example/image.jpg",
				ImageKind:       "direct",
			},
		},
	}

	rawJSON, err := json.Marshal(pack)
	if err != nil {
		t.Fatal(err)
	}
	var compressed bytes.Buffer
	gz := gzip.NewWriter(&compressed)
	if _, err := gz.Write(rawJSON); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}

	adapter, err := LoadGzip(compressed.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if adapter.Count() != 2 {
		t.Fatalf("expected 2 valid records (untrusted host dropped), got %d", adapter.Count())
	}

	filter, err := (artwork.Filter{
		Providers:        []string{"aus-test"},
		WorkTypes:        []string{"painting"},
		Subjects:         []string{"harbour"},
		ArtistRegions:    []string{"oceania"},
		YearMax:          artwork.Year(1900),
		PublicDomainOnly: true,
	}).Canonical()
	if err != nil {
		t.Fatal(err)
	}
	page, err := adapter.Search(context.Background(), filter, providers.Cursor{})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Artworks) != 1 || page.Artworks[0].ProviderID != "garling-1839" {
		t.Fatalf("unexpected search results: %#v", page.Artworks)
	}

	ngaItem, err := adapter.Get(context.Background(), "nga-ship")
	if err != nil {
		t.Fatal(err)
	}
	req, err := adapter.ResolveImage(context.Background(), ngaItem, providers.ImageSize{Width: 1200, Fit: "contain"})
	if err != nil {
		t.Fatal(err)
	}
	if req.URL.String() != "https://api.nga.gov/iiif/abc-123/full/1200,/0/default.jpg" {
		t.Fatalf("unexpected IIIF URL: %s", req.URL)
	}
	if !strings.Contains(req.Headers.Get("User-Agent"), "GrafanaArtworkPanel") {
		t.Fatalf("expected descriptive User-Agent header, got %q", req.Headers.Get("User-Agent"))
	}
	encoded, _ := json.Marshal(ngaItem)
	if strings.Contains(string(encoded), "api.nga.gov/iiif") {
		t.Fatal("upstream image URL leaked into canonical JSON")
	}
}
