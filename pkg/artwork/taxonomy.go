package artwork

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"

	appdata "github.com/boden/grafana-artwork-panel/data"
)

type taxonomyFile struct {
	Version string              `json:"version"`
	Terms   []taxonomyTerm      `json:"terms"`
	Presets map[string][]string `json:"presets"`
	Regions map[string][]string `json:"regions"`
}

type taxonomyTerm struct {
	ID       string   `json:"id"`
	Parents  []string `json:"parents"`
	Synonyms []string `json:"synonyms"`
}

type Taxonomy struct {
	version       string
	aliases       map[string]string
	parents       map[string][]string
	children      map[string][]string
	synonyms      map[string][]string
	presets       map[string][]string
	regions       map[string][]string
	countryRegion map[string][]string
	matchCache    sync.Map
}

func LoadTaxonomy(raw []byte) (*Taxonomy, error) {
	var file taxonomyFile
	if err := json.Unmarshal(raw, &file); err != nil {
		return nil, fmt.Errorf("decode taxonomy: %w", err)
	}
	if file.Version == "" {
		return nil, fmt.Errorf("taxonomy version is required")
	}
	t := &Taxonomy{
		version:       file.Version,
		aliases:       map[string]string{},
		parents:       map[string][]string{},
		children:      map[string][]string{},
		synonyms:      map[string][]string{},
		presets:       map[string][]string{},
		regions:       map[string][]string{},
		countryRegion: map[string][]string{},
	}
	for _, term := range file.Terms {
		id := normalize(term.ID)
		if id == "" {
			return nil, fmt.Errorf("taxonomy term has empty ID")
		}
		if _, exists := t.parents[id]; exists {
			return nil, fmt.Errorf("duplicate taxonomy term %q", id)
		}
		t.parents[id] = normalizedSet(term.Parents)
		t.synonyms[id] = normalizedSet(term.Synonyms)
		for _, alias := range append(term.Synonyms, id) {
			alias = normalize(alias)
			if existing, exists := t.aliases[alias]; exists && existing != id {
				return nil, fmt.Errorf("alias %q maps to multiple terms", alias)
			}
			t.aliases[alias] = id
		}
	}
	for id, parents := range t.parents {
		for _, parent := range parents {
			if _, ok := t.parents[parent]; !ok {
				return nil, fmt.Errorf("term %q has unknown parent %q", id, parent)
			}
			t.children[parent] = append(t.children[parent], id)
		}
	}
	for parent, kids := range t.children {
		t.children[parent] = normalizedSet(kids)
	}
	for preset, terms := range file.Presets {
		canonical := make([]string, 0, len(terms))
		for _, term := range terms {
			id, ok := t.aliases[normalize(term)]
			if !ok {
				return nil, fmt.Errorf("preset %q has unknown term %q", preset, term)
			}
			canonical = append(canonical, id)
		}
		t.presets[normalize(preset)] = normalizedSet(canonical)
	}
	for region, countries := range file.Regions {
		region = normalize(region)
		upper := make([]string, 0, len(countries))
		for _, country := range countries {
			country = strings.ToUpper(strings.TrimSpace(country))
			if len(country) != 2 {
				return nil, fmt.Errorf("invalid country %q", country)
			}
			upper = append(upper, country)
			t.countryRegion[country] = append(t.countryRegion[country], region)
		}
		sort.Strings(upper)
		t.regions[region] = upper
	}
	return t, nil
}

func DefaultTaxonomy() *Taxonomy {
	raw, err := appdata.Files.ReadFile("taxonomy/v1.json")
	if err != nil {
		panic(err)
	}
	taxonomy, err := LoadTaxonomy(raw)
	if err != nil {
		panic(err)
	}
	return taxonomy
}

func (t *Taxonomy) Version() string { return t.version }

func (t *Taxonomy) Canonicalize(values []string) []string {
	seen := map[string]struct{}{}
	var add func(string)
	add = func(id string) {
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		for _, parent := range t.parents[id] {
			add(parent)
		}
	}
	for _, value := range values {
		if id, ok := t.aliases[normalize(value)]; ok {
			add(id)
		}
	}
	out := make([]string, 0, len(seen))
	for id := range seen {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

func (t *Taxonomy) ExpandPresets(presets []string) ([]string, error) {
	seen := map[string]struct{}{}
	for _, preset := range presets {
		terms, ok := t.presets[normalize(preset)]
		if !ok {
			return nil, fmt.Errorf("unknown subject preset %q", preset)
		}
		for _, term := range terms {
			for _, expanded := range t.Canonicalize([]string{term}) {
				seen[expanded] = struct{}{}
			}
		}
	}
	out := make([]string, 0, len(seen))
	for term := range seen {
		out = append(out, term)
	}
	sort.Strings(out)
	return out, nil
}

func (t *Taxonomy) RegionsForCountries(countries []string) []string {
	seen := map[string]struct{}{}
	for _, country := range countries {
		for _, region := range t.countryRegion[strings.ToUpper(strings.TrimSpace(country))] {
			seen[region] = struct{}{}
		}
	}
	out := make([]string, 0, len(seen))
	for region := range seen {
		out = append(out, region)
	}
	sort.Strings(out)
	return out
}

// MatchTerms expands a canonical subject downward to itself, its child terms,
// and their synonyms so local title/tag matching works reliably even when
// museums don't use the exact canonical ID (e.g., "ship" for "vessel").
func (t *Taxonomy) MatchTerms(subjects []string) []string {
	if len(subjects) == 0 {
		return nil
	}
	cacheKey := strings.Join(subjects, "\x00")
	if cached, ok := t.matchCache.Load(cacheKey); ok {
		return cached.([]string)
	}
	seen := map[string]struct{}{}
	var walk func(string)
	walk = func(id string) {
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		for _, syn := range t.synonyms[id] {
			seen[syn] = struct{}{}
		}
		for _, child := range t.children[id] {
			walk(child)
		}
	}
	for _, raw := range subjects {
		norm := normalize(raw)
		if norm == "" {
			continue
		}
		if presetTerms, ok := t.presets[norm]; ok {
			for _, id := range presetTerms {
				walk(id)
			}
			continue
		}
		if id, ok := t.aliases[norm]; ok {
			walk(id)
			continue
		}
		seen[norm] = struct{}{}
	}
	out := make([]string, 0, len(seen))
	for term := range seen {
		out = append(out, term)
	}
	sort.Strings(out)
	t.matchCache.Store(cacheKey, out)
	return out
}

// SearchQueries converts canonical subject IDs into high-recall, museum-friendly
// query words. For example, "vessel" becomes "ship" rather than "vessel" (which
// returns pottery), and SMK adds Danish keywords.
func (t *Taxonomy) SearchQueries(providerID string, subjects []string) []string {
	primaryBySubject := map[string][]string{
		"landscape":        {"landscape"},
		"coast":            {"coast"},
		"mountain":         {"mountain"},
		"river":            {"river"},
		"pastoral":         {"pastoral"},
		"maritime":         {"seascape", "marine"},
		"harbour":          {"harbor", "harbour", "port"},
		"vessel":           {"ship", "sailing ship", "boat"},
		"shipwreck":        {"shipwreck"},
		"settlement":       {"city", "town", "village"},
		"city":             {"cityscape", "city"},
		"town":             {"town"},
		"village":          {"village"},
		"architecture":     {"architecture", "cathedral", "bridge"},
		"portrait":         {"portrait"},
		"still-life":       {"still life"},
		"animal":           {"animal"},
		"historical-scene": {"historical", "battle"},
	}
	danishBySubject := map[string][]string{
		"landscape":        {"landskab", "landscape"},
		"coast":            {"kyst", "coast"},
		"maritime":         {"marine", "hav", "seascape"},
		"harbour":          {"havn", "harbour"},
		"vessel":           {"skib", "ship"},
		"settlement":       {"by", "city"},
		"city":             {"by", "city"},
		"town":             {"by", "town"},
		"village":          {"landsby", "village"},
		"architecture":     {"arkitektur", "kirke", "architecture"},
		"portrait":         {"portræt", "portrait"},
		"still-life":       {"stilleben", "still life"},
		"animal":           {"dyr", "animal"},
		"historical-scene": {"historie", "historical"},
	}

	seen := map[string]bool{}
	out := []string{}
	add := func(term string) {
		term = normalize(term)
		if term != "" && !seen[term] {
			seen[term] = true
			out = append(out, term)
		}
	}
	for _, subject := range subjects {
		norm := normalize(subject)
		if id, ok := t.aliases[norm]; ok {
			norm = id
		}
		if providerID == "smk" {
			if words, ok := danishBySubject[norm]; ok {
				for _, w := range words {
					add(w)
				}
				continue
			}
		}
		if words, ok := primaryBySubject[norm]; ok {
			for _, w := range words {
				add(w)
			}
			continue
		}
		add(norm)
	}
	return out
}
