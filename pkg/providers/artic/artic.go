package artic

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/boden/grafana-artwork-panel/pkg/artwork"
	"github.com/boden/grafana-artwork-panel/pkg/providers"
)

const apiBase = "https://api.artic.edu"

type Adapter struct {
	client   providers.JSONClient
	taxonomy *artwork.Taxonomy
}

func New() (*Adapter, error) {
	client, err := providers.NewAPIClientWithLimit("artic", apiBase, 1, 1, "api.artic.edu")
	if err != nil {
		return nil, err
	}
	return NewWithClient(client), nil
}
func NewWithClient(client providers.JSONClient) *Adapter {
	return &Adapter{client: client, taxonomy: artwork.DefaultTaxonomy()}
}
func (a *Adapter) ID() string          { return "artic" }
func (a *Adapter) DisplayName() string { return "Art Institute of Chicago" }
func (a *Adapter) Capabilities() providers.Capabilities {
	return providers.Capabilities{ServerFilters: []string{"publicDomainOnly", "includeTags", "subjects"}, ReliableFields: []string{"date", "workType", "rights", "imageDimensions", "subjects"}, Limitations: []string{"artist origin is not consistently distinct from artwork place of origin"}}
}

type response struct {
	Data       []record `json:"data"`
	Pagination struct {
		Total       int `json:"total"`
		TotalPages  int `json:"total_pages"`
		CurrentPage int `json:"current_page"`
	} `json:"pagination"`
	Config struct {
		IIIFURL string `json:"iiif_url"`
	} `json:"config"`
}
type getResponse struct {
	Data   record `json:"data"`
	Config struct {
		IIIFURL string `json:"iiif_url"`
	} `json:"config"`
}
type record struct {
	ID            int      `json:"id"`
	Title         string   `json:"title"`
	DateDisplay   string   `json:"date_display"`
	DateStart     *int     `json:"date_start"`
	DateEnd       *int     `json:"date_end"`
	ArtistDisplay string   `json:"artist_display"`
	PlaceOfOrigin string   `json:"place_of_origin"`
	MediumDisplay string   `json:"medium_display"`
	ArtworkType   string   `json:"artwork_type_title"`
	TermTitles    []string `json:"term_titles"`
	StyleTitles   []string `json:"style_titles"`
	SubjectTitles []string `json:"subject_titles"`
	ImageID       string   `json:"image_id"`
	PublicDomain  *bool    `json:"is_public_domain"`
	APILink       string   `json:"api_link"`
	Thumbnail     struct {
		AltText string `json:"alt_text"`
		Width   int    `json:"width"`
		Height  int    `json:"height"`
	} `json:"thumbnail"`
	CreditLine string `json:"credit_line"`
	Copyright  string `json:"copyright_notice"`
}

const fields = "id,title,date_display,date_start,date_end,artist_display,place_of_origin,medium_display,artwork_type_title,term_titles,style_titles,subject_titles,image_id,is_public_domain,api_link,thumbnail,credit_line,copyright_notice"

func (a *Adapter) Search(ctx context.Context, filter artwork.Filter, cursor providers.Cursor) (providers.Page, error) {
	page := providers.PageCursor(cursor)
	limit := providers.PageSize(filter.CatalogLimit)
	query := url.Values{"page": {providers.Int(page)}, "limit": {providers.Int(limit)}, "fields": {fields}}
	if filter.PublicDomainOnly {
		query.Set("query[term][is_public_domain]", "true")
	} else if len(filter.WorkTypes) == 1 {
		if typeID := mapArticTypeID(filter.WorkTypes[0]); typeID != "" {
			query.Set("query[term][artwork_type_id]", typeID)
		}
	}
	terms := append(a.taxonomy.SearchQueries(a.ID(), filter.Subjects), filter.IncludeTags...)
	if len(terms) > 0 {
		query.Set("q", providers.SplitTerms(terms))
	}
	var payload response
	if err := a.client.GetJSON(ctx, "/api/v1/artworks/search", query, &payload); err != nil {
		return providers.Page{}, err
	}
	items := make([]artwork.Artwork, 0, len(payload.Data))
	for _, source := range payload.Data {
		if item, ok := a.mapRecord(source, payload.Config.IIIFURL); ok && filter.MatchesProviderResult(item) {
			items = append(items, item)
		}
	}
	var next *providers.Cursor
	if len(payload.Data) > 0 && page < payload.Pagination.TotalPages {
		next = &providers.Cursor{Page: page + 1}
	}
	return providers.Page{Artworks: items, Next: next, EstimatedTotal: payload.Pagination.Total}, nil
}
func (a *Adapter) Get(ctx context.Context, id string) (artwork.Artwork, error) {
	numeric, err := strconv.Atoi(id)
	if err != nil || numeric < 1 {
		return artwork.Artwork{}, fmt.Errorf("invalid AIC artwork ID")
	}
	query := url.Values{"fields": {fields}}
	var payload getResponse
	if err := a.client.GetJSON(ctx, "/api/v1/artworks/"+strconv.Itoa(numeric), query, &payload); err != nil {
		return artwork.Artwork{}, err
	}
	item, ok := a.mapRecord(payload.Data, payload.Config.IIIFURL)
	if !ok {
		return artwork.Artwork{}, fmt.Errorf("AIC artwork has no usable image")
	}
	return item, nil
}
func (a *Adapter) ResolveImage(ctx context.Context, item artwork.Artwork, size providers.ImageSize) (providers.ImageRequest, error) {
	if item.Provider != a.ID() {
		return providers.ImageRequest{}, fmt.Errorf("artwork belongs to another provider")
	}
	if item.Image.UpstreamURL() == "" {
		fresh, err := a.Get(ctx, item.ProviderID)
		if err != nil {
			return providers.ImageRequest{}, err
		}
		item = fresh
	}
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
	raw := strings.TrimSuffix(item.Image.UpstreamURL(), "/") + fmt.Sprintf("/full/%d,/0/default.jpg", width)
	parsed, err := url.Parse(raw)
	if err != nil {
		return providers.ImageRequest{}, fmt.Errorf("invalid AIC IIIF reference")
	}
	return providers.ImageRequest{URL: parsed, Headers: http.Header{"Referer": []string{item.SourceURL}, "User-Agent": []string{""}}, AllowedHosts: []string{"www.artic.edu"}}, nil
}
func (a *Adapter) mapRecord(source record, iiifBase string) (artwork.Artwork, bool) {
	if source.ID < 1 || source.ImageID == "" {
		return artwork.Artwork{}, false
	}
	id := strconv.Itoa(source.ID)
	title := strings.TrimSpace(source.Title)
	if title == "" {
		title = "Untitled"
	}
	earliest, latest := source.DateStart, source.DateEnd
	if earliest == nil || latest == nil {
		parsedStart, parsedEnd := artwork.ParseDate(source.DateDisplay)
		if earliest == nil {
			earliest = parsedStart
		}
		if latest == nil {
			latest = parsedEnd
		}
	}
	if earliest != nil && latest != nil && *earliest > *latest {
		earliest, latest = latest, earliest
	}
	tags := append(append([]string{}, source.SubjectTitles...), source.TermTitles...)
	rights := &artwork.RightsStatement{Label: source.Copyright}
	if rights.Label == "" && source.PublicDomain != nil && *source.PublicDomain {
		rights.Label = "CC0 / Public Domain"
		rights.URL = "https://creativecommons.org/publicdomain/zero/1.0/"
	}
	sourceURL := "https://www.artic.edu/artworks/" + id
	if strings.HasPrefix(source.APILink, "https://www.artic.edu/artworks/") {
		sourceURL = source.APILink
	}
	base := strings.TrimSuffix(iiifBase, "/")
	if base == "" {
		base = "https://www.artic.edu/iiif/2"
	}
	countries := artwork.CountryCodes(source.ArtistDisplay, source.PlaceOfOrigin)
	workTypes := artwork.CanonicalWorkTypes(nonempty(source.ArtworkType), nonempty(source.MediumDisplay))
	if len(workTypes) == 0 {
		workTypes = nonempty(source.ArtworkType)
	}
	item := artwork.Artwork{Key: artwork.NewKey(a.ID(), id), Provider: a.ID(), ProviderID: id, Title: title, Artist: artistName(source.ArtistDisplay), ArtistCountries: countries, ArtistRegions: a.taxonomy.RegionsForCountries(countries), DateDisplay: source.DateDisplay, YearEarliest: earliest, YearLatest: latest, WorkTypes: workTypes, Media: nonempty(source.MediumDisplay), Subjects: a.taxonomy.Canonicalize(tags), RawTags: rawTags(tags), Places: nonempty(source.PlaceOfOrigin), Styles: unique(source.StyleTitles), PublicDomain: source.PublicDomain, Rights: rights, SourceURL: sourceURL, Attribution: "Art Institute of Chicago" + credit(source.CreditLine), Image: artwork.ImageDescriptor{Kind: artwork.ImageIIIF, ProviderAssetID: source.ImageID, Width: source.Thumbnail.Width, Height: source.Thumbnail.Height, AltText: source.Thumbnail.AltText}}
	item.Image.SetUpstreamURL(base + "/" + url.PathEscape(source.ImageID))
	return item, item.Validate() == nil
}
func mapArticTypeID(workType string) string {
	switch strings.ToLower(strings.TrimSpace(workType)) {
	case "painting":
		return "1"
	case "photograph":
		return "2"
	case "sculpture":
		return "3"
	case "textile":
		return "5"
	case "drawing":
		return "14"
	case "print":
		return "18"
	}
	return ""
}
func artistName(display string) string {
	if index := strings.IndexByte(display, '\n'); index >= 0 {
		return strings.TrimSpace(display[:index])
	}
	return strings.TrimSpace(display)
}
func nonempty(value string) []string {
	value = strings.TrimSpace(value)
	if value == "" {
		return []string{}
	}
	return []string{value}
}
func unique(values []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" && !seen[value] {
			seen[value] = true
			out = append(out, value)
		}
	}
	return out
}
func rawTags(values []string) []artwork.NamespacedTag {
	out := []artwork.NamespacedTag{}
	for _, value := range unique(values) {
		out = append(out, artwork.NamespacedTag{Namespace: "artic:term", Value: value})
	}
	return out
}
func credit(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	return "; " + value
}
