package artic

import (
	"context"
	"testing"

	"github.com/boden/grafana-artwork-panel/pkg/artwork"
	"github.com/boden/grafana-artwork-panel/pkg/providers"
)

func TestResolveImageSuppliesIIIFRequestHeaders(t *testing.T) {
	adapter := NewWithClient(nil)
	item := artwork.Artwork{
		Provider:   "artic",
		ProviderID: "28560",
		SourceURL:  "https://www.artic.edu/artworks/28560",
		Image: artwork.ImageDescriptor{
			Kind:            artwork.ImageIIIF,
			ProviderAssetID: "image-id",
		},
	}
	item.Image.SetUpstreamURL("https://www.artic.edu/iiif/2/image-id")
	request, err := adapter.ResolveImage(context.Background(), item, providers.ImageSize{Width: 640, Fit: "contain"})
	if err != nil {
		t.Fatal(err)
	}
	if request.URL.String() != "https://www.artic.edu/iiif/2/image-id/full/640,/0/default.jpg" {
		t.Fatalf("resolved URL = %s", request.URL)
	}
	if request.Headers.Get("Referer") != item.SourceURL {
		t.Fatalf("referer = %q", request.Headers.Get("Referer"))
	}
	if values, ok := request.Headers["User-Agent"]; !ok || len(values) != 1 || values[0] != "" {
		t.Fatalf("user-agent suppression = %#v", values)
	}
}
