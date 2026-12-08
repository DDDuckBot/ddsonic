package model

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"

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
	tabs := libSearchTabLine(m)
	if !strings.Contains(tabs, "Local") || !strings.Contains(tabs, "[Spotify]") || !strings.Contains(tabs, "Radio") {
		t.Errorf("tab strip = %q, want every source, Spotify shown", tabs)
	}
	// Shift+Up shows Local's results, the tab before; digits choose no
	// tab, and in the query they are text.
	m = libPress(t, m, "enter")
	m = libPress(t, m, "shift+up")
	if got := libRowTitles(m); !slices.Equal(got, []string{"Beethoven"}) || m.lib.searchInput {
		t.Errorf("after Shift+Up = %v (input %v), want Local's results", got, m.lib.searchInput)
	}
	if v := m.libraryKeyView(); !v.has("shift+up") || !v.has("shift+down") || v.has("1") {
		t.Errorf("search results keys = %+v, want Shift ↑ ↓ to choose a source, no digits", v.own)
	}
	m = libPress(t, m, "3")
	if got := libRowTitles(m); !slices.Equal(got, []string{"Beethoven"}) || m.lib.searchTab != catalog.Local {
		t.Errorf("after 3 = %v in %q, want Local still", got, m.lib.searchTab)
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
	m = libPress(t, m, "shift+down")
	libSelect(t, &m, "Brandenburg")
	m = libPress(t, m, "shift+up")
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
	m = libPress(t, m, "shift+down")
	if f := m.libTop(); f.entries[f.cursor].Title != "B Minor Mass" {
		t.Errorf("Spotify's cursor is on %q, want the album that took the gone one's place", f.entries[f.cursor].Title)
	}

	// A new query starts every tab at the top.
	m = libPress(t, m, "/")
	m = typeText(t, m, "a")
	m = libPress(t, m, "enter")
	m = libPress(t, m, "shift+up")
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

// A narrow panel shows the shown tab alone, between the step arrows, and
// still the shown one after a step.
func TestLibrarySearchTabsNarrow(t *testing.T) {
	m := newTabbedSearch(t, func(string) tabRows {
		return tabRows{catalog.Spotify: {result("Bach", "Artists")}, catalog.Radio: {result("BBC", "Stations")}}
	})
	m = libPress(t, m, "/")
	m = typeText(t, m, "b")
	defer ui.WithPanelWidth(20)()
	if got := libSearchTabLine(m); !strings.Contains(got, "◂ Spotify ▸") || strings.Contains(got, "Local") {
		t.Errorf("narrow tab strip = %q", got)
	}
	if got := m.renderLibraryBody(); !strings.Contains(got, "◂ Spotify ▸") || !strings.Contains(got, "Bach") {
		t.Errorf("narrow body = %q", got)
	}
	m.libSearchStepSource(1) // not through Update, whose layout resets the width
	if got := libSearchTabLine(m); !strings.Contains(got, "◂ Radio ▸") {
		t.Errorf("narrow tab strip after Shift+Down = %q, want Radio", got)
	}
}

// A single source needs no tabs: search is as it was.
func TestLibrarySearchSingleSourceHasNoTabs(t *testing.T) {
	m, _ := newSearchModel(t)
	m = libPress(t, m, "/")
	m = typeText(t, m, "x")
	budget := m.libListBudget()
	if libSearchTabLine(m) != "" || m.libTop().tabs != nil {
		t.Errorf("single source has tabs: %q", libSearchTabLine(m))
	}
	m = libPress(t, m, "enter")
	if v := m.libraryKeyView(); v.has("1") || v.has("shift+up") || v.has("shift+down") {
		t.Errorf("single source binds a source key: %+v", v.own)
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
	m = libPress(t, updated.(Model), "shift+up") // wraps from the first to the last
	m = libRun(t, m, load)
	if f := m.libTop(); f.cursor != 0 || m.lib.searchTab != catalog.Radio {
		t.Errorf("Radio, switched to before the results: cursor %d in %q, want the top of Radio", f.cursor, m.lib.searchTab)
	}
	m = libPress(t, m, "shift+down") // wraps from the last to the first
	if f := m.libTop(); f.cursor != 0 {
		t.Errorf("back on Local the cursor is on %q, want the top", f.entries[f.cursor].Title)
	}
}

// Shift+Up and Shift+Down step through the tabs from the query too: the
// query, its text cursor and each tab's cursor stay, and the keys neither
// edit the text nor seek. Plain arrows still edit, and Vim keys still move.
func TestLibrarySearchTabsStepFromQuery(t *testing.T) {
	local := []library.Entry{result("Bartók", "Artists"), result("Berg", "Artists")}
	m := newTabbedSearch(t, func(string) tabRows {
		return tabRows{catalog.Local: slices.Clone(local), catalog.Spotify: {result("Bach", "Artists")}}
	})
	m = libPress(t, m, "/")
	m = typeText(t, m, "b1")
	m = libPress(t, m, "enter")
	m = libPress(t, m, "j") // Vim down, onto Berg
	if f := m.libTop(); f.entries[f.cursor].Title != "Berg" {
		t.Fatalf("after j the cursor is on %q, want Berg", f.entries[f.cursor].Title)
	}
	m = libPress(t, m, "/")
	m = libPress(t, m, "left") // the text cursor, between b and 1
	textCursor := m.textInput.cursor
	for _, key := range []string{"shift+down", "shift+up"} {
		c := libClone(m)
		if _, handled := c.handleLibraryKey(libKey(key)); !handled {
			t.Errorf("%s in the query passes on to cliamp's seek", key)
		}
	}
	m = libPress(t, m, "shift+down")
	if sl, _ := m.libSearchLevel(); sl.Query() != "b1" || !m.lib.searchInput || m.lib.searchTab != catalog.Spotify || m.textInput.cursor != textCursor {
		t.Errorf("Shift+Down in the query: %q (input %v, text cursor %d) in %q, want b1 still edited at %d, in Spotify",
			sl.Query(), m.lib.searchInput, m.textInput.cursor, m.lib.searchTab, textCursor)
	}
	m = libPress(t, m, "shift+up")
	if f := m.libTop(); f.entries[f.cursor].Title != "Berg" || m.lib.searchTab != catalog.Local {
		t.Errorf("back on %q the cursor is on %q, want Berg in Local", m.lib.searchTab, f.entries[f.cursor].Title)
	}
	m = libPress(t, m, "x") // typed at the text cursor
	if sl, _ := m.libSearchLevel(); sl.Query() != "bx1" {
		t.Errorf("query = %q, want bx1: the text cursor kept its place", sl.Query())
	}
	if v := m.libraryKeyView(); !v.has("shift+up") || !strings.Contains(strings.Join(m.libKeyBarLines(200), " "), "Source") {
		t.Errorf("query keys = %+v, want Shift ↑ ↓ Source", v.own)
	}
}

// Stepping wraps at both ends and reaches every tab, however many.
func TestLibrarySearchTabsStepManySources(t *testing.T) {
	var sources []string
	for i := range 12 {
		sources = append(sources, fmt.Sprintf("src%02d", i))
	}
	search := catalogSearch{fakeSearch{loads: &[]string{}, sources: sources, results: func(string) []library.Entry {
		var out []library.Entry
		for _, s := range sources {
			out = append(out, library.Entry{ID: s, Title: s, Section: "Albums", Source: s, Open: library.Menu(s)})
		}
		return out
	}}}
	m := newLibraryModel(library.Menu("Music", library.Entry{Title: "Search", Open: search}))
	m = libPress(t, m, "/")
	m = typeText(t, m, "q")
	m = libPress(t, m, "enter")
	m = libPress(t, m, "shift+up")
	if m.lib.searchTab != sources[11] || libRowTitles(m)[0] != sources[11] {
		t.Fatalf("Shift+Up from the first shows %q, want the last, %q", m.lib.searchTab, sources[11])
	}
	for i := range sources {
		m = libPress(t, m, "shift+down")
		if want := sources[i]; m.lib.searchTab != want {
			t.Fatalf("Shift+Down step %d shows %q, want %q", i+1, m.lib.searchTab, want)
		}
	}
	defer ui.WithPanelWidth(30)()
	if got := libSearchTabLine(m); !strings.Contains(got, "◂ ") || !strings.Contains(got, library.SourceLabel(sources[11])) {
		t.Errorf("narrow tab strip = %q, want the shown tab, %q", got, library.SourceLabel(sources[11]))
	}
}

// Terminals send the Shift+arrows as escape sequences that the pinned
// Bubble Tea reads as the keys the selectors bind: xterm's CSI 1;2 A to D,
// and rxvt's CSI a to d.
func TestLibrarySearchTabKeysDecodeFromTerminal(t *testing.T) {
	for seq, want := range map[string]string{
		"\x1b[1;2A": "shift+up", "\x1b[1;2B": "shift+down",
		"\x1b[a": "shift+up", "\x1b[b": "shift+down",
		"\x1b[1;2D": "shift+left", "\x1b[1;2C": "shift+right",
		"\x1b[d": "shift+left", "\x1b[c": "shift+right",
	} {
		var d uv.EventDecoder
		n, ev := d.Decode([]byte(seq))
		key, ok := ev.(uv.KeyPressEvent)
		if !ok || n != len(seq) {
			t.Errorf("%q decodes to %T (%d bytes), want a key press", seq, ev, n)
			continue
		}
		if got := tea.KeyPressMsg(key).String(); got != want {
			t.Errorf("%q reads as %q, want %q", seq, got, want)
		}
	}
}

// libSearchTabLine is the search's selector lines as one string.
func libSearchTabLine(m Model) string { return strings.Join(m.libSearchSelectorLines(), "\n") }
