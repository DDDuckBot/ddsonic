package model

import (
	"slices"
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/ui"
)

// tabRows is a scripted search's rows by source; a source missing from it
// has no matches.
type tabRows map[string][]library.Entry

// newTabbedSearch is a search of Local, Spotify and Radio whose rows rows
// returns for each query, read from every source's catalog.
func newTabbedSearch(t *testing.T, rows func(q string) tabRows) Model {
	t.Helper()
	sources := []string{catalog.Local, catalog.Spotify, catalog.Radio}
	search := catalogSearch{fakeSearch{loads: &[]string{}, sources: sources, results: func(q string) []library.Entry {
		byTab := rows(q)
		var out []library.Entry
		for _, s := range sources {
			tab := byTab[s]
			if len(tab) == 0 {
				tab = []library.Entry{{Title: "No matches in your library"}}
			}
			for _, e := range tab {
				e.Source = s
				out = append(out, e)
			}
		}
		return out
	}}}
	return newLibraryModel(library.Menu("Music", library.Entry{Title: "Search", Open: search}))
}

func result(id, section string) library.Entry {
	return library.Entry{ID: id, Title: id, Section: section, Open: library.Menu(id)}
}

// Results show a tab at a time: on first use the first with matches, and
// from then on the same tab while the query changes, whatever matches.
func TestLibrarySearchTabsStayPut(t *testing.T) {
	m := newTabbedSearch(t, func(q string) tabRows {
		switch q {
		case "b":
			return tabRows{catalog.Spotify: {result("Bach", "Artists")}, catalog.Radio: {result("BBC", "Stations")}}
		case "be":
			return tabRows{catalog.Local: {result("Beethoven", "Artists")}}
		}
		return nil
	})
	m = libPress(t, m, "/")
	m = typeText(t, m, "b")
	if got := libRowTitles(m); !slices.Equal(got, []string{"Bach"}) || m.lib.searchTab != catalog.Spotify {
		t.Fatalf("first results = %v in %q, want Spotify's, the first tab with matches", got, m.lib.searchTab)
	}
	m = typeText(t, m, "e")
	if got := libRowTitles(m); !slices.Equal(got, []string{"No matches in your library"}) {
		t.Errorf("after typing on = %v, want Spotify's tab still, without matches", got)
	}
	tabs := m.libSearchTabLine()
	if !strings.Contains(tabs, "Local") || !strings.Contains(tabs, "[Spotify]") || !strings.Contains(tabs, "Radio") {
		t.Errorf("tab strip = %q, want every source, Spotify shown", tabs)
	}
	// 1 shows Local's results, in the results; in the query a digit is text.
	m = libPress(t, m, "enter")
	m = libPress(t, m, "1")
	if got := libRowTitles(m); !slices.Equal(got, []string{"Beethoven"}) || m.lib.searchInput {
		t.Errorf("after 1 = %v (input %v), want Local's results", got, m.lib.searchInput)
	}
	if v := m.libraryKeyView(); !v.has("3") || v.has("4") {
		t.Errorf("search results keys = %+v, want 1-3 to choose a source", v.own)
	}
	m = libPress(t, m, "4") // no fourth tab
	if got := libRowTitles(m); !slices.Equal(got, []string{"Beethoven"}) {
		t.Errorf("after 4 = %v", got)
	}
	m = libPress(t, m, "/")
	m = typeText(t, m, "3")
	if sl, _ := m.libSearchLevel(); sl.Query() != "be3" {
		t.Errorf("query = %q, want the digit typed", sl.Query())
	}
}

// Each tab keeps its cursor across switches, and a refresh keeps it on the
// same row, or one of the same kind when that row is gone.
func TestLibrarySearchTabCursors(t *testing.T) {
	spotify := []library.Entry{result("Bach", "Artists"), result("B Minor Mass", "Albums"), result("Brandenburg", "Albums")}
	local := []library.Entry{result("Bartók", "Artists"), result("Berg", "Artists"), result("Bolero", "Albums")}
	m := newTabbedSearch(t, func(string) tabRows {
		return tabRows{catalog.Local: slices.Clone(local), catalog.Spotify: slices.Clone(spotify)}
	})
	m = libPress(t, m, "/")
	m = typeText(t, m, "b")
	m = libPress(t, m, "enter")
	libSelect(t, &m, "Berg")
	m = libPress(t, m, "2")
	libSelect(t, &m, "Brandenburg")
	m = libPress(t, m, "1")
	if f := m.libTop(); f.entries[f.cursor].Title != "Berg" {
		t.Errorf("back on Local the cursor is on %q, want Berg", f.entries[f.cursor].Title)
	}

	// A sync reorders both tabs and drops Spotify's row under the cursor.
	local = []library.Entry{result("Bolero", "Albums"), result("Berg", "Artists"), result("Bartók", "Artists")}
	spotify = []library.Entry{result("Bach", "Artists"), result("B Minor Mass", "Albums"), result("Brahms", "Artists")}
	updated, cmd := m.Update(CatalogChangedMsg{Provider: catalog.Spotify})
	m = libRun(t, updated.(Model), cmd)
	if f := m.libTop(); f.entries[f.cursor].Title != "Berg" {
		t.Errorf("after the refresh the cursor is on %q, want Berg", f.entries[f.cursor].Title)
	}
	m = libPress(t, m, "2")
	if f := m.libTop(); f.entries[f.cursor].Title != "B Minor Mass" {
		t.Errorf("Spotify's cursor is on %q, want the album that took the gone one's place", f.entries[f.cursor].Title)
	}

	// A new query starts every tab at the top.
	m = libPress(t, m, "/")
	m = typeText(t, m, "a")
	m = libPress(t, m, "enter")
	m = libPress(t, m, "1")
	if f := m.libTop(); f.cursor != 0 {
		t.Errorf("after a new query Local's cursor is at %d, want the top", f.cursor)
	}
}

// source: names the tab to show.
func TestLibrarySearchSourceOperatorShowsItsTab(t *testing.T) {
	m := newTabbedSearch(t, func(q string) tabRows {
		if strings.Contains(q, "source:radio") {
			return tabRows{catalog.Radio: {result("WBGO", "Stations")}}
		}
		return tabRows{catalog.Local: {result("Jazz", "Albums")}, catalog.Radio: {result("WBGO", "Stations")}}
	})
	m = libPress(t, m, "/")
	m = typeText(t, m, "jazz")
	if m.lib.searchTab != catalog.Local {
		t.Fatalf("shown tab %q, want Local", m.lib.searchTab)
	}
	m = typeText(t, m, " source:radio")
	if got := libRowTitles(m); !slices.Equal(got, []string{"WBGO"}) {
		t.Errorf("source:radio shows %v, want Radio's tab", got)
	}
}

// A narrow panel shows the shown tab alone, with its place among them.
func TestLibrarySearchTabsNarrow(t *testing.T) {
	m := newTabbedSearch(t, func(string) tabRows { return tabRows{catalog.Spotify: {result("Bach", "Artists")}} })
	m = libPress(t, m, "/")
	m = typeText(t, m, "b")
	defer ui.WithPanelWidth(20)()
	if got := m.libSearchTabLine(); !strings.Contains(got, "◂ Spotify 2/3 ▸") {
		t.Errorf("narrow tab strip = %q", got)
	}
	if got := m.renderLibraryBody(); !strings.Contains(got, "◂ Spotify 2/3 ▸") || !strings.Contains(got, "Bach") {
		t.Errorf("narrow body = %q", got)
	}
}

// A single source needs no tabs: search is as it was.
func TestLibrarySearchSingleSourceHasNoTabs(t *testing.T) {
	m, _ := newSearchModel(t)
	m = libPress(t, m, "/")
	m = typeText(t, m, "x")
	budget := m.libListBudget()
	if m.libSearchTabLine() != "" || m.libTop().tabs != nil {
		t.Errorf("single source has tabs: %q", m.libSearchTabLine())
	}
	m = libPress(t, m, "enter")
	if v := m.libraryKeyView(); v.has("1") {
		t.Errorf("single source binds 1: %+v", v.own)
	}
	tabbed := newTabbedSearch(t, func(string) tabRows { return nil })
	tabbed = libPress(t, tabbed, "/")
	if tabbed.libListBudget() != budget-1 {
		t.Errorf("list budget %d with tabs, %d without; want one line for the strip", tabbed.libListBudget(), budget)
	}
}

// A new query's results start at the top of the shown tab, though the old
// query's row under the cursor is among them: Enter pressed before the query
// settled, a settled query, and a source: filter alike.
func TestLibrarySearchEnterBeforeResultsStartsAtTop(t *testing.T) {
	m := newTabbedSearch(t, func(q string) tabRows {
		// Each query's top row is in the next one's results, lower down.
		local := map[string][]string{
			"b":                 {"Berg"},
			"be":                {"Beethoven", "Bolero", "Berg"},
			"bee":               {"Bolero", "Beethoven", "Berg"},
			"bee source:local":  {"Berg", "Beethoven", "Bolero"},
			"bee source:locals": {"Beethoven", "Bolero", "Berg"},
		}[q]
		rows := tabRows{catalog.Radio: {result("BBC", "Stations")}}
		for _, id := range local {
			rows[catalog.Local] = append(rows[catalog.Local], result(id, "Artists"))
		}
		return rows
	})
	m = libPress(t, m, "/")
	m = typeText(t, m, "b")
	m = libPress(t, m, "enter")
	m = libPress(t, m, "/")
	// "e" is typed and Enter pressed before its pause ends: the pending
	// tick is never delivered, and Enter runs the query itself.
	updated, _ := m.Update(libKey("e"))
	m = libPress(t, updated.(Model), "enter")
	if f := m.libTop(); m.lib.searchInput || f.cursor != 0 || f.entries[f.cursor].Title != "Beethoven" {
		t.Errorf("Enter before \"be\" settled: cursor on %q (input %v), want Beethoven, the top", f.entries[f.cursor].Title, m.lib.searchInput)
	}

	// Typed and settled, a new query starts at the top too.
	m = libPress(t, m, "/")
	m = typeText(t, m, "e")
	if f := m.libTop(); f.cursor != 0 {
		t.Errorf("after \"bee\" settled the cursor is on %q, want Bolero, the top", f.entries[f.cursor].Title)
	}
	m = libPress(t, m, "enter")

	// The same with a source: filter.
	m = libPress(t, m, "/")
	for _, r := range " source:local" {
		updated, _ = m.Update(libKey(string(r)))
		m = updated.(Model)
	}
	m = libPress(t, m, "enter")
	if f := m.libTop(); f.cursor != 0 || m.lib.searchTab != catalog.Local {
		t.Errorf("Enter before the source: filter settled: cursor on %q in %q, want Berg, the top of Local", f.entries[f.cursor].Title, m.lib.searchTab)
	}

	// A tab switched to while the new query loads starts at the top too,
	// and so does the tab left: their cursors were on the old rows.
	m = libPress(t, m, "/")
	updated, _ = m.Update(libKey("s"))
	updated, load := updated.(Model).Update(libKey("enter"))
	m = libPress(t, updated.(Model), "3")
	m = libRun(t, m, load)
	if f := m.libTop(); f.cursor != 0 || m.lib.searchTab != catalog.Radio {
		t.Errorf("Radio, switched to before the results: cursor %d in %q, want the top of Radio", f.cursor, m.lib.searchTab)
	}
	m = libPress(t, m, "1")
	if f := m.libTop(); f.cursor != 0 {
		t.Errorf("back on Local the cursor is on %q, want the top", f.entries[f.cursor].Title)
	}
}
