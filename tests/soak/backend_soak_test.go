package soak_test

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/boden/grafana-artwork-panel/pkg/artwork"
	"github.com/boden/grafana-artwork-panel/pkg/cache"
	"github.com/boden/grafana-artwork-panel/pkg/catalog"
	"github.com/boden/grafana-artwork-panel/pkg/providers"
)

const (
	providerCount    = 5
	worksPerProvider = 100
	rotationCycles   = 200
	cacheInsertions  = 50_000
)

type soakProvider struct {
	id      string
	records []artwork.Artwork
}

func (provider *soakProvider) ID() string          { return provider.id }
func (provider *soakProvider) DisplayName() string { return "Soak " + provider.id }
func (provider *soakProvider) Capabilities() providers.Capabilities {
	return providers.Capabilities{ReliableFields: []string{"rights", "image"}}
}
func (provider *soakProvider) Search(context.Context, artwork.Filter, providers.Cursor) (providers.Page, error) {
	return providers.Page{Artworks: append([]artwork.Artwork(nil), provider.records...), EstimatedTotal: len(provider.records)}, nil
}
func (provider *soakProvider) Get(_ context.Context, id string) (artwork.Artwork, error) {
	for _, item := range provider.records {
		if item.ProviderID == id {
			return item, nil
		}
	}
	return artwork.Artwork{}, fmt.Errorf("record %q not found", id)
}
func (provider *soakProvider) ResolveImage(_ context.Context, item artwork.Artwork, _ providers.ImageSize) (providers.ImageRequest, error) {
	target, _ := url.Parse("https://images.example.invalid/" + url.PathEscape(item.ProviderID) + ".jpg")
	return providers.ImageRequest{URL: target, Headers: http.Header{}, AllowedHosts: []string{"images.example.invalid"}}, nil
}

type deterministicReader struct{ state uint64 }

func (reader *deterministicReader) Read(output []byte) (int, error) {
	if reader.state == 0 {
		reader.state = 0x9e3779b97f4a7c15
	}
	for index := range output {
		reader.state ^= reader.state << 13
		reader.state ^= reader.state >> 7
		reader.state ^= reader.state << 17
		output[index] = byte(reader.state)
	}
	return len(output), nil
}

var _ io.Reader = (*deterministicReader)(nil)

func TestAcceleratedBackendSoak(t *testing.T) {
	started := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	adapters := make([]providers.Provider, 0, providerCount)
	providerIDs := make([]string, 0, providerCount)
	for providerIndex := range providerCount {
		providerID := fmt.Sprintf("soak%d", providerIndex)
		providerIDs = append(providerIDs, providerID)
		records := make([]artwork.Artwork, 0, worksPerProvider)
		for recordIndex := range worksPerProvider {
			id := strconv.Itoa(recordIndex)
			records = append(records, soakArtwork(providerID, id))
		}
		adapters = append(adapters, &soakProvider{id: providerID, records: records})
	}
	registry, err := providers.NewRegistry(adapters...)
	if err != nil {
		t.Fatal(err)
	}
	service := catalog.New(registry)
	snapshot, err := service.Create(ctx, artwork.Filter{Providers: providerIDs, CatalogLimit: providerCount * worksPerProvider})
	if err != nil {
		t.Fatal(err)
	}
	wantCandidates := providerCount * worksPerProvider
	if snapshot.Total() != wantCandidates {
		t.Fatalf("catalog has %d candidates; want %d", snapshot.Total(), wantCandidates)
	}
	for _, providerID := range providerIDs {
		if snapshot.CountsByProvider[providerID] != worksPerProvider {
			t.Fatalf("provider %q has %d candidates", providerID, snapshot.CountsByProvider[providerID])
		}
	}

	random := &deterministicReader{}
	bag, err := artwork.NewShuffleBag(snapshot.Revision, snapshot.CandidateKeys, random)
	if err != nil {
		t.Fatal(err)
	}
	displayed, quarantined := 0, 0
	for cycle := range rotationCycles {
		seen := make(map[string]bool, wantCandidates)
		for {
			key, ok := bag.Current()
			if !ok {
				break
			}
			if seen[key] {
				t.Fatalf("cycle %d repeated %q", cycle, key)
			}
			seen[key] = true
			providerID, providerObjectID, ok := splitCandidate(key)
			if !ok {
				t.Fatalf("invalid candidate key %q", key)
			}
			item, err := service.SnapshotArtwork(snapshot.ID, providerID, providerObjectID)
			if err != nil || item.Key != key {
				t.Fatalf("atomic snapshot lookup for %q: item=%q err=%v", key, item.Key, err)
			}
			if (cycle+len(seen))%113 == 0 {
				if err := bag.Quarantine(key); err != nil {
					t.Fatal(err)
				}
				quarantined++
			} else {
				if err := bag.MarkDisplayed(key); err != nil {
					t.Fatal(err)
				}
				displayed++
			}
		}
		if len(seen) != wantCandidates {
			t.Fatalf("cycle %d visited %d candidates; want %d", cycle, len(seen), wantCandidates)
		}
		if cycle+1 < rotationCycles {
			previousLast := bag.Last
			if err := bag.StartNextCycle(random); err != nil {
				t.Fatal(err)
			}
			first, ok := bag.Current()
			if !ok || (wantCandidates > 1 && first == previousLast) {
				t.Fatalf("cycle boundary repeated %q", previousLast)
			}
		}
		if err := ctx.Err(); err != nil {
			t.Fatalf("bounded soak deadline exceeded after cycle %d: %v", cycle, err)
		}
	}

	metadataCache := cache.New[string, []byte](256, 0, time.Hour, func(value []byte) int64 { return int64(len(value)) })
	imageCache := cache.New[string, []byte](2048, 2<<20, time.Hour, func(value []byte) int64 { return int64(len(value)) })
	snapshotCache := cache.New[string, *artwork.Snapshot](128, 0, time.Hour, nil)
	metadataValue := make([]byte, 256)
	imageValue := make([]byte, 4096)
	for index := range cacheInsertions {
		key := strconv.Itoa(index)
		metadataCache.Set(key, metadataValue)
		imageCache.Set(key, imageValue)
		snapshotCache.Set(key, snapshot)
		if index%31 == 0 {
			metadataCache.Get(key)
			imageCache.Get(key)
			snapshotCache.Get(key)
		}
	}
	if metadataCache.Len() > 256 || metadataCache.Stats().Evictions == 0 {
		t.Fatalf("metadata cache is not bounded: len=%d stats=%+v", metadataCache.Len(), metadataCache.Stats())
	}
	if imageCache.Len() > 2048 || imageCache.Bytes() > 2<<20 || imageCache.Stats().Evictions == 0 {
		t.Fatalf("image cache is not bounded: len=%d bytes=%d stats=%+v", imageCache.Len(), imageCache.Bytes(), imageCache.Stats())
	}
	if snapshotCache.Len() > 128 || snapshotCache.Stats().Evictions == 0 {
		t.Fatalf("snapshot cache is not bounded: len=%d stats=%+v", snapshotCache.Len(), snapshotCache.Stats())
	}

	t.Logf("accelerated soak completed in %s: catalog=%d cycles=%d transitions=%d displayed=%d quarantined=%d cache_insertions=%d", time.Since(started), snapshot.Total(), rotationCycles, displayed+quarantined, displayed, quarantined, cacheInsertions)
}

func soakArtwork(providerID, id string) artwork.Artwork {
	return artwork.Artwork{
		Key:             artwork.NewKey(providerID, id),
		Provider:        providerID,
		ProviderID:      id,
		Title:           "Soak artwork " + id,
		ArtistCountries: []string{},
		ArtistRegions:   []string{},
		WorkTypes:       []string{"painting"},
		Media:           []string{"oil"},
		Subjects:        []string{"landscape"},
		RawTags:         []artwork.NamespacedTag{},
		Places:          []string{},
		Styles:          []string{},
		PublicDomain:    artwork.Bool(true),
		SourceURL:       "https://museum.example.invalid/object/" + url.PathEscape(id),
		Attribution:     "Soak Museum",
		Image:           artwork.ImageDescriptor{Kind: artwork.ImageDirect, ProviderAssetID: id, Width: 1600, Height: 1000},
	}
}

func splitCandidate(key string) (string, string, bool) {
	for index, character := range key {
		if character == ':' {
			return key[:index], key[index+1:], true
		}
	}
	return "", "", false
}
