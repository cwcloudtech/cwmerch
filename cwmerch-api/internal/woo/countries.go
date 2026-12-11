package woo

import (
	"sort"
	"strings"

	"golang.org/x/text/language"
	"golang.org/x/text/language/display"
)

// isoCountries is every ISO 3166-1 alpha-2 code WooCommerce sells to, grouped
// by WooCommerce's continent codes (used by shipping zones).
var continentCountries = map[string]string{
	"AF": "AO BF BI BJ BW CD CF CG CI CM CV DJ DZ EG EH ER ET GA GH GM GN GQ GW KE KM LR LS LY MA MG ML MR MU MW MZ NA NE NG RE RW SC SD SH SL SN SO SS ST SZ TD TG TN TZ UG YT ZA ZM ZW",
	"AN": "AQ BV GS HM TF",
	"AS": "AE AF AM AZ BD BH BN BT CC CN CX CY GE HK ID IL IN IO IQ IR JO JP KG KH KP KR KW KZ LA LB LK MM MN MO MV MY NP OM PH PK PS QA SA SG SY TH TJ TL TM TR TW UZ VN YE",
	"EU": "AD AL AT AX BA BE BG BY CH CZ DE DK EE ES FI FO FR GB GG GI GR HR HU IE IM IS IT JE LI LT LU LV MC MD ME MK MT NL NO PL PT RO RS RU SE SI SJ SK SM UA VA XK",
	"NA": "AG AI AW BB BL BM BQ BS BZ CA CR CU CW DM DO GD GL GP GT HN HT JM KN KY LC MF MQ MS MX NI PA PM PR SV SX TC TT US VC VG VI",
	"OC": "AS AU CK FJ FM GU KI MH MP NC NF NR NU NZ PF PG PN PW SB TK TO TV UM VU WF WS",
	"SA": "AR BO BR CL CO EC FK GF GY PE PY SR UY VE",
}

var continentNames = map[string]string{"AF": "Africa", "AN": "Antarctica", "AS": "Asia", "EU": "Europe",
	"NA": "North America", "OC": "Oceania", "SA": "South America"}

// State is a state/province/department of a country (table cwmerch_states).
type State struct {
	Code string `json:"code"`
	Name string `json:"name"`
	// Region groups states ("Île-de-France" for Paris; "" = none).
	Region string `json:"region,omitempty"`
	// Postcodes are the postcode prefixes deducing the state ("75").
	Postcodes []string `json:"postcodes,omitempty"`
}

// Country is a country with its states (WooCommerce lists states for a few).
type Country struct {
	Code      string  `json:"code"`
	Name      string  `json:"name"`
	Continent string  `json:"continent"`
	States    []State `json:"states"`
	// HideState: WooCommerce has no state field for this country.
	HideState bool `json:"hideState,omitempty"`
}

var countryIndex map[string]Country

func countryName(code, lang string) string {
	region, err := language.ParseRegion(code)
	if err != nil {
		return code
	}
	tag := language.English
	if t, err := language.Parse(lang); err == nil && lang != "" {
		tag = t
	}
	if name := display.Regions(tag).Name(region); name != "" {
		return name
	}
	return display.English.Regions().Name(region)
}

func init() {
	countryIndex = map[string]Country{}
	for continent, list := range continentCountries {
		for _, code := range strings.Fields(list) {
			countryIndex[code] = Country{Code: code, Name: countryName(code, "en"), Continent: continent, States: []State{}}
		}
	}
}

// AllCountries is every country, sorted by name (names in lang when known),
// with its states (as last loaded by Store.EnsureStates).
func AllCountries(lang string) []Country {
	out := make([]Country, 0, len(countryIndex))
	for _, c := range countryIndex {
		c = withStates(c)
		if lang != "" && lang != "en" {
			c.Name = countryName(c.Code, lang)
		}
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// CountryByCode answers one country.
func CountryByCode(code string) (Country, bool) {
	c, ok := countryIndex[strings.ToUpper(code)]
	return withStates(c), ok
}

// ContinentOf is WooCommerce's continent code of a country.
func ContinentOf(code string) string { return countryIndex[strings.ToUpper(code)].Continent }

// Continents lists WooCommerce's continents.
func Continents() []State {
	out := []State{}
	for _, k := range []string{"AF", "AN", "AS", "EU", "NA", "OC", "SA"} {
		out = append(out, State{Code: k, Name: continentNames[k]})
	}
	return out
}

// CountryStateName is a state's display name (code when unknown).
func CountryStateName(country, state string) string {
	for _, st := range statesOf(country) {
		if st.Code == state {
			return st.Name
		}
	}
	return state
}
