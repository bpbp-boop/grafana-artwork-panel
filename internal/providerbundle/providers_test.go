package providerbundle

import (
	"context"
	"testing"

	"github.com/boden/grafana-artwork-panel/pkg/artwork"
	"github.com/boden/grafana-artwork-panel/pkg/catalog"
	"github.com/boden/grafana-artwork-panel/pkg/imageproxy"
	"github.com/boden/grafana-artwork-panel/pkg/providers"
)

func TestRegistryLoadsAllLiveAndEmbeddedPackProviders(t *testing.T) {
	registry, err := NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	ids := registry.IDs()
	want := []string{"artic", "aus-heritage", "cleveland", "met", "nga", "smk", "vam", "wikimedia-classics"}
	if len(ids) != len(want) {
		t.Fatalf("registered providers = %v, want %v", ids, want)
	}
	for i := range want {
		if ids[i] != want[i] {
			t.Fatalf("registered providers = %v, want %v", ids, want)
		}
	}

	service := catalog.New(registry)
	hosts := ImageHosts()

	// Verify Classic Landscapes, Towns & Ships (pre-1950, no portraits, landscape)
	classicSnap, err := service.Create(context.Background(), artwork.Filter{
		Providers:           []string{"aus-heritage", "nga", "wikimedia-classics"},
		WorkTypes:           []string{"painting"},
		YearMax:             artwork.Year(1950),
		IncludeUnknownDates: true,
		Subjects:            []string{"landscape", "maritime", "vessel", "harbour", "settlement", "architecture"},
		ExcludePortraits:    true,
		ExcludeReligious:    true,
		ArtistRegions:       []string{"europe", "north-america", "oceania"},
		Orientations:        []string{"landscape"},
		PublicDomainOnly:    true,
		CatalogLimit:        5000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if classicSnap.Total() < 1500 {
		t.Fatalf("expected large classic views catalog (>=1500), got %d (counts=%v)", classicSnap.Total(), classicSnap.CountsByProvider)
	}
	t.Logf("Classic views (pre-1950, no portraits, landscape) across embedded packs: %d works %v", classicSnap.Total(), classicSnap.CountsByProvider)

	// Verify Historic Australia pack works cleanly
	ausSnap, err := service.Create(context.Background(), artwork.Filter{
		Providers:           []string{"aus-heritage"},
		YearMax:             artwork.Year(1955),
		IncludeUnknownDates: true,
		ExcludePortraits:    true,
		PublicDomainOnly:    true,
		CatalogLimit:        5000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if ausSnap.Total() < 1000 {
		t.Fatalf("expected rich Australian pack (>=1000), got %d", ausSnap.Total())
	}
	t.Logf("Historic Australia (non-portrait): %d works", ausSnap.Total())

	// Verify other tastes (portraits & still lifes) also remain rich and well-supported
	portraitSnap, err := service.Create(context.Background(), artwork.Filter{
		Providers:        []string{"aus-heritage", "nga", "wikimedia-classics"},
		WorkTypes:        []string{"painting"},
		Subjects:         []string{"portrait"},
		PublicDomainOnly: true,
		CatalogLimit:     5000,
	})
	if err != nil {
		t.Fatal(err)
	}
	if portraitSnap.Total() < 300 {
		t.Fatalf("expected healthy portraits catalog (>=300), got %d", portraitSnap.Total())
	}
	t.Logf("Portraits across embedded packs: %d works %v", portraitSnap.Total(), portraitSnap.CountsByProvider)

	// Verify sample resolved image URLs from each pack pass the strict production allowlist
	for _, providerID := range []string{"aus-heritage", "nga", "wikimedia-classics"} {
		page, err := registry.Search(context.Background(), providerID, artwork.Filter{PublicDomainOnly: true, CatalogLimit: 5}, providers.Cursor{})
		if err != nil || len(page.Artworks) == 0 {
			t.Fatalf("pack %q search failed: len=%d err=%v", providerID, len(page.Artworks), err)
		}
		req, err := registry.ResolveImage(context.Background(), providerID, page.Artworks[0], providers.ImageSize{Width: 1200, Fit: "contain"})
		if err != nil {
			t.Fatalf("pack %q image resolution failed: %v", providerID, err)
		}
		if err := imageproxy.ValidateResolvedURL(req.URL.String(), hosts); err != nil {
			t.Fatalf("pack %q image URL %q failed allowlist: %v", providerID, req.URL, err)
		}
	}
}
