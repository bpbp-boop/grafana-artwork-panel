package cleveland

import (
	"encoding/json"
	"testing"

	"github.com/boden/grafana-artwork-panel/pkg/artwork"
)

func TestCurrentImageDimensionsAcceptStrings(t *testing.T) {
	var payload response
	raw := `{"info":{"total":1},"data":[{"id":94979,"title":"Nathaniel Hurd","share_license_status":"CC0","open_access":true,"url":"https://www.clevelandart.org/art/1915.534","images":{"web":{"url":"https://openaccess-cdn.clevelandart.org/example.jpg","width":"748","height":"893"}}}]}`
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		t.Fatal(err)
	}
	adapter := &Adapter{taxonomy: artwork.DefaultTaxonomy()}
	item, ok := adapter.mapRecord(payload.Data[0])
	if !ok {
		t.Fatal("current Cleveland record did not normalize")
	}
	if item.Image.Width != 748 || item.Image.Height != 893 {
		t.Fatalf("image dimensions = %dx%d, want 748x893", item.Image.Width, item.Image.Height)
	}
}

func TestClevelandExtractsCountryFromCultureAndCreatorDescription(t *testing.T) {
	var payload response
	raw := `{"info":{"total":1},"data":[{"id":152006,"title":"Rocky, Wooded Landscape","type":"Painting","culture":["England, 18th century"],"creators":[{"description":"Thomas Gainsborough (British, 1727–1788)","role":"artist"}],"share_license_status":"CC0","open_access":true,"url":"https://www.clevelandart.org/art/152006","images":{"web":{"url":"https://openaccess-cdn.clevelandart.org/example.jpg","width":1200,"height":900}}}]}`
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		t.Fatal(err)
	}
	adapter := &Adapter{taxonomy: artwork.DefaultTaxonomy()}
	item, ok := adapter.mapRecord(payload.Data[0])
	if !ok {
		t.Fatal("Cleveland record did not normalize")
	}
	if len(item.ArtistCountries) == 0 || item.ArtistCountries[0] != "GB" {
		t.Fatalf("artist countries = %#v, want [GB]", item.ArtistCountries)
	}
	if len(item.ArtistRegions) == 0 || item.ArtistRegions[0] != "europe" {
		t.Fatalf("artist regions = %#v, want [europe]", item.ArtistRegions)
	}
}
