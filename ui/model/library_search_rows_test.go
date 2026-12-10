package model

import (
	"slices"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/ui"
)

// searchBodyLines is the search screen's body as plain text, a line each.
func searchBodyLines(m Model) []string {
	return strings.Split(ansi.Strip(m.renderLibraryBody()), "\n")
}

// Search is three rows (#325, owner 2026-12-08): the source selector on
// its own row, the query below it, and the shown source's type selector
// below the query. The selectors never share a row, at any width, and a
// row too narrow for its options shows the chosen one alone.
func TestSearchThreeRowLayout(t *testing.T) {
	m, _ := newSelectorSearch(t, selectorRows)
	m = libEnter(t, m, "Search")
	m = typeText(t, m, "b")
	for _, width := range []int{200, 120, 80, 50, 24} {
		restore := ui.WithPanelWidth(width)
		lines := searchBodyLines(m)
		restore()
		if len(lines) < 3 {
			t.Fatalf("width %d: body %q, want three rows at least", width, lines)
		}
		src, query, types := lines[0], lines[1], lines[2]
		if !strings.Contains(src, "Local") || strings.Contains(src, "All") || strings.Contains(src, "Search:") {
			t.Errorf("width %d: first row %q, want the source selector alone", width, src)
		}
		if !strings.HasPrefix(strings.TrimSpace(query), "Search: b") {
			t.Errorf("width %d: second row %q, want the query", width, query)
		}
		if !strings.Contains(types, "All") || strings.Contains(types, "Local") || strings.Contains(types, "Search:") {
			t.Errorf("width %d: third row %q, want the type selector alone", width, types)
		}
		for i, l := range lines[:3] {
			if w := lipgloss.Width(l); w > width {
				t.Errorf("width %d: row %d %q is %d wide", width, i, l, w)
			}
		}
		if width >= 50 {
			for _, want := range []string{"[Local]", "Spotify", "Radio"} {
				if !strings.Contains(src, want) {
					t.Errorf("width %d: source row %q lacks %q", width, src, want)
				}
			}
			for _, want := range []string{"[All]", "Artists", "Albums", "Tracks"} {
				if !strings.Contains(types, want) {
					t.Errorf("width %d: type row %q lacks %q", width, types, want)
				}
			}
		}
	}

	// Radio has one type: no type row, the results follow the query.
	m = libPress(t, m, "shift+up")
	lines := searchBodyLines(m)
	if !strings.Contains(lines[0], "[Radio]") || !strings.HasPrefix(strings.TrimSpace(lines[1]), "Search: b") {
		t.Fatalf("Radio rows %q, want the sources then the query", lines[:2])
	}
	if strings.Contains(lines[2], "All") || strings.Contains(lines[2], "[Stations]") {
		t.Errorf("Radio third row %q, want no type selector", lines[2])
	}

	// One source with types: no source row, the query first.
	search := catalogSearch{fakeSearch{loads: &[]string{}, sources: []string{catalog.Local}, types: selectorTypes,
		results: func(string) []library.Entry {
			return []library.Entry{{ID: "Berg", Title: "Berg", Section: "Artists", Source: catalog.Local, Open: library.Menu("Berg")}}
		}}}
	single := newLibraryModel(library.Menu("Music", library.Entry{Title: "Search", Open: search}))
	single = libEnter(t, single, "Search")
	single = typeText(t, single, "b")
	lines = searchBodyLines(single)
	if !strings.HasPrefix(strings.TrimSpace(lines[0]), "Search: b") || !strings.Contains(lines[1], "[All]") || strings.Contains(lines[1], "Local") {
		t.Errorf("single source rows %q, want the query, then the types", lines[:2])
	}
}

// The empty query shows the selectors and the query, and no sentence
// about what is searched: the selected source says where (#325).
func TestSearchEmptyQueryHasNoIdleSentence(t *testing.T) {
	m, _ := newSelectorSearch(t, selectorRows)
	m = libEnter(t, m, "Search")
	body := ansi.Strip(m.renderLibraryBody())
	for _, sentence := range []string{"Type to search", "your library."} {
		if strings.Contains(body, sentence) {
			t.Errorf("empty search body says %q: %q", sentence, body)
		}
	}
	lines := searchBodyLines(m)
	if !strings.Contains(lines[0], "Local") || !strings.HasPrefix(strings.TrimSpace(lines[1]), "Search:") || !strings.Contains(lines[2], "All") {
		t.Errorf("empty search rows %q, want sources, query, types", lines[:3])
	}
	for _, l := range lines[3:] {
		if strings.TrimSpace(l) != "" {
			t.Errorf("empty search body row %q, want nothing below the selectors", l)
		}
	}
}

// The types are the source's capabilities, not the query's matches
// (#325, owner 2026-12-08): a type with no match stays a step away, shows
// that it has none, and the options never change as the user types.
func TestSearchTypesStableWithoutMatches(t *testing.T) {
	m, loads := newSelectorSearch(t, func(q string) tabRows {
		if q == "bz" { // nothing at all for Local
			return tabRows{catalog.Spotify: {result("Bz", "Tracks")}}
		}
		return selectorRows(q) // Local: artists and albums, no tracks
	})
	m = libEnter(t, m, "Search")
	m = typeText(t, m, "b")
	typeRow := func() string {
		_, typ := m.libSearchSelectorPlain()
		return typ
	}
	before := typeRow()
	loaded := len(*loads)

	m = libPress(t, m, "shift+left") // All wraps to the last type: Tracks, which has no match
	if m.lib.searchType != "Tracks" {
		t.Fatalf("Shift+Left from All: type %q, want Tracks though it has no match", m.lib.searchType)
	}
	if got := libRowTitles(m); len(got) != 1 || got[0] != "No tracks match in your library" {
		t.Errorf("Tracks rows %v, want its no-match row", got)
	}
	if sl, _ := m.libSearchLevel(); sl.Query() != "b" || !m.lib.searchInput {
		t.Errorf("query %q (input %v), want b still edited", sl.Query(), m.lib.searchInput)
	}
	m = libPress(t, m, "shift+right") // wraps to All
	if m.lib.searchType != "" {
		t.Errorf("Shift+Right from Tracks: type %q, want All", m.lib.searchType)
	}
	for _, want := range []string{"Artists", "Albums", "Tracks", "All"} {
		m = libPress(t, m, "shift+right")
		if want == "All" {
			want = ""
		}
		if m.lib.searchType != want {
			t.Errorf("stepping right: type %q, want %q", m.lib.searchType, want)
		}
	}
	if len(*loads) != loaded {
		t.Errorf("the type selector loaded %v", (*loads)[loaded:])
	}

	// Typing to a query with no Local match keeps every option.
	m = typeText(t, m, "z")
	if after := typeRow(); after != before {
		t.Errorf("type row changed with the query: %q, then %q", before, after)
	}
	m = libPress(t, m, "shift+right")
	if m.lib.searchType != "Artists" || !slices.Equal(libRowTitles(m), []string{"No artists match in your library"}) {
		t.Errorf("Artists for bz: type %q rows %v, want its no-match row", m.lib.searchType, libRowTitles(m))
	}
}
