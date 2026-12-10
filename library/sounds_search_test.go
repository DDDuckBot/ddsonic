package library

// ddsonic: Sounds' search tab (#47).

import (
	"slices"
	"testing"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/internal/ambient"
	"github.com/bjarneo/cliamp/internal/noise"
)

// newSoundsSearch is the search fixture's sources with Sounds, offering
// recordings.
func newSoundsSearch(t *testing.T, recordings []ambient.Recording) (*fakeCatalog, Level) {
	t.Helper()
	cat, _, _ := newCatalogFixture()
	root := Root(Sources{Local: &fakeProvider{name: "Local"}, Radio: &directoryRadio{fakeProvider{name: "Radio"}},
		MusicDir: "/m", Catalog: cat, Sounds: true, AmbientSounds: recordings})
	return cat, child(t, root, "Search")
}

// soundsTab is the Sounds tab's rows of a search.
func soundsTab(t *testing.T, search Level, query string) []Entry {
	t.Helper()
	var tab []Entry
	for _, e := range searchFor(t, search, query) {
		if e.Source == SoundsSource {
			tab = append(tab, e)
		}
	}
	return tab
}

type soundRow struct{ section, title string }

func soundRows(rows []Entry) []soundRow {
	var out []soundRow
	for _, e := range rows {
		out = append(out, soundRow{e.Section, e.Title})
	}
	return out
}

// Sounds is search's last tab, after Radio, as on the Music root. It finds
// sounds by title, by description and by list, Ambient Sounds before
// Generated Noise, and every recording offered, cached or not: it reads
// only the manifest and the noise colors.
func TestSoundsSearchTab(t *testing.T) {
	_, search := newSoundsSearch(t, ambient.Recordings)
	if got := search.(SearchLevel).Sources(); !slices.Equal(got, []string{catalog.Local, catalog.Radio, SoundsSource}) {
		t.Fatalf("tabs = %v", got)
	}
	none := []soundRow{{"", noMatches}}
	for _, tc := range []struct {
		query string
		want  []soundRow
	}{
		{"spaceship", []soundRow{{"Ambient Sounds", "Spaceship 1"}, {"Ambient Sounds", "Spaceship 2"}}},
		{"pink", []soundRow{{"Generated Noise", "Pink noise"}}},
		// Descriptions: the spaceships' and the noise colors'.
		{"hum", []soundRow{{"Ambient Sounds", "Spaceship 1"}, {"Generated Noise", "Gray noise"}}}, // "human"
		{"cockpit machinery", []soundRow{{"Ambient Sounds", "Spaceship 2"}}},
		{"steady", []soundRow{{"Ambient Sounds", "Spaceship 1"}, {"Generated Noise", "White noise"}}},
		{"rumble", []soundRow{{"Ambient Sounds", "Spaceship 2"}, {"Generated Noise", "Brown noise"}}},
		{"relaxation sleep", []soundRow{{"Generated Noise", "Pink noise"}}},
		// The list's name, as an album's.
		{"album:ambient rain", []soundRow{{"Ambient Sounds", "Rain"}}},
		{"generated gray", []soundRow{{"Generated Noise", "Gray noise"}}},
		// Search's word rules: accents and case ignored, a single letter
		// alone a whole word but beside a longer word a prefix, a phrase in
		// order.
		{"CÓFFEE", []soundRow{{"Ambient Sounds", "Coffee Shop"}}},
		{"s", none},
		{"coffee s", []soundRow{{"Ambient Sounds", "Coffee Shop"}}},
		{`"cockpit hum"`, []soundRow{{"Ambient Sounds", "Spaceship 1"}}},
		{`"hum cockpit"`, none},
		// Fields a sound cannot meet; source: and type: are ignored.
		{"title:hum", none},
		{"artist:rain", none},
		{"genre:rain", none},
		{"type:album rain", []soundRow{{"Ambient Sounds", "Rain"}}}, // retired (#325): ignored
		{"rain source:local", []soundRow{{"Ambient Sounds", "Rain"}}},
		{"rain source:sounds", []soundRow{{"Ambient Sounds", "Rain"}}},
		{"type:track rain", []soundRow{{"Ambient Sounds", "Rain"}}},
		{"nothing", none},
	} {
		if got := soundRows(soundsTab(t, search, tc.query)); !slices.Equal(got, tc.want) {
			t.Errorf("%q: Sounds tab = %v, want %v", tc.query, got, tc.want)
		}
	}

	// Rows are the browsed rows, with an ID unique across the tab: the
	// track's path.
	rows := soundsTab(t, search, "noise")
	browsed := load(t, child(t, child(t, Root(Sources{Sounds: true}), "Sounds"), "Generated Noise"))
	if len(rows) != len(browsed) {
		t.Fatalf("noise = %v, want the %d colors", soundRows(rows), len(browsed))
	}
	for i, e := range rows {
		b := browsed[i]
		if e.Title != b.Title || e.Track == nil || e.Track.Path != b.Track.Path || e.Track.Title != b.Track.Title ||
			e.Track.Album != b.Track.Album || !e.Track.Realtime || e.ID != b.Track.Path {
			t.Errorf("row %+v, browsed %+v", e, b)
		}
	}
}

// Enter on a sound plays it with the rest of its list queued, as browsing
// does.
func TestSoundsSearchPlaysItsList(t *testing.T) {
	_, search := newSoundsSearch(t, ambient.Recordings)
	rows := soundsTab(t, search, "spaceship 2")
	if len(rows) != 1 {
		t.Fatalf("rows = %v", soundRows(rows))
	}
	played, at := playFrom(t, rows[0])
	var want []string
	for _, r := range ambient.Recordings {
		want = append(want, r.Title)
	}
	if !slices.Equal(played, want) || played[at] != "Spaceship 2" {
		t.Errorf("plays %v from %d, want the recordings from Spaceship 2", played, at)
	}

	rows = soundsTab(t, search, "brown")
	played, at = playFrom(t, rows[0])
	if len(played) != len(noise.Colors) || played[at] != noise.Brown.Name() {
		t.Errorf("plays %v from %d, want the colors from brown", played, at)
	}
}

// source: is retired from the screen (#325): source:radio still finds
// Sounds' rain, and source:sounds still searches the catalog's tabs.
func TestSoundsSearchIgnoresRetiredSource(t *testing.T) {
	cat, search := newSoundsSearch(t, ambient.Recordings)
	searchFor(t, search, "rain source:sounds")
	if len(cat.queries) != 1 {
		t.Errorf("catalog searched %+v for source:sounds, want once, for the other tabs", cat.queries)
	}
	var found bool
	for _, e := range searchFor(t, search, "rain source:radio") {
		found = found || e.Source == SoundsSource && e.Title == "Rain"
	}
	if !found {
		t.Error("source:radio hid Sounds' Rain")
	}
}

// With no recordings offered (no place to download them from), the tab
// finds noise alone; without Sounds there is no tab.
func TestSoundsSearchWithoutRecordings(t *testing.T) {
	_, search := newSoundsSearch(t, nil)
	if got := soundRows(soundsTab(t, search, "spaceship")); !slices.Equal(got, []soundRow{{"", noMatches}}) {
		t.Errorf("spaceship = %v, want no matches", got)
	}
	if got := soundRows(soundsTab(t, search, "white")); !slices.Equal(got, []soundRow{{"Generated Noise", "White noise"}}) {
		t.Errorf("white = %v", got)
	}

	_, _, plain := newSearchFixture(t)
	if got := plain.(SearchLevel).Sources(); slices.Contains(got, SoundsSource) {
		t.Errorf("tabs without Sounds = %v", got)
	}
}
