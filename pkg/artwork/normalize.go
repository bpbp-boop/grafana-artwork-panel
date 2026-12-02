package artwork

import "strings"

// CanonicalWorkTypes maps provider-specific and multilingual object types and
// media descriptions into the plugin's canonical work-type vocabulary while
// retaining clean normalized values.
func CanonicalWorkTypes(rawTypes, media []string) []string {
	seen := map[string]struct{}{}
	add := func(kind string) {
		if kind != "" {
			seen[kind] = struct{}{}
		}
	}
	classify := func(value string) bool {
		v := normalize(value)
		if v == "" {
			return false
		}
		matched := false
		if hasAnySubstr(v,
			"painting", "paintings", "watercolour", "watercolor", "gouache",
			"tempera", "oil on ", "oil panel", "acrylic", "fresco", "mural",
			"pastel", "maleri", "akvarel", "peinture", "gemälde", "schilderij",
		) {
			add("painting")
			matched = true
		}
		if hasAnySubstr(v,
			"drawing", "drawings", "sketch", "charcoal", "graphite", "pencil",
			"chalk", "pen and ink", "ink on ", "wash on ", "crayon", "tegning",
			"dessin", "zeichnung", "tekening", "miniature",
		) {
			add("drawing")
			matched = true
		}
		if hasAnySubstr(v,
			"print", "prints", "etching", "engraving", "lithograph", "woodcut",
			"woodblock", "mezzotint", "aquatint", "drypoint", "linocut",
			"screenprint", "monotype", "chromolithograph", "poster", "grafik",
			"tryk", "estampe", "druck", "map",
		) {
			add("print")
			matched = true
		}
		if hasAnySubstr(v,
			"photograph", "photographs", "photo", "daguerreotype", "albumen",
			"gelatin silver", "ambrotype", "tintype", "cyanotype", "stereograph",
			"lantern slide", "glass negative", "fotografi", "carte-de-visite",
		) {
			add("photograph")
			matched = true
		}
		if hasAnySubstr(v,
			"sculpture", "statue", "bust", "relief", "figurine", "bronze",
			"terracotta", "carving", "skulptur",
		) {
			add("sculpture")
			matched = true
		}
		if hasAnySubstr(v,
			"textile", "tapestry", "embroidery", "lace", "carpet", "rug",
			"costume", "dress", "woven", "silk", "needlework", "sampler",
		) {
			add("textile")
			matched = true
		}
		if v == "other" {
			add("other")
			matched = true
		}
		return matched
	}

	matchedAny := false
	for _, raw := range rawTypes {
		if classify(raw) {
			matchedAny = true
		}
	}
	// Fall back to media only if primary work types didn't identify a canonical kind
	// (e.g. a museum put "Artwork" in ObjectType and "Oil on canvas" in Medium).
	if !matchedAny {
		for _, raw := range media {
			if classify(raw) {
				matchedAny = true
			}
		}
	}
	if !matchedAny && len(rawTypes) > 0 {
		add("other")
	}
	if len(seen) == 0 {
		return []string{}
	}
	out := make([]string, 0, len(seen))
	for kind := range seen {
		out = append(out, kind)
	}
	return normalizedSet(out)
}

func hasAnySubstr(value string, needles ...string) bool {
	for _, needle := range needles {
		if strings.Contains(value, needle) {
			return true
		}
	}
	return false
}

// CountryCode maps nationality adjectives, country names, and common historical
// place labels into ISO 3166-1 alpha-2 codes.
func CountryCode(value string) string {
	v := normalize(value)
	if v == "" {
		return ""
	}
	if len(v) == 2 {
		upper := strings.ToUpper(v)
		if _, ok := isoCountryLookup[upper]; ok {
			return upper
		}
	}
	for _, entry := range nationalityTable {
		if strings.Contains(v, entry.term) {
			return entry.code
		}
	}
	return ""
}

// CountryCodes extracts deduplicated ISO alpha-2 codes from any number of
// ISO codes, nationality adjectives, or place-of-origin strings.
func CountryCodes(values ...string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, value := range values {
		v := normalize(value)
		if v == "" {
			continue
		}
		if len(v) == 2 {
			upper := strings.ToUpper(v)
			if _, ok := isoCountryLookup[upper]; ok && !seen[upper] {
				seen[upper] = true
				out = append(out, upper)
				continue
			}
		}
		for _, entry := range nationalityTable {
			if strings.Contains(v, entry.term) && !seen[entry.code] {
				seen[entry.code] = true
				out = append(out, entry.code)
			}
		}
	}
	return normalizedUpperSet(out)
}

type countryTerm struct {
	term string
	code string
}

// Ordered from most specific to shortest to avoid false substring matches
// (e.g. "new zealand" before "zealand", "south africa" before "africa").
var nationalityTable = []countryTerm{
	{"united kingdom", "GB"},
	{"great britain", "GB"},
	{"united states", "US"},
	{"new south wales", "AU"},
	{"south australia", "AU"},
	{"western australia", "AU"},
	{"new zealand", "NZ"},
	{"south africa", "ZA"},
	{"czech republic", "CZ"},
	{"netherlands", "NL"},
	{"australian", "AU"},
	{"australia", "AU"},
	{"tasmania", "AU"},
	{"victoria, australia", "AU"},
	{"queensland", "AU"},
	{"melbourne", "AU"},
	{"sydney", "AU"},
	{"adelaide", "AU"},
	{"hobart", "AU"},
	{"brisbane", "AU"},
	{"perth", "AU"},
	{"american", "US"},
	{"america", "US"},
	{"british", "GB"},
	{"english", "GB"},
	{"england", "GB"},
	{"scottish", "GB"},
	{"scotland", "GB"},
	{"welsh", "GB"},
	{"wales", "GB"},
	{"london", "GB"},
	{"britisk", "GB"},
	{"engelsk", "GB"},
	{"irish", "IE"},
	{"ireland", "IE"},
	{"canadian", "CA"},
	{"canada", "CA"},
	{"french", "FR"},
	{"france", "FR"},
	{"fransk", "FR"},
	{"paris", "FR"},
	{"dutch", "NL"},
	{"holland", "NL"},
	{"hollandsk", "NL"},
	{"nederland", "NL"},
	{"amsterdam", "NL"},
	{"flemish", "BE"},
	{"flanders", "BE"},
	{"belgian", "BE"},
	{"belgium", "BE"},
	{"antwerp", "BE"},
	{"german", "DE"},
	{"germany", "DE"},
	{"tysk", "DE"},
	{"italian", "IT"},
	{"italy", "IT"},
	{"italiensk", "IT"},
	{"venetian", "IT"},
	{"venice", "IT"},
	{"florentine", "IT"},
	{"roman", "IT"},
	{"spanish", "ES"},
	{"spain", "ES"},
	{"spansk", "ES"},
	{"danish", "DK"},
	{"denmark", "DK"},
	{"dansk", "DK"},
	{"copenhagen", "DK"},
	{"swedish", "SE"},
	{"sweden", "SE"},
	{"svensk", "SE"},
	{"norwegian", "NO"},
	{"norway", "NO"},
	{"norsk", "NO"},
	{"finnish", "FI"},
	{"finland", "FI"},
	{"austrian", "AT"},
	{"austria", "AT"},
	{"vienna", "AT"},
	{"swiss", "CH"},
	{"switzerland", "CH"},
	{"russian", "RU"},
	{"russia", "RU"},
	{"polish", "PL"},
	{"poland", "PL"},
	{"bohemian", "CZ"},
	{"czech", "CZ"},
	{"portuguese", "PT"},
	{"portugal", "PT"},
	{"greek", "GR"},
	{"greece", "GR"},
	{"hungarian", "HU"},
	{"hungary", "HU"},
	{"japanese", "JP"},
	{"japan", "JP"},
	{"chinese", "CN"},
	{"china", "CN"},
	{"korean", "KR"},
	{"korea", "KR"},
	{"indian", "IN"},
	{"mexican", "MX"},
	{"mexico", "MX"},
	{"brazilian", "BR"},
	{"brazil", "BR"},
}

var isoCountryLookup = func() map[string]struct{} {
	set := map[string]struct{}{}
	for _, entry := range nationalityTable {
		set[entry.code] = struct{}{}
	}
	return set
}()

// LooksLikePortrait identifies portrait works from canonical tags, raw tags,
// or common museum title patterns (used only when the user opts to exclude
// portraits).
func LooksLikePortrait(a Artwork) bool {
	for _, s := range a.Subjects {
		ns := normalize(s)
		if ns == "portrait" || ns == "portraits" || ns == "self-portrait" || ns == "self portrait" {
			return true
		}
	}
	for _, raw := range a.RawTags {
		rv := normalize(raw.Value)
		if rv == "portrait" || rv == "portraits" || rv == "self-portrait" || rv == "self portrait" || rv == "portraiture" || rv == "bust portrait" || rv == "portrait miniature" {
			return true
		}
	}
	title := normalizedSearchText(a.Title)
	if title == "" {
		return false
	}
	for _, phrase := range []string{
		"portrait of ",
		"self portrait",
		"double portrait",
		"group portrait",
		"equestrian portrait",
		"portrait study",
		"portrait of a ",
		"head of a ",
		"head of ",
		"bust of ",
		"study of a head",
		"study of a man",
		"study of a woman",
		"study of a girl",
		"study of a boy",
		"miniature portrait",
	} {
		if strings.Contains(title, phrase) {
			return true
		}
	}
	if strings.HasPrefix(title, "portrait,") || title == "portrait" || strings.HasPrefix(title, "mr. ") || strings.HasPrefix(title, "mrs. ") || strings.HasPrefix(title, "miss ") || strings.HasPrefix(title, "madame ") || strings.HasPrefix(title, "monsieur ") || strings.HasPrefix(title, "lady ") || strings.HasPrefix(title, "lord ") || strings.HasPrefix(title, "sir ") {
		return true
	}
	return false
}
