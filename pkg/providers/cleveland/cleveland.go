package cleveland

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"github.com/boden/grafana-artwork-panel/pkg/artwork"
	"github.com/boden/grafana-artwork-panel/pkg/providers"
)

const (
	apiBase   = "https://openaccess-api.clevelandart.org"
	imageHost = "openaccess-cdn.clevelandart.org"
)

type Adapter struct {
	client   providers.JSONClient
	taxonomy *artwork.Taxonomy
}

func New() (*Adapter, error) {
	client, err := providers.NewAPIClient("cleveland", apiBase, "openaccess-api.clevelandart.org")
	if err != nil {
		return nil, err
	}
	return NewWithClient(client), nil
}
func NewWithClient(client providers.JSONClient) *Adapter {
	return &Adapter{client: client, taxonomy: artwork.DefaultTaxonomy()}
}
func (a *Adapter) ID() string          { return "cleveland" }
func (a *Adapter) DisplayName() string { return "Cleveland Museum of Art" }
func (a *Adapter) Capabilities() providers.Capabilities {
	return providers.Capabilities{ServerFilters: []string{"publicDomainOnly", "includeTags", "subjects"}, ReliableFields: []string{"date", "workType", "rights", "imageDimensions"}, Limitations: []string{"artist country coverage varies by record"}}
}

type response struct {
	Data []record `json:"data"`
	Info struct {
		Total int `json:"total"`
	} `json:"info"`
}
type record struct {
	ID           int      `json:"id"`
	Title        string   `json:"title"`
	CreationDate string   `json:"creation_date"`
	Type         string   `json:"type"`
	Technique    string   `json:"technique"`
	URL          string   `json:"url"`
	Creditline   string   `json:"creditline"`
	Copyright    string   `json:"copyright"`
	ShareLicense string   `json:"share_license_status"`
	OpenAccess   bool     `json:"open_access"`
	Culture      []string `json:"culture"`
	Department   string   `json:"department"`
	Topics       []string `json:"topics"`
	Creators     []struct {
		Description string `json:"description"`
		Role        string `json:"role"`
		Nationality string `json:"nationality"`
	} `json:"creators"`
	Images struct {
		Web struct {
			URL    string      `json:"url"`
			Width  flexibleInt `json:"width"`
			Height flexibleInt `json:"height"`
		} `json:"web"`
	} `json:"images"`
}

type flexibleInt int

func (value *flexibleInt) UnmarshalJSON(raw []byte) error {
	var number int
	if err := json.Unmarshal(raw, &number); err == nil {
		*value = flexibleInt(number)
		return nil
	}
	var text string
	if err := json.Unmarshal(raw, &text); err != nil {
		return err
	}
	parsed, err := strconv.Atoi(text)
	if err != nil {
		return err
	}
	*value = flexibleInt(parsed)
	return nil
}

func (a *Adapter) Search(ctx context.Context, filter artwork.Filter, cursor providers.Cursor) (providers.Page, error) {
	limit := providers.PageSize(filter.CatalogLimit)
	offset := providers.OffsetCursor(cursor)
	query := url.Values{"has_image": {"1"}, "limit": {providers.Int(limit)}, "skip": {providers.Int(offset)}}
	if filter.PublicDomainOnly {
		query.Set("cc0", "1")
	}
	if len(filter.WorkTypes) == 1 {
		if clevelandType := mapClevelandType(filter.WorkTypes[0]); clevelandType != "" {
			query.Set("type", clevelandType)
		}
	}
	if filter.YearMin != nil {
		query.Set("created_after", strconv.Itoa(*filter.YearMin))
	}
	if filter.YearMax != nil {
		query.Set("created_before", strconv.Itoa(*filter.YearMax))
	}
	terms := append(a.taxonomy.SearchQueries(a.ID(), filter.Subjects), filter.IncludeTags...)
	if len(terms) > 0 {
		query.Set("q", strings.Join(terms, " OR "))
	}
	var payload response
	if err := a.client.GetJSON(ctx, "/api/artworks/", query, &payload); err != nil {
		return providers.Page{}, err
	}
	items := make([]artwork.Artwork, 0, len(payload.Data))
	for _, source := range payload.Data {
		if item, ok := a.mapRecord(source); ok && filter.MatchesProviderResult(item) {
			items = append(items, item)
		}
	}
	nextOffset := offset + len(payload.Data)
	var next *providers.Cursor
	if len(payload.Data) > 0 && nextOffset < payload.Info.Total {
		next = &providers.Cursor{Offset: nextOffset}
	}
	return providers.Page{Artworks: items, Next: next, EstimatedTotal: payload.Info.Total}, nil
}
func (a *Adapter) Get(ctx context.Context, id string) (artwork.Artwork, error) {
	numeric, err := strconv.Atoi(id)
	if err != nil || numeric < 1 {
		return artwork.Artwork{}, fmt.Errorf("invalid Cleveland artwork ID")
	}
	var payload struct {
		Data record `json:"data"`
	}
	if err := a.client.GetJSON(ctx, "/api/artworks/"+strconv.Itoa(numeric), nil, &payload); err != nil {
		return artwork.Artwork{}, err
	}
	if payload.Data.ID == 0 {
		payload.Data.ID = numeric
	}
	item, ok := a.mapRecord(payload.Data)
	if !ok {
		return artwork.Artwork{}, fmt.Errorf("Cleveland artwork has no usable image")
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
	parsed, err := url.Parse(item.Image.UpstreamURL())
	if err != nil {
		return providers.ImageRequest{}, fmt.Errorf("invalid Cleveland image reference")
	}
	return providers.ImageRequest{URL: parsed, AllowedHosts: []string{imageHost}}, nil
}
func (a *Adapter) mapRecord(source record) (artwork.Artwork, bool) {
	if source.ID == 0 || source.Images.Web.URL == "" {
		return artwork.Artwork{}, false
	}
	id := strconv.Itoa(source.ID)
	artist := ""
	originHints := append([]string{}, source.Culture...)
	for _, creator := range source.Creators {
		if artist == "" && (creator.Role == "" || strings.Contains(strings.ToLower(creator.Role), "artist")) {
			artist = creator.Description
		}
		if creator.Nationality != "" {
			originHints = append(originHints, creator.Nationality)
		}
		if creator.Description != "" {
			originHints = append(originHints, creator.Description)
		}
	}
	countries := artwork.CountryCodes(originHints...)
	earliest, latest := artwork.ParseDate(source.CreationDate)
	public := source.OpenAccess || strings.EqualFold(source.ShareLicense, "CC0")
	subjects := a.taxonomy.Canonicalize(append(append([]string{}, source.Topics...), source.Department))
	sourceURL := "https://www.clevelandart.org/art/" + id
	if strings.HasPrefix(source.URL, "https://www.clevelandart.org/") {
		sourceURL = source.URL
	}
	rights := &artwork.RightsStatement{Label: source.ShareLicense}
	if rights.Label == "" {
		if public {
			rights.Label = "CC0"
		} else {
			rights.Label = source.Copyright
		}
	}
	workTypes := artwork.CanonicalWorkTypes(clean([]string{source.Type}), clean([]string{source.Technique}))
	if len(workTypes) == 0 {
		workTypes = clean([]string{source.Type})
	}
	item := artwork.Artwork{Key: artwork.NewKey(a.ID(), id), Provider: a.ID(), ProviderID: id, Title: strings.TrimSpace(source.Title), Artist: strings.TrimSpace(artist), ArtistCountries: artwork.CountryCodes(countries...), ArtistRegions: a.taxonomy.RegionsForCountries(countries), DateDisplay: source.CreationDate, YearEarliest: earliest, YearLatest: latest, WorkTypes: workTypes, Media: clean([]string{source.Technique}), Subjects: subjects, RawTags: rawTags("cleveland:topic", source.Topics), Places: clean(source.Culture), Styles: []string{}, PublicDomain: artwork.Bool(public), Rights: rights, SourceURL: sourceURL, Attribution: "Cleveland Museum of Art" + credit(source.Creditline), Image: artwork.ImageDescriptor{Kind: artwork.ImageDirect, ProviderAssetID: id, Width: int(source.Images.Web.Width), Height: int(source.Images.Web.Height), AltText: source.Title}}
	item.Image.SetUpstreamURL(source.Images.Web.URL)
	return item, item.Validate() == nil
}
func mapClevelandType(workType string) string {
	switch strings.ToLower(strings.TrimSpace(workType)) {
	case "painting":
		return "Painting"
	case "drawing":
		return "Drawing"
	case "print":
		return "Print"
	case "photograph":
		return "Photograph"
	case "sculpture":
		return "Sculpture"
	case "textile":
		return "Textile"
	}
	return ""
}
func credit(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	return "; " + value
}
func clean(values []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v != "" && !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}
func rawTags(namespace string, values []string) []artwork.NamespacedTag {
	out := make([]artwork.NamespacedTag, 0, len(values))
	for _, v := range clean(values) {
		out = append(out, artwork.NamespacedTag{Namespace: namespace, Value: v})
	}
	return out
}
func nationalityCode(value string) string {
	return artwork.CountryCode(value)
}
