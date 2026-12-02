package met

import (
	"context"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"

	"github.com/boden/grafana-artwork-panel/pkg/artwork"
	"github.com/boden/grafana-artwork-panel/pkg/providers"
)

const apiBase = "https://collectionapi.metmuseum.org"

type Adapter struct {
	client   providers.JSONClient
	taxonomy *artwork.Taxonomy
}

func New() (*Adapter, error) {
	client, err := providers.NewAPIClient("met", apiBase, "collectionapi.metmuseum.org")
	if err != nil {
		return nil, err
	}
	return NewWithClient(client), nil
}
func NewWithClient(client providers.JSONClient) *Adapter {
	return &Adapter{client: client, taxonomy: artwork.DefaultTaxonomy()}
}
func (a *Adapter) ID() string          { return "met" }
func (a *Adapter) DisplayName() string { return "The Metropolitan Museum of Art" }
func (a *Adapter) Capabilities() providers.Capabilities {
	return providers.Capabilities{ServerFilters: []string{"publicDomainOnly", "yearMin", "yearMax", "includeTags", "subjects"}, ReliableFields: []string{"date", "workType", "rights", "image"}, Limitations: []string{"search returns IDs, so detailed records are hydrated in small batches", "image dimensions are usually unavailable"}}
}

type searchResponse struct {
	Total     int   `json:"total"`
	ObjectIDs []int `json:"objectIDs"`
}
type record struct {
	ObjectID          int    `json:"objectID"`
	PublicDomain      *bool  `json:"isPublicDomain"`
	PrimaryImage      string `json:"primaryImage"`
	PrimaryImageSmall string `json:"primaryImageSmall"`
	Title             string `json:"title"`
	ObjectName        string `json:"objectName"`
	ObjectDate        string `json:"objectDate"`
	ObjectBeginDate   int    `json:"objectBeginDate"`
	ObjectEndDate     int    `json:"objectEndDate"`
	Medium            string `json:"medium"`
	ArtistDisplayName string `json:"artistDisplayName"`
	ArtistNationality string `json:"artistNationality"`
	Culture           string `json:"culture"`
	Period            string `json:"period"`
	Classification    string `json:"classification"`
	Department        string `json:"department"`
	CreditLine        string `json:"creditLine"`
	Rights            string `json:"rightsAndReproduction"`
	ObjectURL         string `json:"objectURL"`
	Country           string `json:"country"`
	Region            string `json:"region"`
	City              string `json:"city"`
	Tags              []struct {
		Term string `json:"term"`
	} `json:"tags"`
}

func (a *Adapter) Search(ctx context.Context, filter artwork.Filter, cursor providers.Cursor) (providers.Page, error) {
	offset := providers.OffsetCursor(cursor)
	batchSize := providers.PageSize(filter.CatalogLimit)
	if batchSize > 12 {
		batchSize = 12
	}
	query := url.Values{
		"hasImages": {"true"},
		"offset":    {strconv.Itoa(offset)},
		"limit":     {strconv.Itoa(batchSize)},
	}
	if filter.PublicDomainOnly {
		query.Set("isPublicDomain", "true")
	}
	if filter.YearMin != nil || filter.YearMax != nil {
		dateBegin := -3000
		if filter.YearMin != nil {
			dateBegin = *filter.YearMin
		}
		dateEnd := 2100
		if filter.YearMax != nil {
			dateEnd = *filter.YearMax
		}
		query.Set("dateBegin", strconv.Itoa(dateBegin))
		query.Set("dateEnd", strconv.Itoa(dateEnd))
	}
	if medium := mapMetMedia(filter.WorkTypes); medium != "" {
		query.Set("medium", medium)
	}
	terms := append(a.taxonomy.SearchQueries(a.ID(), filter.Subjects), filter.IncludeTags...)
	if len(terms) == 0 {
		query.Set("q", "painting")
	} else {
		query.Set("q", providers.SplitTerms(terms))
	}
	var search searchResponse
	if err := a.client.GetJSON(ctx, "/public/collection/v1.1/search", query, &search); err != nil {
		return providers.Page{}, err
	}
	slice := search.ObjectIDs
	if len(slice) > batchSize {
		// Handle fixtures/mocks that return the full unpaginated ID list.
		if offset >= len(slice) {
			slice = nil
		} else {
			end := offset + batchSize
			if end > len(slice) {
				end = len(slice)
			}
			slice = slice[offset:end]
		}
	}
	fetched := make([]artwork.Artwork, len(slice))
	valid := make([]bool, len(slice))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for i, id := range slice {
		wg.Add(1)
		go func(idx, objID int) {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}
			var source record
			if err := a.client.GetJSON(ctx, "/public/collection/v1/objects/"+strconv.Itoa(objID), nil, &source); err != nil {
				return
			}
			if item, ok := a.mapRecord(source); ok && filter.MatchesProviderResult(item) {
				fetched[idx] = item
				valid[idx] = true
			}
		}(i, id)
	}
	wg.Wait()
	items := make([]artwork.Artwork, 0, len(slice))
	for i := range slice {
		if valid[i] {
			items = append(items, fetched[i])
		}
	}
	var next *providers.Cursor
	nextOffset := offset + len(slice)
	if len(slice) > 0 && nextOffset < search.Total {
		next = &providers.Cursor{Offset: nextOffset}
	}
	return providers.Page{Artworks: items, Next: next, EstimatedTotal: search.Total}, nil
}
func (a *Adapter) Get(ctx context.Context, id string) (artwork.Artwork, error) {
	numeric, err := strconv.Atoi(id)
	if err != nil || numeric < 1 {
		return artwork.Artwork{}, fmt.Errorf("invalid Met artwork ID")
	}
	var source record
	if err := a.client.GetJSON(ctx, "/public/collection/v1/objects/"+strconv.Itoa(numeric), nil, &source); err != nil {
		return artwork.Artwork{}, err
	}
	item, ok := a.mapRecord(source)
	if !ok {
		return artwork.Artwork{}, fmt.Errorf("Met artwork has no usable image")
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
		return providers.ImageRequest{}, fmt.Errorf("invalid Met image reference")
	}
	return providers.ImageRequest{URL: parsed, AllowedHosts: []string{"images.metmuseum.org"}}, nil
}
func (a *Adapter) mapRecord(source record) (artwork.Artwork, bool) {
	image := source.PrimaryImage
	if image == "" {
		image = source.PrimaryImageSmall
	}
	if source.ObjectID < 1 || image == "" {
		return artwork.Artwork{}, false
	}
	id := strconv.Itoa(source.ObjectID)
	title := strings.TrimSpace(source.Title)
	if title == "" {
		title = "Untitled"
	}
	earliest, latest := yearRange(source)
	countries := artwork.CountryCodes(source.ArtistNationality, source.Culture, source.Country)
	terms := make([]string, 0, len(source.Tags))
	for _, tag := range source.Tags {
		terms = append(terms, tag.Term)
	}
	public := source.PublicDomain
	rights := &artwork.RightsStatement{Label: source.Rights}
	if rights.Label == "" && public != nil && *public {
		rights.Label = "Public domain"
	}
	sourceURL := "https://www.metmuseum.org/art/collection/search/" + id
	if strings.HasPrefix(source.ObjectURL, "https://www.metmuseum.org/") {
		sourceURL = source.ObjectURL
	}
	places := unique([]string{source.Country, source.Region, source.City})
	workTypes := artwork.CanonicalWorkTypes(unique([]string{source.ObjectName, source.Classification}), unique([]string{source.Medium}))
	if len(workTypes) == 0 {
		workTypes = unique([]string{source.ObjectName, source.Classification})
	}
	item := artwork.Artwork{Key: artwork.NewKey(a.ID(), id), Provider: a.ID(), ProviderID: id, Title: title, Artist: strings.TrimSpace(source.ArtistDisplayName), ArtistCountries: countries, ArtistRegions: a.taxonomy.RegionsForCountries(countries), DateDisplay: source.ObjectDate, YearEarliest: earliest, YearLatest: latest, WorkTypes: workTypes, Media: unique([]string{source.Medium}), Subjects: a.taxonomy.Canonicalize(terms), RawTags: rawTags(terms), Places: places, Styles: unique([]string{source.Period, source.Culture}), PublicDomain: public, Rights: rights, SourceURL: sourceURL, Attribution: "The Metropolitan Museum of Art" + credit(source.CreditLine), Image: artwork.ImageDescriptor{Kind: artwork.ImageDirect, ProviderAssetID: id, AltText: title}}
	item.Image.SetUpstreamURL(image)
	return item, item.Validate() == nil
}
func mapMetMedia(workTypes []string) string {
	seen := map[string]bool{}
	out := []string{}
	for _, wt := range workTypes {
		var mapped string
		switch strings.ToLower(strings.TrimSpace(wt)) {
		case "painting":
			mapped = "Paintings"
		case "drawing":
			mapped = "Drawings"
		case "print":
			mapped = "Prints"
		case "photograph":
			mapped = "Photographs"
		case "sculpture":
			mapped = "Sculpture"
		case "textile":
			mapped = "Textiles"
		}
		if mapped != "" && !seen[mapped] {
			seen[mapped] = true
			out = append(out, mapped)
		}
	}
	return strings.Join(out, "|")
}
func yearRange(source record) (*int, *int) {
	if source.ObjectBeginDate != 0 || source.ObjectEndDate != 0 {
		start, end := source.ObjectBeginDate, source.ObjectEndDate
		if end == 0 {
			end = start
		}
		if start == 0 {
			start = end
		}
		if start > end {
			start, end = end, start
		}
		return artwork.Year(start), artwork.Year(end)
	}
	return artwork.ParseDate(source.ObjectDate)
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
		out = append(out, artwork.NamespacedTag{Namespace: "met:tag", Value: v})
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
	return artwork.CountryCode(value)
}
