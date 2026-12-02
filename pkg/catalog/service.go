// Package catalog compiles provider results into pinned immutable snapshots.
package catalog

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/boden/grafana-artwork-panel/pkg/artwork"
	"github.com/boden/grafana-artwork-panel/pkg/cache"
	"github.com/boden/grafana-artwork-panel/pkg/observability"
	"github.com/boden/grafana-artwork-panel/pkg/providers"
)

const SnapshotTTL = 26 * time.Hour
const MetadataTTL = SnapshotTTL
const BuildTimeout = 20 * time.Second
const BackgroundBuildTimeout = 10 * time.Minute
const BackgroundRefreshInterval = 24 * time.Hour
const BackgroundRetryInterval = time.Hour

type Preview struct {
	Fingerprint      string            `json:"fingerprint"`
	EligibleCount    int               `json:"count"`
	CountsByProvider map[string]int    `json:"providerCounts"`
	Samples          []artwork.Artwork `json:"samples"`
	Warnings         []string          `json:"warnings"`
	Truncated        bool              `json:"truncated"`
}
type Service struct {
	registry               *providers.Registry
	taxonomy               *artwork.Taxonomy
	snapshots              *cache.Cache[string, *artwork.Snapshot]
	snapshotsByFingerprint *cache.Cache[string, string]
	metadata               *cache.Cache[string, artwork.Artwork]
	builds                 cache.Coalescer[buildResult]
	refreshes              cache.Coalescer[buildResult]
	snapshotMu             sync.Mutex
	observedMu             sync.Mutex
	observed               map[string]observedCatalog
	now                    func() time.Time
}
type observedCatalog struct {
	filter      artwork.Filter
	lastStarted time.Time
}
type buildResult struct {
	fingerprint string
	records     []artwork.Artwork
	counts      map[string]int
	warnings    []string
	truncated   bool
}

func New(registry *providers.Registry) *Service {
	service := &Service{
		registry:               registry,
		taxonomy:               artwork.DefaultTaxonomy(),
		snapshots:              cache.New[string, *artwork.Snapshot](256, 0, SnapshotTTL, nil),
		snapshotsByFingerprint: cache.New[string, string](256, 0, SnapshotTTL, nil),
		metadata:               cache.New[string, artwork.Artwork](50000, 0, MetadataTTL, nil),
		observed:               map[string]observedCatalog{},
		now:                    time.Now,
	}
	go service.refreshLoop()
	return service
}
func (s *Service) Preview(ctx context.Context, filter artwork.Filter, limit int) (Preview, error) {
	if cached, ok, err := s.cachedSnapshot(filter); err != nil {
		return Preview{}, err
	} else if ok {
		if limit <= 0 {
			limit = 12
		}
		if limit > 50 {
			limit = 50
		}
		samples := make([]artwork.Artwork, 0, min(limit, cached.Total()))
		for _, key := range cached.CandidateKeys {
			if len(samples) >= limit {
				break
			}
			if item, found := cached.Artwork(key); found {
				samples = append(samples, item)
			}
		}
		return Preview{Fingerprint: cached.Fingerprint, EligibleCount: cached.Total(), CountsByProvider: cached.CountsByProvider, Samples: samples, Warnings: cached.Warnings, Truncated: cached.Truncated}, nil
	}
	built, err := s.compile(ctx, filter)
	if err != nil {
		return Preview{}, err
	}
	if limit <= 0 {
		limit = 12
	}
	if limit > 50 {
		limit = 50
	}
	samples := append([]artwork.Artwork(nil), built.records...)
	if len(samples) > limit {
		samples = samples[:limit]
	}
	return Preview{Fingerprint: built.fingerprint, EligibleCount: len(built.records), CountsByProvider: built.counts, Samples: samples, Warnings: built.warnings, Truncated: built.truncated}, nil
}
func (s *Service) Create(ctx context.Context, filter artwork.Filter) (*artwork.Snapshot, error) {
	if cached, ok, err := s.cachedSnapshot(filter); err != nil {
		return nil, err
	} else if ok {
		s.observe(filter, cached.Fingerprint)
		if cached.Truncated && cached.Total() < filter.CatalogLimit {
			s.scheduleRefresh(filter, cached.Fingerprint, false)
		}
		return cached, nil
	}
	built, err := s.compile(ctx, filter)
	if err != nil {
		return nil, err
	}
	candidate, err := artwork.NewSnapshot(built.fingerprint, built.records, built.warnings, built.truncated, s.now(), SnapshotTTL)
	if err != nil {
		return nil, err
	}
	s.snapshotMu.Lock()
	defer s.snapshotMu.Unlock()
	if snapshotID, ok := s.snapshotsByFingerprint.Get(built.fingerprint); ok {
		if existing, ok := s.snapshots.Get(snapshotID); ok && existing.Revision == candidate.Revision {
			return existing, nil
		}
	}
	s.setSnapshot(candidate.ID, candidate)
	s.snapshotsByFingerprint.Set(built.fingerprint, candidate.ID)
	s.observe(filter, built.fingerprint)
	if candidate.Truncated && candidate.Total() < filter.CatalogLimit {
		s.scheduleRefresh(filter, built.fingerprint, false)
	}
	return candidate, nil
}

func (s *Service) observe(filter artwork.Filter, fingerprint string) {
	canonical, err := filter.Canonical()
	if err != nil {
		return
	}
	canonical.Subjects = s.expandSubjects(canonical.Subjects)
	s.observedMu.Lock()
	entry := s.observed[fingerprint]
	entry.filter = canonical
	s.observed[fingerprint] = entry
	s.observedMu.Unlock()
}

func (s *Service) scheduleRefresh(filter artwork.Filter, fingerprint string, force bool) {
	s.observe(filter, fingerprint)
	s.observedMu.Lock()
	entry := s.observed[fingerprint]
	if !force && !entry.lastStarted.IsZero() && s.now().Sub(entry.lastStarted) < BackgroundRetryInterval {
		s.observedMu.Unlock()
		return
	}
	entry.lastStarted = s.now()
	s.observed[fingerprint] = entry
	s.observedMu.Unlock()
	go s.refresh(entry.filter, fingerprint)
}

func (s *Service) refresh(filter artwork.Filter, fingerprint string) {
	ctx, cancel := context.WithTimeout(context.Background(), BackgroundBuildTimeout)
	defer cancel()
	built, err, _ := s.refreshes.Do(ctx, fingerprint, func(buildCtx context.Context) (buildResult, error) {
		return s.build(buildCtx, filter, fingerprint)
	})
	if err != nil || len(built.records) == 0 {
		return
	}
	candidate, err := artwork.NewSnapshot(fingerprint, built.records, built.warnings, built.truncated, s.now(), SnapshotTTL)
	if err != nil {
		return
	}
	s.snapshotMu.Lock()
	defer s.snapshotMu.Unlock()
	if currentID, ok := s.snapshotsByFingerprint.Get(fingerprint); ok {
		if current, found := s.snapshots.Get(currentID); found {
			// Preserve the existing snapshot ID whenever the candidate set is
			// unchanged so clients never reset their shuffle cycle on daily refresh.
			if current.Revision == candidate.Revision {
				current.ExpiresAt = s.now().Add(SnapshotTTL).UTC()
				s.setSnapshot(current.ID, current)
				s.snapshotsByFingerprint.Set(fingerprint, current.ID)
				for _, item := range built.records {
					s.setMetadata(item.Key, item)
				}
				return
			}
			if built.truncated && candidate.Total() <= current.Total() {
				return
			}
		}
	}
	for _, item := range built.records {
		s.setMetadata(item.Key, item)
	}
	s.setSnapshot(candidate.ID, candidate)
	s.snapshotsByFingerprint.Set(fingerprint, candidate.ID)
}

func (s *Service) refreshLoop() {
	ticker := time.NewTicker(BackgroundRefreshInterval)
	defer ticker.Stop()
	for range ticker.C {
		s.observedMu.Lock()
		entries := make(map[string]observedCatalog, len(s.observed))
		for fingerprint, entry := range s.observed {
			entries[fingerprint] = entry
		}
		s.observedMu.Unlock()
		for fingerprint, entry := range entries {
			s.scheduleRefresh(entry.filter, fingerprint, true)
		}
	}
}

// cachedSnapshot returns the current immutable snapshot before any provider
// requests are made. Catalog snapshots are deliberately pinned for their TTL:
// dashboard reloads should be fast and should not fan out to every museum API.
func (s *Service) cachedSnapshot(filter artwork.Filter) (*artwork.Snapshot, bool, error) {
	canonical, err := filter.Canonical()
	if err != nil {
		return nil, false, err
	}
	canonical.Subjects = s.expandSubjects(canonical.Subjects)
	fingerprint, err := artwork.Fingerprint(canonical)
	if err != nil {
		return nil, false, err
	}
	snapshotID, ok := s.snapshotsByFingerprint.Get(fingerprint)
	if !ok {
		return nil, false, nil
	}
	snapshot, ok := s.Snapshot(snapshotID)
	return snapshot, ok, nil
}
func (s *Service) Snapshot(id string) (*artwork.Snapshot, bool) {
	snapshot, ok := s.snapshots.Get(id)
	if ok {
		observability.ObserveCache("snapshot", "hit")
	} else {
		observability.ObserveCache("snapshot", "miss")
	}
	return snapshot, ok
}
func (s *Service) SnapshotArtwork(snapshotID, provider, id string) (artwork.Artwork, error) {
	snapshot, ok := s.Snapshot(snapshotID)
	if !ok {
		return artwork.Artwork{}, fmt.Errorf("catalog snapshot was not found or has expired")
	}
	item, ok := snapshot.Artwork(artwork.NewKey(provider, id))
	if !ok {
		return artwork.Artwork{}, fmt.Errorf("artwork is not in this catalog snapshot")
	}
	return item, nil
}

// Get resolves only artwork admitted to a recent catalog. It intentionally
// does not turn the image endpoint into an arbitrary provider-object proxy.
func (s *Service) Get(_ context.Context, provider, id string) (artwork.Artwork, error) {
	key := artwork.NewKey(provider, id)
	if item, ok := s.metadata.Get(key); ok {
		observability.ObserveCache("metadata", "hit")
		return item, nil
	}
	observability.ObserveCache("metadata", "miss")
	return artwork.Artwork{}, fmt.Errorf("artwork is not available from a recent catalog")
}
func (s *Service) setMetadata(key string, item artwork.Artwork) {
	before := s.metadata.Stats().Evictions
	if !s.metadata.Set(key, item) {
		observability.ObserveCache("metadata", "rejected")
		return
	}
	after := s.metadata.Stats().Evictions
	if after > before {
		observability.ObserveCacheN("metadata", "eviction", after-before)
	}
}
func (s *Service) setSnapshot(key string, snapshot *artwork.Snapshot) {
	before := s.snapshots.Stats().Evictions
	if !s.snapshots.Set(key, snapshot) {
		observability.ObserveCache("snapshot", "rejected")
		return
	}
	after := s.snapshots.Stats().Evictions
	if after > before {
		observability.ObserveCacheN("snapshot", "eviction", after-before)
	}
}
func (s *Service) ResolveImage(ctx context.Context, provider string, item artwork.Artwork, size providers.ImageSize) (providers.ImageRequest, error) {
	return s.registry.ResolveImage(ctx, provider, item, size)
}
func (s *Service) compile(ctx context.Context, filter artwork.Filter) (buildResult, error) {
	canonical, err := filter.Canonical()
	if err != nil {
		return buildResult{}, err
	}
	canonical.Subjects = s.expandSubjects(canonical.Subjects)
	fingerprint, err := artwork.Fingerprint(canonical)
	if err != nil {
		return buildResult{}, err
	}
	result, err, _ := s.builds.Do(ctx, fingerprint, func(buildCtx context.Context) (buildResult, error) {
		boundedContext, cancel := context.WithTimeout(buildCtx, BuildTimeout)
		defer cancel()
		return s.build(boundedContext, canonical, fingerprint)
	})
	return result, err
}
func (s *Service) expandSubjects(subjects []string) []string {
	seen := map[string]struct{}{}
	for _, subject := range subjects {
		if terms, err := s.taxonomy.ExpandPresets([]string{subject}); err == nil {
			for _, term := range terms {
				seen[term] = struct{}{}
			}
			continue
		}
		for _, term := range s.taxonomy.Canonicalize([]string{subject}) {
			seen[term] = struct{}{}
		}
	}
	out := make([]string, 0, len(seen))
	for term := range seen {
		out = append(out, term)
	}
	sort.Strings(out)
	return out
}

type providerState struct {
	id       string
	searches []providerSearch
	next     int
	active   bool
}

type providerSearch struct {
	filter artwork.Filter
	cursor providers.Cursor
	active bool
}

type providerWorkerResult struct {
	id        string
	records   []artwork.Artwork
	warnings  []string
	truncated bool
}

func (s *Service) build(ctx context.Context, filter artwork.Filter, fingerprint string) (result buildResult, err error) {
	started := time.Now()
	for _, provider := range s.registry.IDs() {
		observability.SetCatalogCandidates(provider, 0)
	}
	defer func() { observability.ObserveCatalogBuild(time.Since(started), err, result.counts) }()
	known := map[string]bool{}
	for _, id := range s.registry.IDs() {
		known[id] = true
	}
	for _, id := range filter.Providers {
		if !known[id] {
			return buildResult{}, fmt.Errorf("unknown provider %q", id)
		}
	}

	// Give each provider its own independent worker goroutine so slow N+1 APIs
	// (like The Met) cannot stall fast APIs or local catalog packs.
	providerCount := len(filter.Providers)
	perProviderCap := filter.CatalogLimit
	if providerCount > 1 {
		fairShare := (filter.CatalogLimit / providerCount) * 2
		if fairShare < 1000 {
			fairShare = 1000
		}
		if fairShare < perProviderCap {
			perProviderCap = fairShare
		}
	}

	results := make([]providerWorkerResult, providerCount)
	var wg sync.WaitGroup
	for index, id := range filter.Providers {
		wg.Add(1)
		go func(idx int, providerID string) {
			defer wg.Done()
			results[idx] = s.collectProvider(ctx, providerID, filter, perProviderCap)
		}(index, id)
	}
	wg.Wait()

	// Merge records fairly across providers in round-robin order up to CatalogLimit
	// so no single massive provider crowds out smaller collections.
	records := make([]artwork.Artwork, 0, filter.CatalogLimit)
	seen := map[string]bool{}
	warnings := []string{}
	truncated := false
	offsets := make([]int, len(results))
	for _, res := range results {
		warnings = append(warnings, res.warnings...)
		if res.truncated {
			truncated = true
		}
	}
	for len(records) < filter.CatalogLimit {
		addedInPass := false
		for idx, res := range results {
			for offsets[idx] < len(res.records) {
				item := res.records[offsets[idx]]
				offsets[idx]++
				if seen[item.Key] {
					continue
				}
				seen[item.Key] = true
				records = append(records, item)
				s.setMetadata(item.Key, item)
				addedInPass = true
				break
			}
			if len(records) >= filter.CatalogLimit {
				break
			}
		}
		if !addedInPass {
			break
		}
	}
	for idx, res := range results {
		if offsets[idx] < len(res.records) {
			truncated = true
		}
	}

	sort.Slice(records, func(i, j int) bool { return records[i].Key < records[j].Key })
	counts := map[string]int{}
	for _, item := range records {
		counts[item.Provider]++
	}
	if len(records) == 0 && len(warnings) > 0 {
		return buildResult{}, fmt.Errorf("all selected providers are unavailable")
	}
	warnings = uniqueWarnings(warnings)
	return buildResult{fingerprint: fingerprint, records: records, counts: counts, warnings: warnings, truncated: truncated}, nil
}

func (s *Service) collectProvider(ctx context.Context, id string, filter artwork.Filter, capLimit int) providerWorkerResult {
	searchFilters := expandProviderSearchFilters(id, filter)
	searches := make([]providerSearch, 0, len(searchFilters))
	for _, sf := range searchFilters {
		searches = append(searches, providerSearch{filter: sf, active: true})
	}
	state := providerState{id: id, searches: searches, active: true}
	out := providerWorkerResult{id: id, records: make([]artwork.Artwork, 0, min(capLimit, 256))}
	seen := map[string]bool{}

	for len(out.records) < capLimit && state.active {
		if ctx.Err() != nil {
			out.truncated = true
			out.warnings = append(out.warnings, "catalog build reached its time budget")
			break
		}
		searchIndex := state.nextActiveSearch()
		if searchIndex < 0 {
			state.active = false
			break
		}
		search := &state.searches[searchIndex]
		page, pageErr := s.registry.Search(ctx, id, search.filter, search.cursor)
		if pageErr != nil {
			if ctx.Err() != nil {
				out.truncated = true
				out.warnings = append(out.warnings, "catalog build reached its time budget")
				break
			}
			out.warnings = append(out.warnings, fmt.Sprintf("%s is temporarily unavailable", id))
			search.active = false
			state.active = state.hasActiveSearch()
			continue
		}
		for _, item := range page.Artworks {
			if len(out.records) >= capLimit {
				out.truncated = true
				break
			}
			// Only record search provenance when the provider searched a single
			// specific subject (never stamp every subject onto an unrelated hit).
			if len(search.filter.Subjects) == 1 {
				item.Subjects = append(item.Subjects, search.filter.Subjects[0])
			}
			if seen[item.Key] || !filter.Matches(item) {
				continue
			}
			seen[item.Key] = true
			out.records = append(out.records, item)
		}
		if page.Next == nil {
			search.active = false
		} else {
			search.cursor = *page.Next
		}
		state.active = state.hasActiveSearch()
		if len(out.records) >= capLimit && state.active {
			out.truncated = true
		}
	}
	return out
}

func expandProviderSearchFilters(id string, filter artwork.Filter) []artwork.Filter {
	liveSearchProvider := id == "artic" || id == "cleveland" || id == "met" || id == "smk" || id == "vam"
	if !liveSearchProvider {
		return []artwork.Filter{filter}
	}
	// Split multi-subject filters into independent union searches so museum APIs
	// that AND terms together (AIC, SMK, V&A, Met) don't return zero hits.
	baseFilters := []artwork.Filter{filter}
	if len(filter.Subjects) > 1 {
		baseFilters = make([]artwork.Filter, 0, len(filter.Subjects))
		for _, subject := range filter.Subjects {
			sf := filter
			sf.Subjects = []string{subject}
			baseFilters = append(baseFilters, sf)
		}
	}
	// For providers whose API only takes a single work-type parameter, split
	// small work-type selections (e.g. ["painting", "drawing"]) so server-side
	// work-type filtering stays active instead of downloading pottery/furniture.
	if (id == "cleveland" || id == "artic" || id == "vam") && len(filter.WorkTypes) > 1 && len(filter.WorkTypes) <= 3 {
		expanded := make([]artwork.Filter, 0, len(baseFilters)*len(filter.WorkTypes))
		for _, bf := range baseFilters {
			for _, wt := range filter.WorkTypes {
				wf := bf
				wf.WorkTypes = []string{wt}
				expanded = append(expanded, wf)
			}
		}
		return expanded
	}
	return baseFilters
}

func (state *providerState) nextActiveSearch() int {
	for offset := 0; offset < len(state.searches); offset++ {
		index := (state.next + offset) % len(state.searches)
		if state.searches[index].active {
			state.next = (index + 1) % len(state.searches)
			return index
		}
	}
	return -1
}

func (state *providerState) hasActiveSearch() bool {
	for _, search := range state.searches {
		if search.active {
			return true
		}
	}
	return false
}
func uniqueWarnings(values []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" && !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	sort.Strings(out)
	return out
}
