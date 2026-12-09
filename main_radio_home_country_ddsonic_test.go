package main

// ddsonic (Omakase V §17, #318): Home Country is a browsing preference.
// In the persistent directory's Countries, grouped by region, it opens
// with the home country's region first and the home country first in it;
// the other rows keep their ordinary A–Z under their headings. S's
// explicit orders take precedence and give the home country no place of
// its own. Every country stays listed. Driven through the library with
// the real radio provider and store; nothing leaves the process.

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"testing"

	"github.com/bjarneo/cliamp/external/radio"
	radiodir "github.com/bjarneo/cliamp/external/radio/directory"
	"github.com/bjarneo/cliamp/library"
)

// homeCountryExport is one station in each of Austria, Brazil, Germany,
// France, Japan, Norway and the United States: in code order, Europe's
// first, then the Americas', then Asia's.
func homeCountryExport(t *testing.T) *bytes.Reader {
	t.Helper()
	var rows []map[string]any
	for i, code := range []string{"AT", "BR", "DE", "FR", "JP", "NO", "US"} {
		rows = append(rows, map[string]any{
			"stationuuid": fmt.Sprintf("00000000-0000-4000-8000-%012x", i+1), "name": "Station " + code,
			"url_stream": fmt.Sprintf("https://%d.example/live", i+1), "url_homepage": "", "url_favicon": "",
			"tags": "", "iso_3166_1": code, "iso_3166_2": nil, "iso_639": nil, "geo_lat": nil, "geo_long": nil,
		})
	}
	raw, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	w.Write(raw)
	w.Close()
	return bytes.NewReader(b.Bytes())
}

// homeCountryBrowse is Radio → Browse Stations over an imported
// homeCountryExport, for rp.
func homeCountryBrowse(t *testing.T, rp *radio.Provider) library.Level {
	t.Helper()
	ctx := context.Background()
	store, err := radiodir.Open(ctx, filepath.Join(t.TempDir(), "radio-directory.db"), radiodir.Options{MinStations: 1})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	if _, err := store.Replace(ctx, homeCountryExport(t), radiodir.Source{}); err != nil {
		t.Fatal(err)
	}
	return openEntry(t, openEntry(t, library.Root(library.Sources{Radio: rp, RadioDirectory: radioDirectory{store}}), "Radio"), "Browse Stations")
}

// countriesAs is Countries opened from browse, in order s ("" for the
// order it opens in): each row as "heading / title", and the order's name.
func countriesAs(t *testing.T, browse library.Level, s *library.Sort) ([]string, string) {
	t.Helper()
	countries := openEntry(t, browse, "Countries")
	sl, ok := countries.(library.SortableLevel)
	if !ok {
		t.Fatalf("Countries is %T, not sortable", countries)
	}
	order := library.OpeningSort(sl)
	if s != nil {
		order = *s
	}
	_, rows := library.Arrange(sl, loadEntries(t, context.Background(), countries), order)
	var got []string
	for _, e := range rows {
		got = append(got, e.Section+" / "+e.Title)
	}
	return got, library.SortName(sl, order)
}

// ordinaryCountries is Countries A–Z under their headings, as without a
// home country.
var ordinaryCountries = []string{
	"Europe / Austria (1)", "Europe / France (1)", "Europe / Germany (1)", "Europe / Norway (1)",
	"Americas / Brazil (1)", "Americas / United States (1)",
	"Asia / Japan (1)",
}

func TestHomeCountryLeadsCountriesUntilSorted(t *testing.T) {
	net := refuseNetwork(t)
	t.Setenv("HOME", t.TempDir())

	// Unset: Countries opens A–Z under their headings, as it always has.
	unset := homeCountryBrowse(t, radio.New(radio.Options{}))
	if got, name := countriesAs(t, unset, nil); !slices.Equal(got, ordinaryCountries) || name != "A–Z" {
		t.Errorf("unset: %s %q, want A–Z %q", name, got, ordinaryCountries)
	}

	// The United States: the Americas first, the United States first in
	// them, though Z–A would not put it there; every other row as before.
	rp := radio.New(radio.Options{Country: "US"})
	browse := homeCountryBrowse(t, rp)
	want := []string{
		"Americas / United States (1)", "Americas / Brazil (1)",
		"Europe / Austria (1)", "Europe / France (1)", "Europe / Germany (1)", "Europe / Norway (1)",
		"Asia / Japan (1)",
	}
	got, name := countriesAs(t, browse, nil)
	if !slices.Equal(got, want) || name != "Home Country First" {
		t.Errorf("home US: %s %q, want Home Country First %q", name, got, want)
	}

	// S's orders take precedence: A–Z is the ordinary A–Z, the home
	// country with no place of its own, and the ranked orders list every
	// country too.
	az := library.SortAZ
	if got, _ := countriesAs(t, browse, &az); !slices.Equal(got, ordinaryCountries) {
		t.Errorf("home US, A–Z: %q, want %q", got, ordinaryCountries)
	}
	for _, s := range []library.Sort{library.SortZA, library.SortMost, library.SortLeast} {
		if got, name := countriesAs(t, browse, &s); len(got) != len(ordinaryCountries) {
			t.Errorf("home US, %s lists %d countries, want %d", name, len(got), len(ordinaryCountries))
		}
	}

	// Changed in Settings, the next open leads with the new home; cleared,
	// Countries is ordinary again. Neither change asks the network.
	rp.SetHomeCountry("JP")
	want = []string{
		"Asia / Japan (1)",
		"Europe / Austria (1)", "Europe / France (1)", "Europe / Germany (1)", "Europe / Norway (1)",
		"Americas / Brazil (1)", "Americas / United States (1)",
	}
	if got, _ := countriesAs(t, browse, nil); !slices.Equal(got, want) {
		t.Errorf("home JP: %q, want %q", got, want)
	}
	rp.SetHomeCountry("")
	if got, name := countriesAs(t, browse, nil); !slices.Equal(got, ordinaryCountries) || name != "A–Z" {
		t.Errorf("cleared: %s %q, want A–Z %q", name, got, ordinaryCountries)
	}
	if n := net.count(); n != 0 {
		t.Errorf("%d requests", n)
	}
}
