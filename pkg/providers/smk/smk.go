package smk

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/boden/grafana-artwork-panel/pkg/artwork"
	"github.com/boden/grafana-artwork-panel/pkg/providers"
)

const apiBase = "https://api.smk.dk"

type Adapter struct {
	client   providers.JSONClient
	taxonomy *artwork.Taxonomy
}

func New() (*Adapter, error) {
	client, err := providers.NewAPIClient("smk", apiBase, "api.smk.dk")
	if err != nil {
		return nil, err
	}
	return NewWithClient(client), nil
}
func NewWithClient(client providers.JSONClient) *Adapter {
	return &Adapter{client: client, taxonomy: artwork.DefaultTaxonomy()}
}
func (a *Adapter) ID() string          { return "smk" }
func (a *Adapter) DisplayName() string { return "SMK — National Gallery of Denmark" }
func (a *Adapter) Capabilities() providers.Capabilities {
	return providers.Capabilities{ServerFilters: []string{"includeTags", "subjects"}, ReliableFields: []string{"date", "workType", "rights", "image"}, Limitations: []string{"image dimensions are not consistently supplied"}}
}

type stringsValue []string

func (s *stringsValue) UnmarshalJSON(raw []byte) error {
	var list []string
	if json.Unmarshal(raw, &list) == nil {
		*s = list
		return nil
	}
	var one string
	if err := json.Unmarshal(raw, &one); err != nil {
		return err
	}
	if one != "" {
		*s = []string{one}
	}
	return nil
}

type dateValues []string

func (dates *dateValues) UnmarshalJSON(raw []byte) error {
	var values []string
	if json.Unmarshal(raw, &values) == nil {
		*dates = values
		return nil
	}
	var value string
	if json.Unmarshal(raw, &value) == nil {
		if value != "" {
			*dates = []string{value}
		}
		return nil
	}
	var periods []struct {
		Start  string `json:"start"`
		End    string `json:"end"`
		Period string `json:"period"`
	}
	if err := json.Unmarshal(raw, &periods); err != nil {
		return err
	}
	for _, period := range periods {
		value := strings.TrimSpace(period.Period)
		if value == "" {
			value = strings.TrimSpace(period.Start)
			if period.End != "" && period.End != period.Start {
				value += "–" + strings.TrimSpace(period.End)
			}
		}
		if value != "" {
			*dates = append(*dates, value)
		}
	}
	return nil
}

type response struct {
	Items []record `json:"items"`
	Found int      `json:"found"`
}
type record struct {
	ID           string `json:"id"`
	ObjectNumber string `json:"object_number"`
	Title        string `json:"title"`
	Titles       []struct {
		Title string `json:"title"`
	} `json:"titles"`
	Creator            stringsValue `json:"creator"`
	Artist             stringsValue `json:"artist"`
	CreatorNationality stringsValue `json:"creator_nationality"`
	Production         []struct {
		Creator            string `json:"creator"`
		CreatorNationality string `json:"creator_nationality"`
	} `json:"production"`
	ProductionDate dateValues   `json:"production_date"`
	ObjectType     stringsValue `json:"object_type"`
	ObjectNames    []struct {
		Name string `json:"name"`
	} `json:"object_names"`
	Techniques     stringsValue `json:"techniques"`
	Materials      stringsValue `json:"materials"`
	Subjects       stringsValue `json:"subject"`
	Keywords       stringsValue `json:"keywords"`
	ImageThumbnail string       `json:"image_thumbnail"`
	ImageNative    string       `json:"image_native"`
	ImageIIIFID    string       `json:"image_iiif_id"`
	PublicDomain   *bool        `json:"public_domain"`
	Rights         string       `json:"rights"`
	CreditLine     string       `json:"credit_line"`
	Width          int          `json:"image_width"`
	Height         int          `json:"image_height"`
}

func (a *Adapter) Search(ctx context.Context, filter artwork.Filter, cursor providers.Cursor) (providers.Page, error) {
	rows := providers.PageSize(filter.CatalogLimit)
	offset := providers.OffsetCursor(cursor)
	query := url.Values{"keys": {"*"}, "offset": {providers.Int(offset)}, "rows": {providers.Int(rows)}, "has_image": {"true"}}
	terms := append(append([]string{}, filter.Subjects...), filter.IncludeTags...)
	if len(terms) > 0 {
		query.Set("keys", providers.SplitTerms(terms))
	}
	var payload response
	if err := a.client.GetJSON(ctx, "/api/v1/art/search/", query, &payload); err != nil {
		return providers.Page{}, err
	}
	items := make([]artwork.Artwork, 0, len(payload.Items))
	for _, source := range payload.Items {
		if item, ok := a.mapRecord(source); ok && filter.MatchesProviderResult(item) {
			items = append(items, item)
		}
	}
	nextOffset := offset + len(payload.Items)
	var next *providers.Cursor
	if len(payload.Items) > 0 && nextOffset < payload.Found {
		next = &providers.Cursor{Offset: nextOffset}
	}
	return providers.Page{Artworks: items, Next: next, EstimatedTotal: payload.Found}, nil
}
func (a *Adapter) Get(ctx context.Context, id string) (artwork.Artwork, error) {
	if strings.TrimSpace(id) == "" || strings.ContainsAny(id, "/\\") {
		return artwork.Artwork{}, fmt.Errorf("invalid SMK artwork ID")
	}
	query := url.Values{"object_number": {id}}
	var payload response
	if err := a.client.GetJSON(ctx, "/api/v1/art", query, &payload); err != nil {
		return artwork.Artwork{}, err
	}
	if len(payload.Items) == 0 {
		return artwork.Artwork{}, fmt.Errorf("SMK artwork not found")
	}
	item, ok := a.mapRecord(payload.Items[0])
	if !ok {
		return artwork.Artwork{}, fmt.Errorf("SMK artwork has no usable image")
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
	raw := item.Image.UpstreamURL()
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
	parsed, err := url.Parse(raw)
	if err != nil {
		return providers.ImageRequest{}, fmt.Errorf("invalid SMK image reference")
	}
	return providers.ImageRequest{URL: parsed, AllowedHosts: []string{"iip.smk.dk"}}, nil
}
func (a *Adapter) mapRecord(source record) (artwork.Artwork, bool) {
	id := strings.TrimSpace(source.ObjectNumber)
	if id == "" {
		id = strings.TrimSpace(source.ID)
	}
	image := strings.TrimSpace(source.ImageIIIFID)
	if image == "" && strings.HasPrefix(source.ImageNative, "https://iip.smk.dk/") {
		image = source.ImageNative
	}
	if image == "" && strings.HasPrefix(source.ImageThumbnail, "https://iip.smk.dk/") {
		image = source.ImageThumbnail
	}
	if id == "" || image == "" {
		return artwork.Artwork{}, false
	}
	title := strings.TrimSpace(source.Title)
	if title == "" && len(source.Titles) > 0 {
		title = strings.TrimSpace(source.Titles[0].Title)
	}
	if title == "" {
		title = "Untitled"
	}
	dateDisplay := ""
	if len(source.ProductionDate) > 0 {
		dateDisplay = source.ProductionDate[0]
	}
	earliest, latest := artwork.ParseDate(dateDisplay)
	creators := append([]string{}, source.Creator...)
	creators = append(creators, source.Artist...)
	nationalities := append([]string{}, source.CreatorNationality...)
	for _, production := range source.Production {
		creators = append(creators, production.Creator)
		nationalities = append(nationalities, production.CreatorNationality)
	}
	countries := []string{}
	for _, nationality := range nationalities {
		if code := nationalityCode(nationality); code != "" {
			countries = append(countries, code)
		}
	}
	tags := append(append([]string{}, source.Subjects...), source.Keywords...)
	public := source.PublicDomain
	rights := &artwork.RightsStatement{Label: source.Rights}
	if rights.Label == "" && public != nil && *public {
		rights.Label = "Public domain"
	}
	types := []string(source.ObjectType)
	for _, objectName := range source.ObjectNames {
		types = append(types, objectName.Name)
	}
	if len(types) == 0 {
		types = []string{"artwork"}
	}
	item := artwork.Artwork{Key: artwork.NewKey(a.ID(), id), Provider: a.ID(), ProviderID: id, Title: title, Artist: first(unique(creators)), ArtistCountries: unique(countries), ArtistRegions: a.taxonomy.RegionsForCountries(countries), DateDisplay: dateDisplay, YearEarliest: earliest, YearLatest: latest, WorkTypes: unique(types), Media: unique(append([]string(source.Techniques), source.Materials...)), Subjects: a.taxonomy.Canonicalize(tags), RawTags: rawTags(tags), Places: []string{}, Styles: []string{}, PublicDomain: public, Rights: rights, SourceURL: "https://open.smk.dk/en/artwork/image/" + url.PathEscape(id), Attribution: "SMK — National Gallery of Denmark" + credit(source.CreditLine), Image: artwork.ImageDescriptor{Kind: artwork.ImageIIIF, ProviderAssetID: id, Width: source.Width, Height: source.Height, AltText: title}}
	item.Image.SetUpstreamURL(image)
	return item, item.Validate() == nil
}
func first(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return strings.TrimSpace(values[0])
}
func unique(values []string) []string {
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
func rawTags(values []string) []artwork.NamespacedTag {
	out := []artwork.NamespacedTag{}
	for _, v := range unique(values) {
		out = append(out, artwork.NamespacedTag{Namespace: "smk:subject", Value: v})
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
func nationalityCode(value string) string {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "danish", "dansk":
		return "DK"
	case "french", "fransk":
		return "FR"
	case "german", "tysk":
		return "DE"
	case "dutch", "hollandsk":
		return "NL"
	case "swedish", "svensk":
		return "SE"
	case "norwegian", "norsk":
		return "NO"
	case "italian", "italiensk":
		return "IT"
	case "british", "english", "britisk", "engelsk":
		return "GB"
	}
	return ""
}
