package radio

//go:generate go run geodata_gen.go

import (
	"maps"
	"slices"
	"strings"
	"sync"
	"unicode"
)

// Region returns the broad region a country code belongs to ("Europe",
// "Americas", …), or "" when the code is unknown. Codes are matched
// case-insensitively: the Radio Browser directory holds a handful of
// lowercase duplicates such as "de" next to "DE".
func Region(code string) string {
	return regionIndex()[normalizeCountryCode(code)]
}

var regionIndex = sync.OnceValue(func() map[string]string {
	index := make(map[string]string, 256)
	for region, codes := range regionCodes {
		for code := range strings.FieldsSeq(codes) {
			index[code] = region
		}
	}
	return index
})

// normalizeCountryCode upper-cases a country code and rejects anything that is
// not two ASCII letters. "XX" is the directory's placeholder for "unknown" and
// is treated as absent.
func normalizeCountryCode(code string) string {
	code = strings.ToUpper(strings.TrimSpace(code))
	if len(code) != 2 || code == "XX" {
		return ""
	}
	for i := range 2 {
		if code[i] < 'A' || code[i] > 'Z' {
			return ""
		}
	}
	return code
}

// CountryName returns a readable name for a country code without a network
// call, or "" when the code is unknown. The directory's own country index has
// better names for a few entries, so it wins where it is loaded; this is what
// the pane shows before then.
func CountryName(code string) string {
	return countryNames[normalizeCountryCode(code)]
}

// displayStateName capitalizes an all-lowercase region name ("oslo" becomes
// "Oslo"). Names that already carry capitals are left alone, so local spellings
// such as "Møre og Romsdal" survive intact.
func displayStateName(name string) string {
	name = strings.TrimSpace(name)
	if name == "" || strings.ToLower(name) != name {
		return name
	}
	r := []rune(name)
	return string(unicode.ToUpper(r[0])) + string(r[1:])
}

// displayCountryName trims the directory's officious country names down to
// what a list can show: "The United States Of America" becomes "United States
// Of America", which the width budget can then truncate sensibly.
func displayCountryName(name string) string {
	name = strings.TrimSpace(name)
	if rest, ok := strings.CutPrefix(name, "The "); ok {
		return rest
	}
	return name
}

// Countries is every country the built-in table names, by code, each
// named as CountryName names it: what Settings offers as Home Country,
// without the network. ddsonic (Omakase V §17).
func Countries() []Place {
	codes := slices.Sorted(maps.Keys(countryNames))
	out := make([]Place, 0, len(codes))
	for _, code := range codes {
		if code = normalizeCountryCode(code); code != "" {
			out = append(out, namedPlace(code))
		}
	}
	return out
}
