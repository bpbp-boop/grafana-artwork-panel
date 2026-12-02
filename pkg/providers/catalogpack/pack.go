// Package catalogpack implements a fast, offline-indexed Provider backed by
// curated static JSON/gzip catalog packs for no-API institutions (such as
// Australian State Libraries, Wikimedia Commons GLAM collections) and bulk
// museum open-data dumps (such as National Gallery of Art, Washington).
package catalogpack

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/boden/grafana-artwork-panel/pkg/artwork"
	"github.com/boden/grafana-artwork-panel/pkg/providers"
)

const userAgent = "GrafanaArtworkPanel/0.2 (+https://github.com/bpbp-boop/grafana-artwork-panel)"

// Pack describes an offline-harvested public-domain artwork catalog.
type Pack struct {
	Version      string       `json:"version"`
	ID           string       `json:"id"`
	DisplayName  string       `json:"displayName"`
	AllowedHosts []string     `json:"allowedHosts"`
	Limitations  []string     `json:"limitations,omitempty"`
	Records      []PackRecord `json:"records"`
}

// PackRecord is a compact, human-auditable record serialized into a pack file.
type PackRecord struct {
	ID              string   `json:"id"`
	Title           string   `json:"title"`
	Artist          string   `json:"artist,omitempty"`
	ArtistCountries []string `json:"artistCountries,omitempty"`
	DateDisplay     string   `json:"dateDisplay,omitempty"`
	YearEarliest    *int     `json:"yearEarliest,omitempty"`
	YearLatest      *int     `json:"yearLatest,omitempty"`
	WorkTypes       []string `json:"workTypes,omitempty"`
	Media           []string `json:"media,omitempty"`
	Subjects        []string `json:"subjects,omitempty"`
	Tags            []string `json:"tags,omitempty"`
	Places          []string `json:"places,omitempty"`
	Styles          []string `json:"styles,omitempty"`
	PublicDomain    *bool    `json:"publicDomain,omitempty"`
	RightsLabel     string   `json:"rightsLabel,omitempty"`
	RightsURL       string   `json:"rightsUrl,omitempty"`
	SourceURL       string   `json:"sourceUrl"`
	Attribution     string   `json:"attribution"`
	ImageURL        string   `json:"imageUrl"`
	ImageKind       string   `json:"imageKind,omitempty"`
	Width           int      `json:"width,omitempty"`
	Height          int      `json:"height,omitempty"`
}

// Adapter serves a static catalog pack through the standard Provider contract.
type Adapter struct {
	id           string
	displayName  string
	allowedHosts []string
	limitations  []string
	items        []artwork.Artwork
	byID         map[string]artwork.Artwork
}

// LoadJSON constructs a catalogpack Adapter from raw JSON bytes.
func LoadJSON(raw []byte) (*Adapter, error) {
	var pack Pack
	if err := json.Unmarshal(raw, &pack); err != nil {
		return nil, fmt.Errorf("decode catalog pack: %w", err)
	}
	return New(pack)
}

// LoadGzip constructs a catalogpack Adapter from gzip-compressed JSON bytes.
func LoadGzip(raw []byte) (*Adapter, error) {
	reader, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("open gzip catalog pack: %w", err)
	}
	defer reader.Close()
	decoded, err := io.ReadAll(io.LimitReader(reader, 64<<20))
	if err != nil {
		return nil, fmt.Errorf("read gzip catalog pack: %w", err)
	}
	return LoadJSON(decoded)
}

// LoadFile constructs a catalogpack Adapter from a .json or .json.gz file.
func LoadFile(path string) (*Adapter, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read catalog pack %q: %w", path, err)
	}
	if strings.HasSuffix(strings.ToLower(path), ".gz") {
		return LoadGzip(raw)
	}
	return LoadJSON(raw)
}

// New validates and normalizes a Pack into an in-memory Provider.
func New(pack Pack) (*Adapter, error) {
	id := strings.TrimSpace(pack.ID)
	if id == "" {
		return nil, fmt.Errorf("catalog pack ID is required")
	}
	displayName := strings.TrimSpace(pack.DisplayName)
	if displayName == "" {
		displayName = id
	}
	allowedSet := map[string]bool{}
	allowedHosts := make([]string, 0, len(pack.AllowedHosts))
	for _, host := range pack.AllowedHosts {
		host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
		if host != "" && !allowedSet[host] {
			allowedSet[host] = true
			allowedHosts = append(allowedHosts, host)
		}
	}
	if len(allowedHosts) == 0 {
		return nil, fmt.Errorf("catalog pack %q must declare at least one allowed image host", id)
	}

	taxonomy := artwork.DefaultTaxonomy()
	items := make([]artwork.Artwork, 0, len(pack.Records))
	byID := make(map[string]artwork.Artwork, len(pack.Records))

	for _, rec := range pack.Records {
		item, ok := normalizeRecord(id, displayName, allowedSet, taxonomy, rec)
		if !ok {
			continue
		}
		if _, exists := byID[item.ProviderID]; exists {
			continue
		}
		byID[item.ProviderID] = item
		items = append(items, item)
	}

	return &Adapter{
		id:           id,
		displayName:  displayName,
		allowedHosts: allowedHosts,
		limitations:  append([]string(nil), pack.Limitations...),
		items:        items,
		byID:         byID,
	}, nil
}

func normalizeRecord(providerID, displayName string, allowedHosts map[string]bool, taxonomy *artwork.Taxonomy, rec PackRecord) (artwork.Artwork, bool) {
	recID := strings.TrimSpace(rec.ID)
	imageURL := strings.TrimSpace(rec.ImageURL)
	if recID == "" || imageURL == "" || strings.ContainsAny(recID, "/\\") {
		return artwork.Artwork{}, false
	}
	parsedImg, err := url.Parse(imageURL)
	if err != nil || parsedImg.Scheme != "https" || !allowedHosts[strings.ToLower(strings.TrimSuffix(parsedImg.Hostname(), "."))] {
		return artwork.Artwork{}, false
	}
	title := strings.TrimSpace(rec.Title)
	if title == "" {
		title = "Untitled"
	}
	earliest, latest := rec.YearEarliest, rec.YearLatest
	if earliest == nil || latest == nil {
		pStart, pEnd := artwork.ParseDate(rec.DateDisplay)
		if earliest == nil {
			earliest = pStart
		}
		if latest == nil {
			latest = pEnd
		}
	}
	if earliest != nil && latest != nil && *earliest > *latest {
		earliest, latest = latest, earliest
	}

	countries := artwork.CountryCodes(append(append([]string{}, rec.ArtistCountries...), rec.Places...)...)
	workTypes := artwork.CanonicalWorkTypes(rec.WorkTypes, rec.Media)
	if len(workTypes) == 0 {
		workTypes = []string{"painting"}
	}
	combinedTags := append(append([]string{}, rec.Subjects...), rec.Tags...)
	canonicalSubjects := taxonomy.Canonicalize(combinedTags)

	rawTags := make([]artwork.NamespacedTag, 0, len(rec.Tags))
	for _, t := range cleanStrings(rec.Tags) {
		rawTags = append(rawTags, artwork.NamespacedTag{Namespace: providerID + ":tag", Value: t})
	}

	pd := rec.PublicDomain
	if pd == nil {
		pd = artwork.Bool(true)
	}
	rightsLabel := strings.TrimSpace(rec.RightsLabel)
	if rightsLabel == "" && *pd {
		rightsLabel = "Public domain"
	}
	rights := &artwork.RightsStatement{Label: rightsLabel, URL: strings.TrimSpace(rec.RightsURL)}

	attribution := strings.TrimSpace(rec.Attribution)
	if attribution == "" {
		attribution = displayName
	}
	sourceURL := strings.TrimSpace(rec.SourceURL)
	if sourceURL == "" {
		return artwork.Artwork{}, false
	}

	kind := artwork.ImageDirect
	if strings.EqualFold(strings.TrimSpace(rec.ImageKind), "iiif") {
		kind = artwork.ImageIIIF
	}

	item := artwork.Artwork{
		Key:             artwork.NewKey(providerID, recID),
		Provider:        providerID,
		ProviderID:      recID,
		Title:           title,
		Artist:          strings.TrimSpace(rec.Artist),
		ArtistCountries: countries,
		ArtistRegions:   taxonomy.RegionsForCountries(countries),
		DateDisplay:     strings.TrimSpace(rec.DateDisplay),
		YearEarliest:    earliest,
		YearLatest:      latest,
		WorkTypes:       workTypes,
		Media:           cleanStrings(rec.Media),
		Subjects:        canonicalSubjects,
		RawTags:         rawTags,
		Places:          cleanStrings(rec.Places),
		Styles:          cleanStrings(rec.Styles),
		PublicDomain:    pd,
		Rights:          rights,
		SourceURL:       sourceURL,
		Attribution:     attribution,
		Image: artwork.ImageDescriptor{
			Kind:            kind,
			ProviderAssetID: recID,
			Width:           rec.Width,
			Height:          rec.Height,
			AltText:         title,
		},
	}
	item.Image.SetUpstreamURL(imageURL)
	return item, item.Validate() == nil
}

func (a *Adapter) ID() string          { return a.id }
func (a *Adapter) DisplayName() string { return a.displayName }

// AllowedHosts returns the allowlisted image hostnames declared by this pack.
func (a *Adapter) AllowedHosts() []string {
	return append([]string(nil), a.allowedHosts...)
}

// Count returns the total number of validated artworks in this pack.
func (a *Adapter) Count() int { return len(a.items) }

func (a *Adapter) Capabilities() providers.Capabilities {
	return providers.Capabilities{
		ServerFilters:  []string{"publicDomainOnly", "workTypes", "yearMin", "yearMax", "subjects", "includeTags", "excludeTags", "artistCountries", "artistRegions", "orientations"},
		ReliableFields: []string{"date", "workType", "rights", "subjects", "artistCountries", "image"},
		Limitations:    append([]string(nil), a.limitations...),
	}
}

func (a *Adapter) Search(_ context.Context, filter artwork.Filter, cursor providers.Cursor) (providers.Page, error) {
	offset := providers.OffsetCursor(cursor)
	pageSize := filter.CatalogLimit
	if pageSize <= 0 {
		pageSize = artwork.DefaultCatalogLimit
	}
	matched := make([]artwork.Artwork, 0, min(pageSize, len(a.items)))
	matchedTotal := 0
	for _, item := range a.items {
		if !filter.Matches(item) {
			continue
		}
		if matchedTotal >= offset && len(matched) < pageSize {
			matched = append(matched, item)
		}
		matchedTotal++
	}
	var next *providers.Cursor
	if offset+len(matched) < matchedTotal {
		next = &providers.Cursor{Offset: offset + len(matched)}
	}
	return providers.Page{Artworks: matched, Next: next, EstimatedTotal: matchedTotal}, nil
}

func (a *Adapter) Get(_ context.Context, id string) (artwork.Artwork, error) {
	item, ok := a.byID[id]
	if !ok {
		return artwork.Artwork{}, fmt.Errorf("artwork %q not found in pack %q", id, a.id)
	}
	return item, nil
}

func (a *Adapter) ResolveImage(_ context.Context, item artwork.Artwork, size providers.ImageSize) (providers.ImageRequest, error) {
	if item.Provider != a.id {
		return providers.ImageRequest{}, fmt.Errorf("artwork belongs to another provider")
	}
	if item.Image.UpstreamURL() == "" {
		stored, ok := a.byID[item.ProviderID]
		if !ok {
			return providers.ImageRequest{}, fmt.Errorf("artwork %q not found in pack %q", item.ProviderID, a.id)
		}
		item = stored
	}
	raw := item.Image.UpstreamURL()
	if item.Image.Kind == artwork.ImageIIIF {
		width := size.Width
		if width < 1 {
			width = 1600
		}
		if width > 4096 {
			width = 4096
		}
		if item.Image.Width > 0 && width > item.Image.Width {
			width = item.Image.Width
		}
		if strings.Contains(raw, "/full/") {
			prefix, rest, _ := strings.Cut(raw, "/full/")
			if slash := strings.Index(rest, "/"); slash >= 0 {
				raw = prefix + fmt.Sprintf("/full/%d,", width) + rest[slash:]
			}
		} else {
			raw = strings.TrimSuffix(raw, "/") + fmt.Sprintf("/full/%d,/0/default.jpg", width)
		}
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return providers.ImageRequest{}, fmt.Errorf("invalid pack image URL")
	}
	return providers.ImageRequest{
		URL:          parsed,
		Headers:      http.Header{"User-Agent": []string{userAgent}},
		AllowedHosts: append([]string(nil), a.allowedHosts...),
	}, nil
}

func cleanStrings(values []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}
