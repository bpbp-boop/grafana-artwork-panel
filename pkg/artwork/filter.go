package artwork

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

const DefaultCatalogLimit = 5000
const MaxCatalogLimit = 20000

var DefaultProviders = []string{"cleveland", "smk", "artic", "met", "vam", "aus-heritage", "nga", "wikimedia-classics"}

type DateMode string
type IncludeMatch string
type WeightingMode string

type Filter struct {
	Providers            []string           `json:"providers,omitempty"`
	WorkTypes            []string           `json:"workTypes,omitempty"`
	YearMin              *int               `json:"yearMin,omitempty"`
	YearMax              *int               `json:"yearMax,omitempty"`
	DateMode             DateMode           `json:"dateMode,omitempty"`
	IncludeUnknownDates  bool               `json:"includeUnknownDates,omitempty"`
	Subjects             []string           `json:"subjects,omitempty"`
	IncludeTags          []string           `json:"includeTags,omitempty"`
	IncludeMatch         IncludeMatch       `json:"includeMatch,omitempty"`
	ExcludeTags          []string           `json:"excludeTags,omitempty"`
	ExcludeReligious     bool               `json:"excludeReligious,omitempty"`
	ExcludeMythological  bool               `json:"excludeMythological,omitempty"`
	ExcludePortraits     bool               `json:"excludePortraits,omitempty"`
	ArtistInclude        []string           `json:"artistInclude,omitempty"`
	ArtistExclude        []string           `json:"artistExclude,omitempty"`
	ArtistCountries      []string           `json:"artistCountries,omitempty"`
	ArtistRegions        []string           `json:"artistRegions,omitempty"`
	PublicDomainOnly     bool               `json:"publicDomainOnly"`
	IncludeIncomplete    bool               `json:"includeIncomplete,omitempty"`
	Orientations         []string           `json:"orientations,omitempty"`
	MinImageWidth        int                `json:"minImageWidth,omitempty"`
	MinImageHeight       int                `json:"minImageHeight,omitempty"`
	Weighting            WeightingMode      `json:"weighting,omitempty"`
	ProviderWeights      map[string]float64 `json:"providerWeights,omitempty"`
	CatalogLimit         int                `json:"catalogLimit,omitempty"`
	publicDomainProvided bool
}

func (f *Filter) UnmarshalJSON(raw []byte) error {
	type plain Filter
	var decoded plain
	if err := json.Unmarshal(raw, &decoded); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return err
	}
	*f = Filter(decoded)
	_, f.publicDomainProvided = fields["publicDomainOnly"]
	return nil
}

func (f Filter) Canonical() (Filter, error) {
	if len(f.Providers) == 0 {
		f.Providers = append([]string(nil), DefaultProviders...)
	}
	if !f.publicDomainProvided {
		f.PublicDomainOnly = true
	}
	if f.DateMode == "" {
		f.DateMode = "overlaps"
	}
	if f.DateMode != "overlaps" && f.DateMode != "contained" {
		return Filter{}, fmt.Errorf("dateMode must be overlaps or contained")
	}
	if f.IncludeMatch == "" {
		f.IncludeMatch = "any"
	}
	if f.IncludeMatch != "any" && f.IncludeMatch != "all" {
		return Filter{}, fmt.Errorf("includeMatch must be any or all")
	}
	if f.Weighting == "" {
		f.Weighting = "equalArtwork"
	}
	if f.Weighting != "equalArtwork" && f.Weighting != "equalProvider" && f.Weighting != "custom" {
		return Filter{}, fmt.Errorf("invalid weighting mode")
	}
	if f.CatalogLimit == 0 {
		f.CatalogLimit = DefaultCatalogLimit
	}
	if f.CatalogLimit < 1 || f.CatalogLimit > MaxCatalogLimit {
		return Filter{}, fmt.Errorf("catalogLimit must be between 1 and %d", MaxCatalogLimit)
	}
	if f.YearMin != nil && f.YearMax != nil && *f.YearMin > *f.YearMax {
		return Filter{}, fmt.Errorf("yearMin cannot exceed yearMax")
	}
	if f.MinImageWidth < 0 || f.MinImageHeight < 0 {
		return Filter{}, fmt.Errorf("minimum image dimensions cannot be negative")
	}
	for provider, weight := range f.ProviderWeights {
		if weight <= 0 || weight > 1000 {
			return Filter{}, fmt.Errorf("invalid weight for provider %q", provider)
		}
	}
	f.Providers = normalizedSet(f.Providers)
	f.WorkTypes = normalizedSet(f.WorkTypes)
	f.Subjects = normalizedSet(f.Subjects)
	f.IncludeTags = normalizedSet(f.IncludeTags)
	f.ExcludeTags = normalizedSet(f.ExcludeTags)
	f.ArtistInclude = normalizedSet(f.ArtistInclude)
	f.ArtistExclude = normalizedSet(f.ArtistExclude)
	f.ArtistCountries = normalizedUpperSet(f.ArtistCountries)
	f.ArtistRegions = normalizedSet(f.ArtistRegions)
	f.Orientations = normalizedSet(f.Orientations)
	f.publicDomainProvided = true
	return f, nil
}

func Fingerprint(filter Filter) (string, error) {
	canonical, err := filter.Canonical()
	if err != nil {
		return "", err
	}
	canonical.publicDomainProvided = false
	raw, err := json.Marshal(canonical)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func (f Filter) Matches(a Artwork) bool {
	if f.PublicDomainOnly && (a.PublicDomain == nil || !*a.PublicDomain) {
		return false
	}
	if len(f.WorkTypes) > 0 {
		canonicalTypes := CanonicalWorkTypes(a.WorkTypes, a.Media)
		allTypes := append(normalizedSet(a.WorkTypes), canonicalTypes...)
		if !intersects(f.WorkTypes, allTypes) {
			return false
		}
	}
	if !matchDate(f, a) || !matchImage(f, a.Image) {
		return false
	}
	if len(f.ArtistCountries) > 0 && !intersects(f.ArtistCountries, normalizedUpperSet(a.ArtistCountries)) {
		return false
	}
	if len(f.ArtistRegions) > 0 && !intersects(f.ArtistRegions, normalizedSet(a.ArtistRegions)) {
		return false
	}
	artist := normalize(a.Artist)
	if len(f.ArtistInclude) > 0 && !containsAnyText(artist, f.ArtistInclude) {
		return false
	}
	if containsAnyText(artist, f.ArtistExclude) {
		return false
	}
	tags := artworkTags(a)
	if !matchesAnySubject(a, f.Subjects, tags) {
		return false
	}
	if len(f.IncludeTags) > 0 {
		if f.IncludeMatch == "all" && !containsAll(tags, f.IncludeTags) {
			return false
		}
		if f.IncludeMatch != "all" && !intersects(tags, f.IncludeTags) {
			return false
		}
	}
	if f.ExcludePortraits && LooksLikePortrait(a) {
		return false
	}
	if matchesExcludedTags(a, f.ExcludeTags, tags) {
		return false
	}
	if f.ExcludeReligious && (intersects(tags, []string{"religious", "biblical", "devotional"}) || looksReligiousTitle(a.Title)) {
		return false
	}
	if f.ExcludeMythological && intersects(tags, []string{"mythological"}) {
		return false
	}
	return true
}

// MatchesProviderResult applies every local constraint except Subjects. A provider
// search hit is itself evidence for the subject query; the catalog records that
// provenance before applying the complete filter again.
func (f Filter) MatchesProviderResult(a Artwork) bool {
	f.Subjects = nil
	return f.Matches(a)
}

var defaultTaxonomyCache = DefaultTaxonomy()

func matchesAnySubject(a Artwork, subjects, tags []string) bool {
	if len(subjects) == 0 {
		return true
	}
	expanded := defaultTaxonomyCache.MatchTerms(subjects)
	values := append([]string{a.Title}, tags...)
	for _, subject := range expanded {
		needle := normalizedSearchText(subject)
		if needle == "" {
			continue
		}
		for _, value := range values {
			haystack := normalizedSearchText(value)
			if containsWordOrPhrase(haystack, needle) {
				return true
			}
		}
	}
	return false
}

func matchesExcludedTags(a Artwork, excludeTags, tags []string) bool {
	if len(excludeTags) == 0 {
		return false
	}
	if intersects(tags, excludeTags) {
		return true
	}
	expanded := defaultTaxonomyCache.MatchTerms(excludeTags)
	if intersects(tags, expanded) {
		return true
	}
	for _, term := range expanded {
		if term == "portrait" && LooksLikePortrait(a) {
			return true
		}
	}
	title := normalizedSearchText(a.Title)
	for _, raw := range excludeTags {
		needle := normalizedSearchText(raw)
		if len(needle) >= 4 && containsWordOrPhrase(title, needle) {
			return true
		}
	}
	return false
}

func looksReligiousTitle(title string) bool {
	t := normalizedSearchText(title)
	if t == "" {
		return false
	}
	for _, phrase := range []string{
		"madonna", "virgin and child", "crucifixion", "annunciation",
		"nativity", "resurrection", "ascension", "last supper",
		"saint ", "st. ", "jesus ", "christ ", "baptism of christ",
		"adoration of the", "deposition", "pieta", "altarpiece",
	} {
		if strings.Contains(t, phrase) {
			return true
		}
	}
	return false
}

func containsWordOrPhrase(haystack, needle string) bool {
	if needle == "" || haystack == "" {
		return false
	}
	if haystack == needle {
		return true
	}
	// Require word boundaries for short terms so "sea" doesn't match "season"
	// or "art" doesn't match "portrait".
	if len(needle) <= 5 {
		paddedHaystack := " " + haystack + " "
		paddedNeedle := " " + needle + " "
		return strings.Contains(paddedHaystack, paddedNeedle)
	}
	return strings.Contains(haystack, needle)
}

func normalizedSearchText(value string) string {
	value = strings.NewReplacer("-", " ", "_", " ", "–", " ", "—", " ").Replace(value)
	return normalize(value)
}

func matchDate(f Filter, a Artwork) bool {
	if f.YearMin == nil && f.YearMax == nil {
		return true
	}
	if a.YearEarliest == nil || a.YearLatest == nil {
		return f.IncludeUnknownDates
	}
	min, max := -1<<30, 1<<30
	if f.YearMin != nil {
		min = *f.YearMin
	}
	if f.YearMax != nil {
		max = *f.YearMax
	}
	if f.DateMode == "contained" {
		return *a.YearEarliest >= min && *a.YearLatest <= max
	}
	return *a.YearLatest >= min && *a.YearEarliest <= max
}

func matchImage(f Filter, image ImageDescriptor) bool {
	if f.MinImageWidth > 0 && (image.Width == 0 || image.Width < f.MinImageWidth) {
		return false
	}
	if f.MinImageHeight > 0 && (image.Height == 0 || image.Height < f.MinImageHeight) {
		return false
	}
	if len(f.Orientations) == 0 {
		return true
	}
	if image.Width == 0 || image.Height == 0 {
		return f.IncludeIncomplete
	}
	orientation := "square"
	if image.Width > image.Height {
		orientation = "landscape"
	}
	if image.Height > image.Width {
		orientation = "portrait"
	}
	return intersects(f.Orientations, []string{orientation})
}

func artworkTags(a Artwork) []string {
	values := append([]string{}, a.Subjects...)
	values = append(values, a.Places...)
	values = append(values, a.Styles...)
	values = append(values, a.WorkTypes...)
	values = append(values, a.Media...)
	for _, tag := range a.RawTags {
		values = append(values, tag.Value)
	}
	return normalizedSet(values)
}

func normalize(value string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(value))), " ")
}
func normalizedSet(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if value = normalize(value); value != "" {
			seen[value] = struct{}{}
		}
	}
	out := make([]string, 0, len(seen))
	for value := range seen {
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}
func normalizedUpperSet(values []string) []string {
	normalized := make([]string, len(values))
	for i := range values {
		normalized[i] = strings.ToUpper(strings.TrimSpace(values[i]))
	}
	return normalizedSetPreserve(normalized)
}
func normalizedSetPreserve(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value != "" {
			if _, ok := seen[value]; !ok {
				seen[value] = struct{}{}
				out = append(out, value)
			}
		}
	}
	sort.Strings(out)
	return out
}
func intersects(left, right []string) bool {
	set := make(map[string]struct{}, len(left))
	for _, v := range left {
		set[v] = struct{}{}
	}
	for _, v := range right {
		if _, ok := set[v]; ok {
			return true
		}
	}
	return false
}
func containsAll(haystack, needles []string) bool {
	set := make(map[string]struct{}, len(haystack))
	for _, v := range haystack {
		set[v] = struct{}{}
	}
	for _, v := range needles {
		if _, ok := set[v]; !ok {
			return false
		}
	}
	return true
}
func containsAnyText(value string, terms []string) bool {
	for _, term := range terms {
		if strings.Contains(value, term) {
			return true
		}
	}
	return false
}

var yearPattern = regexp.MustCompile(`(?i)(-?\d{1,4})`)
var centuryPattern = regexp.MustCompile(`(?i)(\d{1,2})(?:st|nd|rd|th)\s+century`)

func ParseDate(display string) (*int, *int) {
	text := strings.TrimSpace(display)
	if text == "" {
		return nil, nil
	}
	bce := strings.Contains(strings.ToLower(text), "bc") || strings.Contains(strings.ToLower(text), "bce")
	if match := centuryPattern.FindStringSubmatch(text); len(match) == 2 {
		century, _ := strconv.Atoi(match[1])
		earliest, latest := (century-1)*100, century*100-1
		if bce {
			earliest, latest = -latest, -earliest
		}
		return Year(earliest), Year(latest)
	}
	matches := yearPattern.FindAllString(text, 2)
	if len(matches) == 0 {
		return nil, nil
	}
	years := make([]int, 0, len(matches))
	for _, match := range matches {
		year, err := strconv.Atoi(match)
		if err == nil {
			if bce && year > 0 {
				year = -year
			}
			years = append(years, year)
		}
	}
	if len(years) == 0 {
		return nil, nil
	}
	if len(years) == 1 {
		return Year(years[0]), Year(years[0])
	}
	if years[0] > years[1] {
		years[0], years[1] = years[1], years[0]
	}
	return Year(years[0]), Year(years[1])
}
