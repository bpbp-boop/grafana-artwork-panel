package vam

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/boden/grafana-artwork-panel/pkg/artwork"
	"github.com/boden/grafana-artwork-panel/pkg/providers"
)

const apiBase = "https://api.vam.ac.uk"

type Adapter struct {
	client   providers.JSONClient
	taxonomy *artwork.Taxonomy
}

func New() (*Adapter, error) {
	client, err := providers.NewAPIClientWithLimit("vam", apiBase, 1, 1, "api.vam.ac.uk")
	if err != nil {
		return nil, err
	}
	return NewWithClient(client), nil
}
func NewWithClient(client providers.JSONClient) *Adapter {
	return &Adapter{client: client, taxonomy: artwork.DefaultTaxonomy()}
}
func (a *Adapter) ID() string          { return "vam" }
func (a *Adapter) DisplayName() string { return "Victoria and Albert Museum" }
func (a *Adapter) Capabilities() providers.Capabilities {
	return providers.Capabilities{ServerFilters: []string{"publicDomainOnly", "includeTags", "subjects"}, ReliableFields: []string{"date", "workType", "image"}, Limitations: []string{"rights and artist-origin metadata coverage varies"}}
}

type response struct {
	Records []record `json:"records"`
	Info    struct {
		RecordCount int `json:"record_count"`
		Pages       int `json:"pages"`
		Page        int `json:"page"`
	} `json:"info"`
}
type getResponse struct {
	Meta struct {
		Images struct {
			PrimaryThumbnail string `json:"_primary_thumbnail"`
			IIIFImage        string `json:"_iiif_image"`
			Metadata         []struct {
				Copyright string `json:"copyright"`
			} `json:"_images_meta"`
		} `json:"images"`
	} `json:"meta"`
	Record detailRecord `json:"record"`
}
type detailRecord struct {
	SystemNumber     string `json:"systemNumber"`
	ObjectType       string `json:"objectType"`
	BriefDescription string `json:"briefDescription"`
	PrimaryTitle     string `json:"_primaryTitle"`
	PrimaryDate      string `json:"_primaryDate"`
	PrimaryPlace     string `json:"_primaryPlace"`
	Titles           []struct {
		Title string `json:"title"`
		Text  string `json:"text"`
	} `json:"titles"`
	ArtistMakerPerson []struct {
		Name struct {
			Text string `json:"text"`
		} `json:"name"`
		Association struct {
			Text string `json:"text"`
		} `json:"association"`
	} `json:"artistMakerPerson"`
	PrimaryMaker struct {
		Name        string `json:"name"`
		Association string `json:"association"`
		Place       string `json:"place"`
	} `json:"_primaryMaker"`
	Images struct {
		PrimaryThumbnail string `json:"_primary_thumbnail"`
		IIIFBase         string `json:"_iiif_image_base_url"`
		Width            int    `json:"width"`
		Height           int    `json:"height"`
	} `json:"_images"`
	IIIFBase       string      `json:"_iiif_image_base_url"`
	Materials      []textField `json:"materials"`
	Techniques     []textField `json:"techniques"`
	Categories     []textField `json:"categories"`
	Subjects       []textField `json:"subjects"`
	Places         []textField `json:"places"`
	Styles         []textField `json:"styles"`
	ImageReuse     *bool       `json:"image_reuse"`
	Rights         string      `json:"rights"`
	PlacesOfOrigin []struct {
		Place textField `json:"place"`
	} `json:"placesOfOrigin"`
	ProductionDates []struct {
		Date struct {
			Text string `json:"text"`
		} `json:"date"`
	} `json:"productionDates"`
	CreditLine string `json:"creditLine"`
}
type textField struct {
	Text string `json:"text"`
}

func (field *textField) UnmarshalJSON(raw []byte) error {
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		field.Text = text
		return nil
	}
	type plain textField
	return json.Unmarshal(raw, (*plain)(field))
}

type record struct {
	SystemNumber string `json:"systemNumber"`
	ObjectType   string `json:"objectType"`
	PrimaryTitle string `json:"_primaryTitle"`
	PrimaryDate  string `json:"_primaryDate"`
	PrimaryPlace string `json:"_primaryPlace"`
	PrimaryMaker struct {
		Name        string `json:"name"`
		Association string `json:"association"`
		Place       string `json:"place"`
	} `json:"_primaryMaker"`
	Images struct {
		PrimaryThumbnail string `json:"_primary_thumbnail"`
		IIIFBase         string `json:"_iiif_image_base_url"`
		Width            int    `json:"width"`
		Height           int    `json:"height"`
	} `json:"_images"`
	IIIFBase   string   `json:"_iiif_image_base_url"`
	Materials  []string `json:"materials"`
	Techniques []string `json:"techniques"`
	Categories []string `json:"categories"`
	Subjects   []string `json:"subjects"`
	Styles     []string `json:"styles"`
	Places     []string `json:"places"`
	ImageReuse *bool    `json:"image_reuse"`
	Rights     string   `json:"rights"`
	CreditLine string   `json:"creditLine"`
}

func (a *Adapter) Search(ctx context.Context, filter artwork.Filter, cursor providers.Cursor) (providers.Page, error) {
	page := providers.PageCursor(cursor)
	size := providers.PageSize(filter.CatalogLimit)
	query := url.Values{"images_exist": {"1"}, "page": {providers.Int(page)}, "page_size": {providers.Int(size)}}
	if filter.PublicDomainOnly {
		query.Set("image_reuse", "1")
	}
	if len(filter.WorkTypes) == 1 {
		if wt := mapVamType(filter.WorkTypes[0]); wt != "" {
			query.Set("q_object_type", wt)
		}
	}
	if filter.YearMin != nil {
		query.Set("year_made_from", providers.Int(*filter.YearMin))
	}
	if filter.YearMax != nil {
		query.Set("year_made_to", providers.Int(*filter.YearMax))
	}
	terms := append(a.taxonomy.SearchQueries(a.ID(), filter.Subjects), filter.IncludeTags...)
	if len(terms) > 0 {
		query.Set("q", providers.SplitTerms(terms))
	}
	var payload response
	if err := a.client.GetJSON(ctx, "/v2/objects/search", query, &payload); err != nil {
		return providers.Page{}, err
	}
	items := make([]artwork.Artwork, 0, len(payload.Records))
	for _, source := range payload.Records {
		item, ok := a.mapRecord(source)
		if ok && filter.PublicDomainOnly && item.PublicDomain == nil {
			item.PublicDomain = artwork.Bool(true)
			if item.Rights == nil || item.Rights.Label == "" {
				item.Rights = &artwork.RightsStatement{Label: "Reusable/open access"}
			}
		}
		if ok && filter.MatchesProviderResult(item) {
			items = append(items, item)
		}
	}
	var next *providers.Cursor
	if len(payload.Records) > 0 && page < payload.Info.Pages {
		next = &providers.Cursor{Page: page + 1}
	}
	return providers.Page{Artworks: items, Next: next, EstimatedTotal: payload.Info.RecordCount}, nil
}
func (a *Adapter) Get(ctx context.Context, id string) (artwork.Artwork, error) {
	if strings.TrimSpace(id) == "" || strings.ContainsAny(id, "/\\") {
		return artwork.Artwork{}, fmt.Errorf("invalid V&A artwork ID")
	}
	var payload getResponse
	if err := a.client.GetJSON(ctx, "/v2/museumobject/"+url.PathEscape(id), nil, &payload); err != nil {
		return artwork.Artwork{}, err
	}
	item, ok := a.mapDetail(payload)
	if !ok {
		return artwork.Artwork{}, fmt.Errorf("V&A artwork has no usable image")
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
	raw := item.Image.UpstreamURL()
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
		return providers.ImageRequest{}, fmt.Errorf("invalid V&A IIIF reference")
	}
	return providers.ImageRequest{URL: parsed, AllowedHosts: []string{"framemark.vam.ac.uk"}}, nil
}

func (a *Adapter) mapDetail(source getResponse) (artwork.Artwork, bool) {
	summary := record{
		SystemNumber: source.Record.SystemNumber,
		ObjectType:   source.Record.ObjectType,
		PrimaryTitle: source.Record.PrimaryTitle,
		PrimaryDate:  source.Record.PrimaryDate,
		PrimaryPlace: source.Record.PrimaryPlace,
		IIIFBase:     source.Record.IIIFBase,
		ImageReuse:   source.Record.ImageReuse,
		Rights:       source.Record.Rights,
		CreditLine:   source.Record.CreditLine,
	}
	summary.PrimaryMaker.Name = source.Record.PrimaryMaker.Name
	summary.PrimaryMaker.Association = source.Record.PrimaryMaker.Association
	summary.PrimaryMaker.Place = source.Record.PrimaryMaker.Place
	summary.Images.PrimaryThumbnail = source.Record.Images.PrimaryThumbnail
	summary.Images.IIIFBase = source.Record.Images.IIIFBase
	summary.Images.Width = source.Record.Images.Width
	summary.Images.Height = source.Record.Images.Height
	for _, title := range source.Record.Titles {
		if summary.PrimaryTitle = strings.TrimSpace(title.Title); summary.PrimaryTitle == "" {
			summary.PrimaryTitle = strings.TrimSpace(title.Text)
		}
		if summary.PrimaryTitle != "" {
			break
		}
	}
	if summary.PrimaryTitle == "" {
		summary.PrimaryTitle = strings.TrimSpace(source.Record.BriefDescription)
	}
	if len(source.Record.ArtistMakerPerson) > 0 {
		summary.PrimaryMaker.Name = source.Record.ArtistMakerPerson[0].Name.Text
	}
	if len(source.Record.ProductionDates) > 0 {
		summary.PrimaryDate = source.Record.ProductionDates[0].Date.Text
	}
	if len(source.Record.PlacesOfOrigin) > 0 {
		summary.PrimaryPlace = source.Record.PlacesOfOrigin[0].Place.Text
	}
	summary.Materials = textValues(source.Record.Materials)
	summary.Techniques = textValues(source.Record.Techniques)
	summary.Categories = textValues(source.Record.Categories)
	summary.Subjects = textValues(source.Record.Subjects)
	summary.Places = textValues(source.Record.Places)
	summary.Styles = textValues(source.Record.Styles)
	if source.Meta.Images.IIIFImage != "" {
		summary.Images.IIIFBase = source.Meta.Images.IIIFImage
	}
	if source.Meta.Images.PrimaryThumbnail != "" {
		summary.Images.PrimaryThumbnail = source.Meta.Images.PrimaryThumbnail
	}
	if len(source.Meta.Images.Metadata) > 0 {
		summary.Rights = source.Meta.Images.Metadata[0].Copyright
	}
	return a.mapRecord(summary)
}

func textValues(fields []textField) []string {
	values := make([]string, 0, len(fields))
	for _, field := range fields {
		values = append(values, field.Text)
	}
	return values
}
func (a *Adapter) mapRecord(source record) (artwork.Artwork, bool) {
	id := strings.TrimSpace(source.SystemNumber)
	image := source.Images.IIIFBase
	if image == "" {
		image = source.IIIFBase
	}
	if image == "" {
		image = source.Images.PrimaryThumbnail
	}
	if id == "" || image == "" {
		return artwork.Artwork{}, false
	}
	title := strings.TrimSpace(source.PrimaryTitle)
	if title == "" {
		title = "Untitled"
	}
	earliest, latest := artwork.ParseDate(source.PrimaryDate)
	countries := artwork.CountryCodes(source.PrimaryMaker.Place, source.PrimaryPlace)
	tags := append(append([]string{}, source.Subjects...), source.Categories...)
	rights := &artwork.RightsStatement{Label: source.Rights}
	if rights.Label == "" && source.ImageReuse != nil && *source.ImageReuse {
		rights.Label = "Reusable/open access"
	}
	kind := artwork.ImageIIIF
	media := unique(append(append([]string{}, source.Materials...), source.Techniques...))
	workTypes := artwork.CanonicalWorkTypes(unique([]string{source.ObjectType}), media)
	if len(workTypes) == 0 {
		workTypes = unique([]string{source.ObjectType})
	}
	item := artwork.Artwork{Key: artwork.NewKey(a.ID(), id), Provider: a.ID(), ProviderID: id, Title: title, Artist: strings.TrimSpace(source.PrimaryMaker.Name), ArtistCountries: countries, ArtistRegions: a.taxonomy.RegionsForCountries(countries), DateDisplay: source.PrimaryDate, YearEarliest: earliest, YearLatest: latest, WorkTypes: workTypes, Media: media, Subjects: a.taxonomy.Canonicalize(tags), RawTags: rawTags(tags), Places: unique(append(source.Places, source.PrimaryPlace)), Styles: unique(source.Styles), PublicDomain: source.ImageReuse, Rights: rights, SourceURL: "https://collections.vam.ac.uk/item/" + url.PathEscape(id) + "/", Attribution: "Victoria and Albert Museum" + credit(source.CreditLine), Image: artwork.ImageDescriptor{Kind: kind, ProviderAssetID: id, Width: source.Images.Width, Height: source.Images.Height, AltText: title}}
	item.Image.SetUpstreamURL(image)
	return item, item.Validate() == nil
}
func mapVamType(workType string) string {
	switch strings.ToLower(strings.TrimSpace(workType)) {
	case "painting", "drawing", "print", "photograph", "sculpture", "textile":
		return strings.ToLower(strings.TrimSpace(workType))
	}
	return ""
}
func unique(values []string) []string {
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
func rawTags(values []string) []artwork.NamespacedTag {
	out := []artwork.NamespacedTag{}
	for _, v := range unique(values) {
		out = append(out, artwork.NamespacedTag{Namespace: "vam:subject", Value: v})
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
func countryFromPlace(value string) []string {
	return artwork.CountryCodes(value)
}
