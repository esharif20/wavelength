// Package geo says whether a string from a job's location field is a place.
// It reads a gazetteer built from GeoNames (build_gazetteer.py): cities over
// 15,000 people, regions and countries. A name that is not in it is not a
// place, so "Friendly" or "Office" can never become a city (ingest audit,
// 2026-12-04).
package geo

import (
	_ "embed"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

//go:embed places.tsv
var placesTSV string

//go:embed regions.tsv
var regionsTSV string

//go:embed countries.tsv
var countriesTSV string

//go:embed aliases.tsv
var aliasesTSV string

// City is one gazetteer entry.
type City struct {
	Name    string
	Country string // ISO 3166 alpha-2
	Admin1  string // US state code, GB nation code ...
	Pop     int
}

type db struct {
	cities    map[string][]City // folded name -> candidates, most likely first
	countries map[string]string // folded name or ISO code -> ISO2
	names     map[string]string // ISO2 -> name
	regions   map[string]string // folded region name -> ISO2 (first listed wins)
	usStates  map[string]bool   // lower-case US state codes
}

var (
	once sync.Once
	g    db
)

// Fold lower-cases and strips accents so "São Paulo" and "Sao Paulo" meet.
func Fold(s string) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	out, _, err := transform.String(t, s)
	if err != nil {
		out = s
	}
	return strings.Join(strings.Fields(strings.ToLower(out)), " ")
}

// extraCountries are the names ads use that GeoNames' official names do not
// carry. UK nations and "USA" are the common ones for a UK-based user.
var extraCountries = map[string]string{
	"uk": "GB", "england": "GB", "scotland": "GB", "wales": "GB", "northern ireland": "GB", "great britain": "GB", "britain": "GB",
	"usa": "US", "united states of america": "US", "america": "US", "us": "US",
	"czechia": "CZ", "south korea": "KR", "korea": "KR", "russia": "RU", "uae": "AE", "holland": "NL", "turkiye": "TR",
	"hong kong sar": "HK", "taiwan": "TW", "vietnam": "VN",
}

func load() {
	g = db{cities: map[string][]City{}, countries: map[string]string{}, names: map[string]string{}, regions: map[string]string{}, usStates: map[string]bool{}}
	for _, l := range strings.Split(countriesTSV, "\n") {
		f := strings.Split(l, "\t")
		if len(f) < 3 {
			continue
		}
		g.countries[Fold(f[1])] = f[0]
		g.countries[strings.TrimPrefix(Fold(f[1]), "the ")] = f[0] // "The Netherlands", "The Gambia"
		g.countries[strings.ToLower(f[0])] = f[0]
		g.countries[strings.ToLower(f[2])] = f[0]
		g.names[f[0]] = f[1]
	}
	for k, v := range extraCountries {
		g.countries[k] = v
	}
	for _, l := range strings.Split(regionsTSV, "\n") {
		f := strings.Split(l, "\t")
		if len(f) < 3 {
			continue
		}
		if f[0] == "US" && len(f[1]) == 2 {
			g.usStates[strings.ToLower(f[1])] = true
		}
		if f[0] == "US" || f[0] == "CA" || f[0] == "GB" || f[0] == "AU" || f[0] == "DE" || f[0] == "IN" || f[0] == "BR" || f[0] == "MX" || f[0] == "PL" || f[0] == "GR" || f[0] == "TW" || f[0] == "JP" {
			if _, ok := g.regions[Fold(f[2])]; !ok {
				g.regions[Fold(f[2])] = f[0]
			}
		}
	}
	add := func(name string, c City) { k := Fold(name); g.cities[k] = append(g.cities[k], c) }
	for _, l := range strings.Split(placesTSV, "\n") {
		f := strings.Split(l, "\t")
		if len(f) < 5 {
			continue
		}
		pop, _ := strconv.Atoi(f[2])
		c := City{Name: display(f[0]), Country: f[1], Admin1: f[3], Pop: pop}
		add(c.Name, c)
		if c.Name != f[0] {
			add(f[0], c)
		}
		for _, a := range strings.Split(f[4], "|") {
			if a != "" {
				add(a, c)
			}
		}
	}
	// A bare name is the biggest place of that name, UK-weighted: "Reading"
	// and "Cambridge" are the English ones for a UK user.
	weight := func(c City) int {
		if c.Country == "GB" {
			return c.Pop * 3
		}
		return c.Pop
	}
	for k := range g.cities {
		cs := g.cities[k]
		sort.SliceStable(cs, func(i, j int) bool { return weight(cs[i]) > weight(cs[j]) })
	}
	for _, l := range strings.Split(aliasesTSV, "\n") {
		f := strings.Split(l, "\t")
		if len(f) < 3 {
			continue
		}
		if cs := g.cities[Fold(f[1])]; len(cs) > 0 {
			for _, c := range cs {
				if c.Country == f[2] {
					g.cities[Fold(f[0])] = []City{c}
					break
				}
			}
		}
	}
}

// display is how a city is written in the pack: ads and the search box both say "New York".
func display(n string) string {
	if n == "New York City" {
		return "New York"
	}
	return n
}

func data() *db { once.Do(load); return &g }

// Cities returns the candidates for a folded name, most likely first.
func Cities(name string) []City { return data().cities[Fold(name)] }

// IsPlace reports whether name is a city, region or country in the gazetteer.
func IsPlace(name string) bool {
	d, n := data(), Fold(name)
	if _, ok := d.cities[n]; ok {
		return true
	}
	if _, ok := d.countries[n]; ok {
		return true
	}
	_, ok := d.regions[n]
	return ok
}

// Country maps a country name or ISO code to alpha-2, or "".
func Country(name string) string { return data().countries[Fold(name)] }

// CountryName is the English name for an ISO2 code, or "".
func CountryName(iso string) string { return data().names[strings.ToUpper(iso)] }

// Region maps a state, province or nation name to the country it is in, or "".
func Region(name string) string { return data().regions[Fold(name)] }

// USState reports whether code is a US state or DC code (any case).
func USState(code string) bool { return data().usStates[strings.ToLower(code)] }
