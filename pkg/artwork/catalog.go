package artwork

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"math"
	"sort"
	"strings"
	"time"
)

type Snapshot struct {
	ID               string         `json:"snapshot"`
	Revision         string         `json:"revision"`
	Fingerprint      string         `json:"fingerprint"`
	CreatedAt        time.Time      `json:"createdAt"`
	ExpiresAt        time.Time      `json:"expiresAt"`
	CandidateKeys    []string       `json:"candidateKeys"`
	CountsByProvider map[string]int `json:"countsByProvider"`
	Warnings         []string       `json:"warnings"`
	Truncated        bool           `json:"truncated"`
	artworks         map[string]Artwork
}

func NewSnapshot(fingerprint string, records []Artwork, warnings []string, truncated bool, now time.Time, ttl time.Duration) (*Snapshot, error) {
	byKey := make(map[string]Artwork, len(records))
	keys := make([]string, 0, len(records))
	counts := map[string]int{}
	for _, record := range records {
		if err := record.Validate(); err != nil {
			return nil, fmt.Errorf("invalid artwork %q: %w", record.Key, err)
		}
		if _, exists := byKey[record.Key]; exists {
			continue
		}
		byKey[record.Key] = cloneArtwork(record)
		keys = append(keys, record.Key)
		counts[record.Provider]++
	}
	sort.Strings(keys)
	hash := sha256.New()
	hash.Write([]byte(fingerprint))
	for _, key := range keys {
		hash.Write([]byte{0})
		hash.Write([]byte(key))
	}
	revision := hex.EncodeToString(hash.Sum(nil))
	idBytes := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, idBytes); err != nil {
		return nil, fmt.Errorf("create snapshot ID: %w", err)
	}
	return &Snapshot{ID: hex.EncodeToString(idBytes), Revision: revision, Fingerprint: fingerprint, CreatedAt: now.UTC(), ExpiresAt: now.Add(ttl).UTC(), CandidateKeys: keys, CountsByProvider: counts, Warnings: append([]string(nil), warnings...), Truncated: truncated, artworks: byKey}, nil
}

func (s *Snapshot) Artwork(key string) (Artwork, bool) {
	art, ok := s.artworks[key]
	return cloneArtwork(art), ok
}
func (s *Snapshot) Total() int { return len(s.CandidateKeys) }

// ArtistsByKey returns a compact map of candidate key -> artist name for
// diversity-aware client shuffling (omitting blank artists).
func (s *Snapshot) ArtistsByKey() map[string]string {
	out := make(map[string]string, len(s.artworks))
	for key, item := range s.artworks {
		if artist := strings.TrimSpace(item.Artist); artist != "" {
			out[key] = artist
		}
	}
	return out
}
func cloneArtwork(source Artwork) Artwork {
	cloned := source
	cloned.ArtistCountries = append([]string(nil), source.ArtistCountries...)
	cloned.ArtistRegions = append([]string(nil), source.ArtistRegions...)
	cloned.WorkTypes = append([]string(nil), source.WorkTypes...)
	cloned.Media = append([]string(nil), source.Media...)
	cloned.Subjects = append([]string(nil), source.Subjects...)
	cloned.RawTags = append([]NamespacedTag(nil), source.RawTags...)
	cloned.Places = append([]string(nil), source.Places...)
	cloned.Styles = append([]string(nil), source.Styles...)
	if source.YearEarliest != nil {
		value := *source.YearEarliest
		cloned.YearEarliest = &value
	}
	if source.YearLatest != nil {
		value := *source.YearLatest
		cloned.YearLatest = &value
	}
	if source.PublicDomain != nil {
		value := *source.PublicDomain
		cloned.PublicDomain = &value
	}
	if source.Rights != nil {
		value := *source.Rights
		cloned.Rights = &value
	}
	return cloned
}

type ShuffleBag struct {
	Revision        string             `json:"revision"`
	Candidates      []string           `json:"candidates"`
	Queue           []string           `json:"queue"`
	Cursor          int                `json:"cursor"`
	Last            string             `json:"last,omitempty"`
	Quarantined     map[string]bool    `json:"quarantined,omitempty"`
	Weighting       WeightingMode      `json:"weighting,omitempty"`
	ProviderWeights map[string]float64 `json:"providerWeights,omitempty"`
}

func NewShuffleBag(revision string, candidates []string, random io.Reader) (*ShuffleBag, error) {
	return NewWeightedShuffleBag(revision, candidates, "equalArtwork", nil, random)
}

func NewWeightedShuffleBag(revision string, candidates []string, weighting WeightingMode, weights map[string]float64, random io.Reader) (*ShuffleBag, error) {
	if random == nil {
		random = rand.Reader
	}
	if weighting == "" {
		weighting = "equalArtwork"
	}
	if weighting != "equalArtwork" && weighting != "equalProvider" && weighting != "custom" {
		return nil, fmt.Errorf("invalid weighting mode")
	}
	unique := normalizedSetPreserve(candidates)
	sort.Strings(unique)
	bag := &ShuffleBag{Revision: revision, Candidates: unique, Quarantined: map[string]bool{}, Weighting: weighting, ProviderWeights: weights}
	if err := bag.newCycle(random); err != nil {
		return nil, err
	}
	return bag, nil
}

func (b *ShuffleBag) Current() (string, bool) {
	for b.Cursor < len(b.Queue) {
		key := b.Queue[b.Cursor]
		if !b.Quarantined[key] {
			return key, true
		}
		b.Cursor++
	}
	return "", false
}

func (b *ShuffleBag) MarkDisplayed(key string) error {
	current, ok := b.Current()
	if !ok {
		return fmt.Errorf("shuffle cycle is exhausted")
	}
	if current != key {
		return fmt.Errorf("displayed key %q is not current candidate %q", key, current)
	}
	b.Last = key
	b.Cursor++
	return nil
}

func (b *ShuffleBag) Quarantine(key string) error {
	current, ok := b.Current()
	if !ok {
		return fmt.Errorf("shuffle cycle is exhausted")
	}
	if current != key {
		return fmt.Errorf("quarantined key %q is not current candidate %q", key, current)
	}
	b.Quarantined[key] = true
	b.Cursor++
	return nil
}

func (b *ShuffleBag) StartNextCycle(random io.Reader) error {
	if _, ok := b.Current(); ok {
		return fmt.Errorf("current shuffle cycle is not exhausted")
	}
	if random == nil {
		random = rand.Reader
	}
	return b.newCycle(random)
}

func (b *ShuffleBag) newCycle(random io.Reader) error {
	b.Queue = append(b.Queue[:0], b.Candidates...)
	b.Cursor = 0
	b.Quarantined = map[string]bool{}
	if b.Weighting == "equalProvider" || b.Weighting == "custom" {
		queue, err := weightedQueue(b.Candidates, b.Weighting, b.ProviderWeights, random)
		if err != nil {
			return err
		}
		b.Queue = queue
	} else {
		for i := len(b.Queue) - 1; i > 0; i-- {
			j, err := uniformInt(random, i+1)
			if err != nil {
				return fmt.Errorf("shuffle candidates: %w", err)
			}
			b.Queue[i], b.Queue[j] = b.Queue[j], b.Queue[i]
		}
	}
	if len(b.Queue) > 1 && b.Queue[0] == b.Last {
		b.Queue[0], b.Queue[1] = b.Queue[1], b.Queue[0]
	}
	return nil
}

func weightedQueue(candidates []string, mode WeightingMode, weights map[string]float64, random io.Reader) ([]string, error) {
	groups := map[string][]string{}
	for _, key := range candidates {
		provider, _, ok := strings.Cut(key, ":")
		if !ok {
			return nil, fmt.Errorf("candidate key %q has no provider prefix", key)
		}
		groups[provider] = append(groups[provider], key)
	}
	for provider, items := range groups {
		for i := len(items) - 1; i > 0; i-- {
			j, err := uniformInt(random, i+1)
			if err != nil {
				return nil, err
			}
			items[i], items[j] = items[j], items[i]
		}
		groups[provider] = items
	}
	queue := make([]string, 0, len(candidates))
	for len(queue) < len(candidates) {
		providers := make([]string, 0, len(groups))
		total := 0
		for provider, items := range groups {
			if len(items) == 0 {
				continue
			}
			providers = append(providers, provider)
			weight := 1.0
			if mode == "custom" && weights[provider] > 0 {
				weight = weights[provider]
			}
			total += int(math.Round(weight * 1000))
		}
		sort.Strings(providers)
		selection, err := uniformInt(random, total)
		if err != nil {
			return nil, err
		}
		chosen := ""
		for _, provider := range providers {
			weight := 1.0
			if mode == "custom" && weights[provider] > 0 {
				weight = weights[provider]
			}
			selection -= int(math.Round(weight * 1000))
			if selection < 0 {
				chosen = provider
				break
			}
		}
		items := groups[chosen]
		queue = append(queue, items[len(items)-1])
		groups[chosen] = items[:len(items)-1]
	}
	return queue, nil
}

func uniformInt(random io.Reader, max int) (int, error) {
	if max <= 0 {
		return 0, fmt.Errorf("maximum must be positive")
	}
	limit := uint64(^uint64(0)) - uint64(^uint64(0))%uint64(max)
	var raw [8]byte
	for {
		if _, err := io.ReadFull(random, raw[:]); err != nil {
			return 0, err
		}
		value := uint64(raw[0]) | uint64(raw[1])<<8 | uint64(raw[2])<<16 | uint64(raw[3])<<24 | uint64(raw[4])<<32 | uint64(raw[5])<<40 | uint64(raw[6])<<48 | uint64(raw[7])<<56
		if value < limit {
			return int(value % uint64(max)), nil
		}
	}
}
