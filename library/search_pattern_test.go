package library

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/internal/ambient"
)

// beyondTitles is the rows of a search that reach outside the catalog.
func beyondTitles(rows []Entry) []string {
	var out []string
	for _, e := range rows {
		if SearchBeyond(e) {
			out = append(out, e.Title)
		}
	}
	return out
}

// A /pattern/ is searched only in what ddsonic holds (#325): the catalog
// is asked with the pattern, and no row offers to search Spotify or the
// radio directory online with it, before a directory is imported too.
// Nothing is sent anywhere, whatever row is opened.
func TestSearchPatternStaysLocal(t *testing.T) {
	r, search := directorySearchFixture(t, &fakeDirectory{names: []string{"Holst FM"}, size: 2})
	rows := searchFor(t, search, `/^holst/ planets`)
	if got := beyondTitles(rows); len(got) != 0 {
		t.Errorf("a pattern offers %q, want no search beyond the library", got)
	}
	for _, e := range rows {
		if e.Intent == IntentSearch || e.Provider != nil {
			t.Errorf("row %q searches a provider", e.Title)
		}
		if e.Open != nil {
			load(t, e.Open)
		}
	}
	if r.live.Load() != 0 {
		t.Errorf("%d live directory searches", r.live.Load())
	}
	// The ordinary search keeps its rows.
	if got := beyondTitles(searchFor(t, search, "holst")); len(got) != 2 {
		t.Errorf("an ordinary query offers %q, want Spotify's and the directory's", got)
	}
}

// Once a directory is imported, the Radio tab offers to search it with the
// pattern: page by page through the directory, in its A–Z or Z–A order,
// keeping the stations whose name or tags match every term.
func TestSearchPatternRadioDirectory(t *testing.T) {
	dir := &fakeDirectory{names: []string{"Holst Mars FM", "Jazz Holst", "Rock FM", "Mars Holst Radio", "Radio Holst"}, size: 2, imported: true}
	r, search := directorySearchFixture(t, dir)
	row := directoryRow(t, searchFor(t, search, `/^(holst|radio)/`))
	if row.Title != "Search the radio directory for “/^(holst|radio)/”" {
		t.Errorf("row %q", row.Title)
	}
	pl, ok := row.Open.(PagedLevel)
	if !ok {
		t.Fatalf("the row opens %T, want the directory a page at a time", row.Open)
	}
	dir.calls = nil
	got, next, err := pl.LoadPage(context.Background(), OpeningSort(row.Open.(SortableLevel)), "")
	if err != nil || !slices.Equal(titles(got), []string{"Holst Mars FM", "Radio Holst"}) || next != "" {
		t.Errorf("A–Z = %q, %q, %v", titles(got), next, err)
	}
	if want := []string{"az:", "az:2", "az:4"}; !slices.Equal(dir.calls, want) {
		t.Errorf("directory reads %q, want %q", dir.calls, want)
	}
	za, _, _ := pl.LoadPage(context.Background(), SortZA, "")
	if !slices.Equal(titles(za), []string{"Radio Holst", "Holst Mars FM"}) {
		t.Errorf("Z–A = %q", titles(za))
	}

	dir.calls = nil
	row = directoryRow(t, searchFor(t, search, `mars genre:/x/`))
	if row.Title != "Search the radio directory for “mars genre:/x/”" {
		t.Errorf("row %q", row.Title)
	}
	got, _, _ = row.Open.(PagedLevel).LoadPage(context.Background(), SortAZ, "")
	if len(got) != 0 || !slices.Equal(dir.calls, []string{"az:", "az:2", "az:4"}) {
		t.Errorf("mars genre:/x/ = %q in reads %q, want none, every page read in order", titles(got), dir.calls)
	}
	dir.calls = nil
	got, _, _ = directoryRow(t, searchFor(t, search, `mars /fm$/`)).Open.(PagedLevel).LoadPage(context.Background(), SortAZ, "")
	if !slices.Equal(titles(got), []string{"Holst Mars FM"}) {
		t.Errorf("mars /fm$/ = %q", titles(got))
	}

	// Cancelled, it stops.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := pl.LoadPage(ctx, SortAZ, ""); err == nil {
		t.Error("a cancelled directory read went on")
	}
	if r.live.Load() != 0 {
		t.Errorf("%d live directory searches", r.live.Load())
	}
}

// A malformed pattern is said, briefly, and nothing is searched.
func TestSearchBadPattern(t *testing.T) {
	cat, _, search := newSearchFixture(t)
	before := len(cat.queries)
	_, err := search.(SearchLevel).WithQuery(`holst /(5|6/`).Load(context.Background())
	if err == nil || err.Error() != "invalid pattern /(5|6/: missing closing )" {
		t.Errorf("error %v", err)
	}
	if len(cat.queries) != before {
		t.Errorf("searched %+v", cat.queries[before:])
	}
}

// Sounds and favorite channels, searched in memory, match a pattern too.
func TestSearchPatternInMemory(t *testing.T) {
	_, search := newSoundsSearch(t, ambient.Recordings)
	if got := soundRows(soundsTab(t, search, `/^(rain|pink)/`)); !slices.Equal(got, []soundRow{{"Ambient Sounds", "Rain"}, {"Generated Noise", "Pink noise"}}) {
		t.Errorf("sounds %v", got)
	}
	if got := soundRows(soundsTab(t, search, `title:/cockpit/`)); !slices.Equal(got, []soundRow{{"", noMatches}}) {
		t.Errorf("title:/cockpit/ = %v, want none: it is in a description", got)
	}

	cat, _, _ := newCatalogFixture()
	channels := child(t, Root(Sources{Radio: &directoryRadio{fakeProvider{name: "Radio"}}, Channels: snapshotChannels(t), Catalog: cat,
		ChannelFavorites: refs(ChannelRef{ID: "lofi", Name: "Lofi"}, ChannelRef{ID: "edm", Name: "EDM Mix"})}), "Search")
	var got []string
	for _, e := range searchFor(t, channels, `/MIX$/`) {
		if e.Section == "Stations" && strings.Contains(e.ID, "edm") {
			got = append(got, e.Title)
		}
	}
	if !slices.Equal(got, []string{"EDM Mix"}) {
		t.Errorf("channels %q", got)
	}
}
