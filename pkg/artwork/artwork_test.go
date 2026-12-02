package artwork

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

func TestFilterDefaultsAndFingerprintStability(t *testing.T) {
	var first, second Filter
	if err := json.Unmarshal([]byte(`{"providers":["met","artic"],"includeTags":[" Ship ","harbor"],"providerWeights":{"met":2,"artic":1}}`), &first); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(`{"includeTags":["harbor","ship"],"providers":["artic","met"],"providerWeights":{"artic":1,"met":2}}`), &second); err != nil {
		t.Fatal(err)
	}
	left, err := first.Canonical()
	if err != nil {
		t.Fatal(err)
	}
	if !left.PublicDomainOnly || left.CatalogLimit != 5000 || left.DateMode != "overlaps" || left.Weighting != "equalArtwork" {
		t.Fatalf("unexpected defaults: %#v", left)
	}
	a, err := Fingerprint(first)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Fingerprint(second)
	if err != nil {
		t.Fatal(err)
	}
	if a != b {
		t.Fatalf("equivalent filters differ: %s != %s", a, b)
	}
	var broader Filter
	if err := json.Unmarshal([]byte(`{"publicDomainOnly":false}`), &broader); err != nil {
		t.Fatal(err)
	}
	c, err := Fingerprint(broader)
	if err != nil {
		t.Fatal(err)
	}
	if a == c {
		t.Fatal("rights opt-out did not alter fingerprint")
	}
}
func TestDateParsing(t *testing.T) {
	tests := []struct {
		value      string
		start, end *int
	}{{"c. 1888", Year(1888), Year(1888)}, {"1890–1892", Year(1890), Year(1892)}, {"300-200 BCE", Year(-300), Year(-200)}, {"5th century BCE", Year(-499), Year(-400)}, {"unknown", nil, nil}}
	for _, test := range tests {
		start, end := ParseDate(test.value)
		if !reflect.DeepEqual(start, test.start) || !reflect.DeepEqual(end, test.end) {
			t.Errorf("ParseDate(%q)=(%v,%v), want (%v,%v)", test.value, start, end, test.start, test.end)
		}
	}
}
func TestSubjectMatchingAcceptsTitlesAndMetadataPhrases(t *testing.T) {
	filter, err := (Filter{Subjects: []string{"historical-scene"}, PublicDomainOnly: false, publicDomainProvided: true}).Canonical()
	if err != nil {
		t.Fatal(err)
	}
	item := validArtwork("met", "1")
	item.Subjects = nil
	item.Title = "A Historical Scene at the Harbour"
	if !filter.Matches(item) {
		t.Fatal("subject phrase in title did not match")
	}
	item.Title = "Portrait of a Merchant"
	item.RawTags = []NamespacedTag{{Namespace: "classification", Value: "historical scene"}}
	if !filter.Matches(item) {
		t.Fatal("hyphenated subject did not match spaced metadata phrase")
	}
	item.RawTags = nil
	if filter.Matches(item) {
		t.Fatal("unrelated title and metadata matched subject")
	}
}
func TestTaxonomySynonymsHierarchyAndPresets(t *testing.T) {
	taxonomy := DefaultTaxonomy()
	if taxonomy.Version() != "1" {
		t.Fatal("unexpected taxonomy version")
	}
	terms := taxonomy.Canonicalize([]string{"harbor", "ship"})
	for _, want := range []string{"harbour", "maritime", "vessel"} {
		if !contains(terms, want) {
			t.Fatalf("%q missing from %#v", want, terms)
		}
	}
	preset, err := taxonomy.ExpandPresets([]string{"harbours-and-ports"})
	if err != nil {
		t.Fatal(err)
	}
	if !contains(preset, "harbour") || !contains(preset, "maritime") {
		t.Fatalf("preset hierarchy not expanded: %#v", preset)
	}
	regions := taxonomy.RegionsForCountries([]string{"DK", "US"})
	if !contains(regions, "europe") || !contains(regions, "north-america") {
		t.Fatalf("regions not mapped: %#v", regions)
	}
}
func TestShuffleBagNoDuplicatesQuarantineAndBoundary(t *testing.T) {
	candidates := []string{"a:1", "a:2", "b:3", "b:4"}
	random := bytes.NewReader(make([]byte, 256))
	bag, err := NewShuffleBag("revision", candidates, random)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	first, _ := bag.Current()
	for {
		key, ok := bag.Current()
		if !ok {
			break
		}
		if seen[key] {
			t.Fatalf("duplicate %q in cycle", key)
		}
		seen[key] = true
		if key == "b:3" {
			if err := bag.Quarantine(key); err != nil {
				t.Fatal(err)
			}
		} else if err := bag.MarkDisplayed(key); err != nil {
			t.Fatal(err)
		}
	}
	if len(seen) != len(candidates) {
		t.Fatalf("saw %d candidates, want %d", len(seen), len(candidates))
	}
	last := bag.Last
	if err := bag.StartNextCycle(bytes.NewReader(make([]byte, 256))); err != nil {
		t.Fatal(err)
	}
	next, _ := bag.Current()
	if len(candidates) > 1 && next == last {
		t.Fatalf("new cycle repeated boundary item %q", last)
	}
	if next == "" || first == "" {
		t.Fatal("empty shuffle candidate")
	}
}
func TestSnapshotRevisionAndDefensiveCopy(t *testing.T) {
	item := validArtwork("met", "1")
	snapshot, err := NewSnapshot("fingerprint", []Artwork{item}, nil, false, time.Unix(100, 0), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	item.Subjects[0] = "mutated"
	stored, ok := snapshot.Artwork("met:1")
	if !ok {
		t.Fatal("snapshot item missing")
	}
	if stored.Subjects[0] == "mutated" {
		t.Fatal("snapshot retained caller-owned slice")
	}
	other, err := NewSnapshot("fingerprint", []Artwork{validArtwork("met", "1")}, nil, false, time.Unix(200, 0), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Revision != other.Revision {
		t.Fatal("same catalog produced different revision")
	}
	if snapshot.ID == other.ID {
		t.Fatal("snapshot IDs must be unique")
	}
}
func validArtwork(provider, id string) Artwork {
	return Artwork{Key: NewKey(provider, id), Provider: provider, ProviderID: id, Title: "Example", ArtistCountries: []string{}, ArtistRegions: []string{}, WorkTypes: []string{"painting"}, Media: []string{}, Subjects: []string{"landscape"}, RawTags: []NamespacedTag{}, Places: []string{}, Styles: []string{}, PublicDomain: Bool(true), SourceURL: "https://museum.example/1", Attribution: "Example Museum", Image: ImageDescriptor{Kind: ImageDirect, ProviderAssetID: id}}
}

func TestWorkTypeNormalizationAndPortraitExclusion(t *testing.T) {
	filter, err := (Filter{
		WorkTypes:        []string{"painting"},
		Subjects:         []string{"vessel"},
		ExcludeTags:      []string{"portrait"},
		PublicDomainOnly: false,
		publicDomainProvided: true,
	}).Canonical()
	if err != nil {
		t.Fatal(err)
	}
	ship := validArtwork("vam", "1")
	ship.WorkTypes = []string{"Oil painting"}
	ship.Title = "Tall Ship Entering Sydney Harbour"
	ship.Subjects = nil
	if !filter.Matches(ship) {
		t.Fatal("normalized work type 'Oil painting' and synonym 'ship' for 'vessel' did not match")
	}

	metPainting := validArtwork("met", "2")
	metPainting.WorkTypes = []string{"Paintings"}
	metPainting.Title = "Sailing Boat off the Coast"
	metPainting.Subjects = nil
	if !filter.Matches(metPainting) {
		t.Fatal("Met plural 'Paintings' did not match canonical 'painting'")
	}

	portrait := validArtwork("met", "3")
	portrait.WorkTypes = []string{"Paintings"}
	portrait.Title = "Portrait of a Naval Captain with Ship"
	portrait.Subjects = []string{"vessel"}
	if filter.Matches(portrait) {
		t.Fatal("portrait title was not excluded by excludeTags=['portrait']")
	}
}

func TestSearchQueriesAndCountryCodes(t *testing.T) {
	taxonomy := DefaultTaxonomy()
	queries := taxonomy.SearchQueries("cleveland", []string{"vessel", "settlement"})
	if contains(queries, "vessel") {
		t.Fatalf("SearchQueries should not query raw 'vessel' (returns pottery): %#v", queries)
	}
	if !contains(queries, "ship") || !contains(queries, "city") {
		t.Fatalf("expected 'ship' and 'city' in %#v", queries)
	}
	smkQueries := taxonomy.SearchQueries("smk", []string{"landscape", "harbour"})
	if !contains(smkQueries, "landskab") || !contains(smkQueries, "havn") {
		t.Fatalf("expected Danish search terms for SMK: %#v", smkQueries)
	}
	codes := CountryCodes("Australian (born England)", "Sydney, New South Wales")
	if !contains(codes, "AU") || !contains(codes, "GB") {
		t.Fatalf("expected AU and GB in %#v", codes)
	}
}
func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
