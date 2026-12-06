package model

// ddsonic: Station Details and contextual Surprise Me in the radio station
// lists (#297), driven through the library's own keys.

import (
	"slices"
	"testing"

	"github.com/bjarneo/cliamp/external/radio"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/playlist"
)

// stationsRadio is a radio directory whose Trending Stations are stations.
type stationsRadio struct {
	orderRadio
	stations []playlist.Track
}

func (r *stationsRadio) TrendingStations() ([]playlist.Track, error) {
	return slices.Clone(r.stations), nil
}
func (r *stationsRadio) SurpriseStation() ([]playlist.Track, error) { return nil, nil }

// detailedStation is a directory station as the radio provider lists it,
// with every field the directory gave.
func detailedStation() playlist.Track {
	url := "https://uno.example/live"
	return playlist.Track{Path: url, Title: "Radio Uno", Genre: "jazz,swing", Stream: true, Realtime: true,
		ProviderMeta: map[string]string{
			"radio.name": "Radio Uno", "radio.url": url, "radio.country": "France",
			"radio.state": "Île-de-France", "radio.codec": "MP3", "radio.bitrate": "128",
			"radio.homepage": "https://uno.example",
		}}
}

// openTrending opens Radio → Discover → Trending Stations on stations.
func openTrending(t *testing.T, stations ...playlist.Track) Model {
	t.Helper()
	t.Setenv("CLIAMP_CONFIG_DIR", t.TempDir())
	m := Model{player: &playbackFakeEngine{}, playlist: playlist.New(), plVisible: 10}
	m.SetRadioFavorites(radio.LoadFavorites())
	m.SetLibrary(library.Root(library.Sources{Radio: &stationsRadio{stations: stations}}))
	m = resized(t, m, 120, 40)
	for _, title := range []string{"Radio", "Discover", "Trending Stations"} {
		m = libEnter(t, m, title)
	}
	return m
}

// keyHint is the key bar's hint for key, or "" when the bar has none.
func keyHint(m Model, key string) string {
	v := m.libraryKeyView()
	for _, r := range slices.Concat(v.own, v.pass) {
		if slices.Contains(r.keys, key) {
			return r.label
		}
	}
	return ""
}

// i on a station row shows its details, as the directory gave them, and
// plays nothing. Esc goes back to the list where it was. The queue's i is
// still Track Info.
func TestStationDetails(t *testing.T) {
	m := openTrending(t, discoverStation("bare"), detailedStation())
	libSelect(t, &m, "Radio Uno")
	if got := keyHint(m, "i"); got != "Details" {
		t.Errorf("i on a station = %q, want Details", got)
	}
	m = libPress(t, m, "i")
	if m.activeScreen() != screenInfo {
		t.Fatalf("i opened screen %v, want the details", m.activeScreen())
	}
	wantInView(t, viewText(m), []string{
		"Station Details", "Title: Radio Uno", "Tags: jazz,swing", "Country: France",
		"Region: Île-de-France", "Codec: MP3", "Bitrate: 128 kbps",
		"Homepage: https://uno.example", "Type: Live radio",
	}, []string{"Track Info"})
	if m.playlist.Len() != 0 {
		t.Fatalf("details queued %d tracks", m.playlist.Len())
	}
	m = libPress(t, m, "esc")
	if f := m.libTop(); m.activeScreen() != screenLibrary || f.entries[f.cursor].Title != "Radio Uno" {
		t.Fatalf("back on screen %v row %d, want the list on Radio Uno", m.activeScreen(), f.cursor)
	}

	// A station the directory told little about shows what there is.
	libSelect(t, &m, "bare")
	m = libPress(t, m, "i")
	wantInView(t, viewText(m), []string{"Station Details", "Title: bare", "Type: Live radio"},
		[]string{"Country:", "Region:", "Codec:", "Bitrate:", "Homepage:", "Tags:"})
	m = libPress(t, m, "i") // i closes, as in Track Info

	// The queue's i still shows the queued track's Track Info.
	m = libPress(t, m, "enter")
	m = libPress(t, m, "tab")
	m = libPress(t, m, "i")
	wantInView(t, viewText(m), []string{"Track Info", "Title: bare"}, []string{"Station Details"})
}

// Rows that are not stations have no details.
func TestStationDetailsOnlyOnStations(t *testing.T) {
	m := openTrending(t, detailedStation())
	m = libPress(t, m, "esc") // Discover's menu
	if got := keyHint(m, "i"); got != "" {
		t.Errorf("i on a menu row = %q, want none", got)
	}
	m = libPress(t, m, "i")
	if m.activeScreen() != screenLibrary {
		t.Errorf("i on a menu row opened screen %v", m.activeScreen())
	}
}

// z in a station list picks one of its stations at random and selects it,
// always another than the one selected, and plays nothing.
func TestContextualSurpriseMe(t *testing.T) {
	m := openTrending(t, discoverStation("alpha"), discoverStation("bravo"), discoverStation("charlie"))
	if got := keyHint(m, "z"); got != "Surprise Me" {
		t.Errorf("z in a station list = %q, want Surprise Me", got)
	}
	seen := map[string]bool{}
	for range 60 {
		before := m.libTop().cursor
		m = libPress(t, m, "z")
		f := m.libTop()
		if f.cursor == before {
			t.Fatalf("z stayed on %q", f.entries[before].Title)
		}
		seen[f.entries[f.cursor].Title] = true
	}
	if len(seen) != 3 {
		t.Errorf("z picked %d of the 3 stations: %v", len(seen), seen)
	}
	if m.playlist.Len() != 0 || m.activeScreen() != screenLibrary {
		t.Fatalf("z queued %d tracks, screen %v", m.playlist.Len(), m.activeScreen())
	}
	// Enter plays the station picked, as on any row.
	picked := m.libTop().entries[m.libTop().cursor].Title
	m = libPress(t, m, "enter")
	if tr, _ := m.playlist.Track(m.playlist.Index()); tr.Title != picked {
		t.Errorf("Enter played %q, want %q", tr.Title, picked)
	}
}

// Without another station to pick, z is not offered and does nothing.
func TestContextualSurpriseMeNeedsStations(t *testing.T) {
	m := openTrending(t, discoverStation("alone"))
	if got := keyHint(m, "z"); got != "" {
		t.Errorf("z with one station = %q, want none", got)
	}
	m = libPress(t, m, "esc") // Discover's menu
	if got := keyHint(m, "z"); got != "" {
		t.Errorf("z on a menu = %q, want none", got)
	}
	m = libPress(t, m, "z")
	if f := m.libTop(); f.entries[f.cursor].Title != "Trending Stations" {
		t.Errorf("z on a menu moved to %q", f.entries[f.cursor].Title)
	}
}
