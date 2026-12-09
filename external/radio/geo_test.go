package radio

import (
	"slices"
	"testing"
)

func TestNormalizeCountryCode(t *testing.T) {
	for _, tc := range []struct {
		in, want string
	}{
		{"NO", "NO"},
		{"no", "NO"},
		{" de ", "DE"},
		{"XX", ""}, // the directory's placeholder for "unknown"
		{"", ""},
		{"NOR", ""},
		{"N", ""},
		{"N1", ""},
	} {
		if got := normalizeCountryCode(tc.in); got != tc.want {
			t.Errorf("normalizeCountryCode(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestRegion(t *testing.T) {
	for _, tc := range []struct {
		code, want string
	}{
		{"NO", "Europe"},
		{"no", "Europe"}, // lowercase duplicates exist in the directory
		{"US", "Americas"},
		{"BR", "Americas"},
		{"JP", "Asia"},
		{"KE", "Africa"},
		{"NZ", "Oceania"},
		{"XK", "Europe"},  // Kosovo has no zone.tab row of its own
		{"IS", "Europe"},  // Atlantic/Reykjavik
		{"MU", "Africa"},  // Indian/Mauritius
		{"MV", "Asia"},    // Indian/Maldives
		{"RU", "Europe"},  // transcontinental, most population in Europe
		{"AU", "Oceania"}, // Australia/* plus an Antarctica/* row
		{"ZZ", ""},        // not a country
		{"", ""},
	} {
		if got := Region(tc.code); got != tc.want {
			t.Errorf("Region(%q) = %q, want %q", tc.code, got, tc.want)
		}
	}
}

// Every country Settings offers as Home Country is named, and listed
// under a region as Countries groups it, except the two uninhabited
// territories tzdata gives no timezone, which Settings lists under Other.
// ddsonic (Omakase V §17).
func TestEveryCountryHasANameAndARegion(t *testing.T) {
	var none []string
	for _, c := range Countries() {
		if c.Name == "" || c.Name == c.Code {
			t.Errorf("%s has no name", c.Code)
		}
		if Region(c.Code) == "" {
			none = append(none, c.Code)
		}
	}
	if want := []string{"BV", "HM"}; !slices.Equal(none, want) {
		t.Errorf("countries without a region %q, want %q", none, want)
	}
}

func TestCountryName(t *testing.T) {
	for _, tc := range []struct {
		code, want string
	}{
		{"NO", "Norway"},
		{"no", "Norway"},
		{"US", "United States"},
		{"JP", "Japan"},
		{"XX", ""},
		{"", ""},
		{"ZZ", ""},
	} {
		if got := CountryName(tc.code); got != tc.want {
			t.Errorf("CountryName(%q) = %q, want %q", tc.code, got, tc.want)
		}
	}
}

// Every country the region table knows must also have a name, or the pane can
// print a bare code where a country belongs.
func TestEveryRegionCountryHasAName(t *testing.T) {
	for code := range regionIndex() {
		if CountryName(code) == "" {
			t.Errorf("country %s has a region but no name", code)
		}
	}
}

func TestDisplayStateName(t *testing.T) {
	for _, tc := range []struct {
		in, want string
	}{
		{"oslo", "Oslo"},
		{"Oslo", "Oslo"},
		{"  rogaland  ", "Rogaland"},
		{"Møre og Romsdal", "Møre og Romsdal"}, // already capitalized: left alone
		{"østfold", "Østfold"},                 // the leading rune is not ASCII
		{"", ""},
	} {
		if got := displayStateName(tc.in); got != tc.want {
			t.Errorf("displayStateName(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestDisplayCountryName(t *testing.T) {
	for _, tc := range []struct {
		in, want string
	}{
		{"The United States Of America", "United States Of America"},
		{"Norway", "Norway"},
		{"  Japan  ", "Japan"},
		{"Theodora Islands", "Theodora Islands"}, // only the standalone article is trimmed
		{"", ""},
	} {
		if got := displayCountryName(tc.in); got != tc.want {
			t.Errorf("displayCountryName(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
