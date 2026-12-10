package model

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/ui"
)

// selectorTypes are the scripted search's result types: Local's and
// Spotify's several, Radio's one.
var selectorTypes = map[string][]string{
	catalog.Local:   {"Artists", "Albums", "Tracks"},
	catalog.Spotify: {"Artists", "Albums", "Tracks", "Playlists"},
	catalog.Radio:   {"Stations"},
}

// beyondRow is a tab's row that searches outside the catalog.
func beyondRow(title string) library.Entry {
	return library.Entry{ID: "beyond:" + title, Title: title, Section: "Beyond your library", Open: library.Menu(title)}
}

// newSelectorSearch is a search of Local, Spotify and Radio with result
// types, whose rows rows returns for each query, and the queries it loaded.
func newSelectorSearch(t *testing.T, rows func(q string) tabRows) (Model, *[]string) {
	t.Helper()
	loads := &[]string{}
	sources := []string{catalog.Local, catalog.Spotify, catalog.Radio}
	search := catalogSearch{fakeSearch{loads: loads, sources: sources, types: selectorTypes, results: func(q string) []library.Entry {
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
	return newLibraryModel(library.Menu("Music", library.Entry{Title: "Search", Open: search})), loads
}

// selectorRows: Local has artists and albums but no tracks; Spotify artists
// and its live search; Radio a station and the directory search.
func selectorRows(string) tabRows {
	return tabRows{
		catalog.Local:   {result("Berg", "Artists"), result("Bolero", "Albums"), result("Boléro II", "Albums")},
		catalog.Spotify: {result("Bach", "Artists"), beyondRow("Search Spotify")},
		catalog.Radio:   {result("BBC", "Stations"), beyondRow("Search the radio directory")},
	}
}

// pressSeq decodes a terminal's bytes as the pinned Bubble Tea does and
// sends the key through Update, as a real terminal session would.
func pressSeq(t *testing.T, m Model, seq string) Model {
	t.Helper()
	var d uv.EventDecoder
	n, ev := d.Decode([]byte(seq))
	key, ok := ev.(uv.KeyPressEvent)
	if !ok || n != len(seq) {
		t.Fatalf("%q decodes to %T (%d of %d bytes), want one key press", seq, ev, n, len(seq))
	}
	updated, cmd := m.Update(tea.KeyPressMsg(key))
	return libRun(t, updated.(Model), cmd)
}

// The keys arrive as terminals send them: xterm's CSI 1;2 A B C D and
// rxvt's CSI a b c d choose the source (Shift+Up/Down) and the type
// (Shift+Left/Right). Plain arrows still move the text cursor or the
// results, and Ctrl/Alt+arrows choose nothing.
func TestSearchSelectorsFromTerminalSequences(t *testing.T) {
	for _, term := range []struct{ name, up, down, left, right string }{
		{"xterm", "\x1b[1;2A", "\x1b[1;2B", "\x1b[1;2D", "\x1b[1;2C"},
		{"rxvt", "\x1b[a", "\x1b[b", "\x1b[d", "\x1b[c"},
	} {
		t.Run(term.name, func(t *testing.T) {
			m, _ := newSelectorSearch(t, selectorRows)
			m = libEnter(t, m, "Search")
			m = typeText(t, m, "b")
			if m.lib.searchTab != catalog.Local {
				t.Fatalf("first tab %q, want Local", m.lib.searchTab)
			}
			m = pressSeq(t, m, term.down)
			if m.lib.searchTab != catalog.Spotify {
				t.Errorf("%s Shift+Down shows %q, want Spotify", term.name, m.lib.searchTab)
			}
			m = pressSeq(t, m, term.up)
			if m.lib.searchTab != catalog.Local {
				t.Errorf("%s Shift+Up shows %q, want Local", term.name, m.lib.searchTab)
			}
			m = pressSeq(t, m, term.right)
			if m.lib.searchType != "Artists" {
				t.Errorf("%s Shift+Right type %q, want Artists", term.name, m.lib.searchType)
			}
			m = pressSeq(t, m, term.left)
			if m.lib.searchType != "" {
				t.Errorf("%s Shift+Left type %q, want All", term.name, m.lib.searchType)
			}
			if sl, _ := m.libSearchLevel(); sl.Query() != "b" || !m.lib.searchInput {
				t.Errorf("after the selectors: query %q (input %v), want b still edited", sl.Query(), m.lib.searchInput)
			}
		})
	}

	m, _ := newSelectorSearch(t, selectorRows)
	m = libEnter(t, m, "Search")
	m = typeText(t, m, "be")
	m = pressSeq(t, m, "\x1b[D") // Left: the text cursor
	m = typeText(t, m, "x")
	if sl, _ := m.libSearchLevel(); sl.Query() != "bxe" {
		t.Errorf("Left then x = %q, want bxe", sl.Query())
	}
	for _, seq := range []string{"\x1b[1;5D", "\x1b[1;5C", "\x1b[1;3D", "\x1b[1;3C", "\x1b[1;5A", "\x1b[1;3B"} {
		m = pressSeq(t, m, seq)
		if sl, _ := m.libSearchLevel(); m.lib.searchTab != catalog.Local || m.lib.searchType != "" || sl.Query() != "bxe" {
			t.Errorf("%q chose %q/%q or edited %q", seq, m.lib.searchTab, m.lib.searchType, sl.Query())
		}
	}
	m = pressSeq(t, m, "\x17") // Ctrl+W deletes the word before the cursor
	if sl, _ := m.libSearchLevel(); sl.Query() != "e" {
		t.Errorf("Ctrl+W = %q, want e", sl.Query())
	}
	m = typeText(t, m, "b")
	m = pressSeq(t, m, "\x1b[B") // Down: into the results
	if m.lib.searchInput {
		t.Fatal("Down left the query focused")
	}
	m = pressSeq(t, m, "\x1b[B")
	if f := m.libTop(); f.entries[f.cursor].Title != "Bolero" {
		t.Errorf("Down in the results is on %q, want Bolero", f.entries[f.cursor].Title)
	}
	m = pressSeq(t, m, "\x1b[A")
	if f := m.libTop(); f.entries[f.cursor].Title != "Berg" {
		t.Errorf("Up in the results is on %q, want Berg", f.entries[f.cursor].Title)
	}
}

// Shift+Up and Shift+Down step through the sources, wrapping at both
// ends, a source with nothing to show included; the query, its text
// cursor and the focus stay, and a new source starts at All types.
func TestSearchSourceSelector(t *testing.T) {
	m, loads := newSelectorSearch(t, func(q string) tabRows {
		rows := selectorRows(q)
		if q == "bq" { // Spotify has nothing, not even its live search
			delete(rows, catalog.Spotify)
		}
		return rows
	})
	m = libEnter(t, m, "Search")
	m = typeText(t, m, "b")
	m = libPress(t, m, "shift+right") // Local: Artists
	m = libPress(t, m, "left")
	cursor := m.textInput.cursor
	before := len(*loads)
	m = libPress(t, m, "shift+up") // wraps from the first to the last
	if m.lib.searchTab != catalog.Radio || m.lib.searchType != "" {
		t.Errorf("Shift+Up from Local shows %q/%q, want Radio, All types", m.lib.searchTab, m.lib.searchType)
	}
	if sl, _ := m.libSearchLevel(); sl.Query() != "b" || !m.lib.searchInput || m.textInput.cursor != cursor {
		t.Errorf("query %q (input %v, cursor %d), want b, focused, cursor %d", sl.Query(), m.lib.searchInput, m.textInput.cursor, cursor)
	}
	m = libPress(t, m, "shift+down") // wraps from the last to the first
	if m.lib.searchTab != catalog.Local {
		t.Errorf("Shift+Down from Radio shows %q, want Local", m.lib.searchTab)
	}
	if len(*loads) != before {
		t.Errorf("the selectors loaded %v", (*loads)[before:])
	}

	// From the results the focus stays in the results.
	m = libPress(t, m, "end")
	m = typeText(t, m, "q")
	m = libPress(t, m, "enter")
	m = libPress(t, m, "shift+down") // Spotify has nothing, and is still reachable
	if m.lib.searchTab != catalog.Spotify || m.lib.searchInput {
		t.Errorf("Shift+Down from Local shows %q (input %v), want Spotify, results focused", m.lib.searchTab, m.lib.searchInput)
	}
	if got := libRowTitles(m); !slices.Equal(got, []string{"No matches in your library"}) {
		t.Errorf("Spotify rows %v", got)
	}
	if tabs := strings.Join(libSearchSelectorLines(m), "\n"); !strings.Contains(tabs, "Spotify") {
		t.Errorf("selector %q hides Spotify, want it shown, dim", tabs)
	}
}

// Shift+Left and Shift+Right step through the shown source's types, All
// first, wrapping and skipping a type with no results. A type shows its
// own rows and the rows that search beyond the catalog; the row under the
// cursor stays when it is of the new type. A type with no match is a step
// like any other (#325, owner 2026-12-08). A source with a single type has
// no type selector, and the keys change nothing there.
func TestSearchTypeSelector(t *testing.T) {
	m, loads := newSelectorSearch(t, selectorRows)
	m = libEnter(t, m, "Search")
	m = typeText(t, m, "b")
	m = libPress(t, m, "enter")
	libSelect(t, &m, "Bolero")
	before := len(*loads)
	m = libPress(t, m, "shift+left") // wraps from All to the last type: Tracks, which has no match
	if m.lib.searchType != "Tracks" || !slices.Equal(libRowTitles(m), []string{"No tracks match in your library"}) {
		t.Fatalf("Shift+Left from All: type %q rows %v, want Tracks and its no-match row", m.lib.searchType, libRowTitles(m))
	}
	m = libPress(t, m, "shift+right") // Tracks wraps to All
	libSelect(t, &m, "Bolero")
	m = libPress(t, m, "shift+left")
	m = libPress(t, m, "shift+left") // All, Tracks, then Albums
	if m.lib.searchType != "Albums" || m.lib.searchInput {
		t.Fatalf("Shift+Left from All: type %q (input %v), want Albums, results focused", m.lib.searchType, m.lib.searchInput)
	}
	if got := libRowTitles(m); !slices.Equal(got, []string{"Bolero", "Boléro II"}) {
		t.Errorf("Albums rows %v", got)
	}
	if f := m.libTop(); f.entries[f.cursor].Title != "Bolero" {
		t.Errorf("cursor on %q, want Bolero still", f.entries[f.cursor].Title)
	}
	m = libPress(t, m, "shift+right") // Tracks
	m = libPress(t, m, "shift+right") // wraps to All
	if m.lib.searchType != "" || len(libRowTitles(m)) != 3 {
		t.Errorf("Shift+Right twice from Albums: type %q rows %v, want All", m.lib.searchType, libRowTitles(m))
	}
	m = libPress(t, m, "shift+right")
	if m.lib.searchType != "Artists" || !slices.Equal(libRowTitles(m), []string{"Berg"}) {
		t.Errorf("Shift+Right from All: type %q rows %v, want Artists: Berg", m.lib.searchType, libRowTitles(m))
	}
	if f := m.libTop(); f.cursor != 0 {
		t.Errorf("cursor %d, want the top: Bolero is no artist", f.cursor)
	}
	lines := strings.Join(libSearchSelectorLines(m), "\n")
	for _, want := range []string{"All", "[Artists]", "Albums", "Tracks"} {
		if !strings.Contains(lines, want) {
			t.Errorf("type selector %q lacks %q", lines, want)
		}
	}
	if strings.Contains(lines, "Playlists") || strings.Contains(lines, "Stations") {
		t.Errorf("type selector %q offers a type Local does not have", lines)
	}

	// Spotify: its live search stays under a type.
	m = libPress(t, m, "shift+down")
	m = libPress(t, m, "shift+right")
	if m.lib.searchType != "Artists" || !slices.Equal(libRowTitles(m), []string{"Bach", "Search Spotify"}) {
		t.Errorf("Spotify Artists: type %q rows %v, want Bach and the live search", m.lib.searchType, libRowTitles(m))
	}

	// Radio has stations alone: no type selector, and the keys do nothing.
	m = libPress(t, m, "shift+down")
	for _, key := range []string{"shift+left", "shift+right"} {
		m = libPress(t, m, key)
		if m.lib.searchType != "" || len(libRowTitles(m)) != 2 {
			t.Errorf("%s on Radio: type %q rows %v", key, m.lib.searchType, libRowTitles(m))
		}
	}
	if lines := strings.Join(libSearchSelectorLines(m), "\n"); strings.Contains(lines, "All") || strings.Contains(lines, "Stations") {
		t.Errorf("Radio shows a type selector: %q", lines)
	}
	if len(*loads) != before {
		t.Errorf("the selectors loaded %v", (*loads)[before:])
	}

	// A new query keeps the type; one with none of it says so.
	m, _ = newSelectorSearch(t, func(q string) tabRows {
		if q == "bx" {
			return tabRows{catalog.Local: {result("Bx", "Artists")}}
		}
		return selectorRows(q)
	})
	m = libEnter(t, m, "Search")
	m = typeText(t, m, "b")
	m = libPress(t, m, "shift+left")
	m = libPress(t, m, "shift+left") // Tracks, then Albums
	m = typeText(t, m, "x")
	if got := libRowTitles(m); m.lib.searchType != "Albums" || len(got) != 1 || !strings.Contains(got[0], "No albums") {
		t.Errorf("Albums for bx: type %q rows %v, want a no-albums row", m.lib.searchType, got)
	}
}

// The selectors fit the panel: a row each, at any width (#325), and the
// shown option alone between arrows when the row is too narrow. The list
// gives up a row for each selector row.
func TestSearchSelectorLayout(t *testing.T) {
	m, _ := newSelectorSearch(t, selectorRows)
	m = libEnter(t, m, "Search")
	m = typeText(t, m, "b")
	for _, c := range []struct {
		width int
		lines int
		want  []string
	}{
		{120, 2, []string{"[Local]", "Spotify", "Radio", "[All]", "Artists", "Albums", "Tracks"}},
		{50, 2, []string{"[Local]", "Spotify", "Radio", "[All]", "Artists", "Albums", "Tracks"}},
		{24, 2, []string{"◂ Local ▸", "◂ All ▸"}},
	} {
		restore := ui.WithPanelWidth(c.width)
		lines := libSearchSelectorLines(m)
		joined := strings.Join(lines, "\n")
		if len(lines) != c.lines {
			t.Errorf("width %d: %d selector lines %q, want %d", c.width, len(lines), joined, c.lines)
		}
		for _, w := range c.want {
			if !strings.Contains(joined, w) {
				t.Errorf("width %d: selectors %q lack %q", c.width, joined, w)
			}
		}
		for _, l := range lines {
			if w := lipgloss.Width(l); w > c.width {
				t.Errorf("width %d: selector line %q is %d wide", c.width, l, w)
			}
		}
		body := ansi.Strip(m.renderLibraryBody())
		for _, l := range lines {
			if !strings.Contains(body, l) {
				t.Errorf("width %d: body lacks the selector row %q", c.width, l)
			}
		}
		restore()
	}
}

// The empty query says nothing of what is searched, nor any syntax: the
// chosen source says where (#325). The key bar names the selectors where
// they are, and only there.
func TestSearchContextualHints(t *testing.T) {
	m, _ := newSelectorSearch(t, selectorRows)
	m = libEnter(t, m, "Search")
	body := m.renderLibraryBody()
	if strings.Contains(body, "Local, Spotify and Radio") || strings.Contains(body, "Type to search") {
		t.Errorf("empty search body %q, want no sentence naming the sources", body)
	}
	for _, crib := range []string{"source:", "type:", "artist:", "album:", "genre:", "\"exact phrase\""} {
		if strings.Contains(body, crib) {
			t.Errorf("empty search body teaches %q: %q", crib, body)
		}
	}
	bar := strings.Join(m.libKeyBarLines(200), " ")
	if !strings.Contains(bar, "Shift ↑ ↓") || !strings.Contains(bar, "Source") || !strings.Contains(bar, "Shift ← →") || !strings.Contains(bar, "Type") {
		t.Errorf("query bar %q, want Source and Type", bar)
	}
	m = typeText(t, m, "b")
	m = libPress(t, m, "shift+up") // Radio: no types
	bar = strings.Join(m.libKeyBarLines(200), " ")
	if !strings.Contains(bar, "Source") || strings.Contains(bar, "Type") {
		t.Errorf("Radio bar %q, want Source alone", bar)
	}

	single, _ := newSearchModel(t)
	single = libEnter(t, single, "Search")
	single = typeText(t, single, "x")
	if bar := strings.Join(single.libKeyBarLines(200), " "); strings.Contains(bar, "Source") || strings.Contains(bar, "Type") {
		t.Errorf("single-source bar %q names a selector", bar)
	}
}

// source: and type: are retired from the search input (#325): typed, they
// stay in the query as typed, choose nothing, and the status line says the
// search ignores them and which selector chooses instead. A phrase's text,
// field terms and the rest of the query are untouched.
func TestSearchRetiredOperatorsChooseNothing(t *testing.T) {
	m, loads := newSelectorSearch(t, selectorRows)
	m = libEnter(t, m, "Search")
	m = typeText(t, m, "artist:bo source:radio ")
	if sl, _ := m.libSearchLevel(); sl.Query() != "artist:bo source:radio " || m.lib.searchTab != catalog.Local {
		t.Errorf("after source:radio: query %q in %q, want it as typed, in Local", sl.Query(), m.lib.searchTab)
	}
	if st := m.status.text; !strings.Contains(st, "ignores source:radio") || !strings.Contains(st, "Shift ↑ ↓") {
		t.Errorf("status %q, want source:radio ignored and the source keys named", st)
	}
	if got := (*loads)[len(*loads)-1]; got != "artist:bo source:radio " {
		t.Errorf("last load %q, want the query as typed", got)
	}

	m = typeText(t, m, "type:albums")
	m = libPress(t, m, "enter")
	if sl, _ := m.libSearchLevel(); sl.Query() != "artist:bo source:radio type:albums" {
		t.Errorf("after Enter: query %q, want it as typed", sl.Query())
	}
	if m.lib.searchTab != catalog.Local || m.lib.searchType != "" || m.lib.searchInput {
		t.Errorf("after Enter: %q/%q (input %v), want Local at All, results focused", m.lib.searchTab, m.lib.searchType, m.lib.searchInput)
	}
	if st := m.status.text; !strings.Contains(st, "ignores type:albums") || !strings.Contains(st, "Shift ← →") {
		t.Errorf("status %q, want type:albums ignored and the type keys named", st)
	}

	// In a phrase it is text: nothing to say.
	m.status.text = ""
	m = libPress(t, m, "/")
	m = libPress(t, m, "ctrl+u")
	m = typeText(t, m, "\"source:local\" b")
	if m.status.text != "" {
		t.Errorf("a phrase's source:local: status %q, want none", m.status.text)
	}
}

// A source with no match for the current query is still a step away: the
// next query may want it, and source: no longer chooses it.
func TestSearchSourceWithoutMatchesStaysReachable(t *testing.T) {
	m, loads := newSelectorSearch(t, func(q string) tabRows {
		return tabRows{catalog.Local: {result("Berg", "Artists")}}
	})
	m = libEnter(t, m, "Search")
	m = typeText(t, m, "b")
	before := len(*loads)
	m = libPress(t, m, "shift+down")
	if m.lib.searchTab != catalog.Spotify {
		t.Errorf("Shift+Down from Local shows %q, want Spotify, though it has no match", m.lib.searchTab)
	}
	m = libPress(t, m, "shift+down")
	if m.lib.searchTab != catalog.Radio {
		t.Errorf("Shift+Down shows %q, want Radio", m.lib.searchTab)
	}
	if got := libRowTitles(m); !slices.Equal(got, []string{"No matches in your library"}) {
		t.Errorf("Radio rows %v, want its no-match row", got)
	}
	if len(*loads) != before {
		t.Errorf("the selectors loaded %v", (*loads)[before:])
	}
	m = typeText(t, m, "b")
	if m.lib.searchTab != catalog.Radio {
		t.Errorf("the next query shows %q, want Radio kept", m.lib.searchTab)
	}
}

// Outside search, Shift+arrows stay cliamp's: the queue's reorder and far
// seek pass through, and an overlay over search keeps its keys.
func TestSearchSelectorsLeaveGlobalKeys(t *testing.T) {
	m, _ := newSelectorSearch(t, selectorRows)
	m = libEnter(t, m, "Search")
	m = typeText(t, m, "b")
	m = libPress(t, m, "enter")
	m.lib.visible = false // the queue has the screen
	for _, key := range []string{"shift+up", "shift+down", "shift+left", "shift+right"} {
		c := libClone(m)
		if _, handled := c.handleLibraryKey(libKey(key)); handled {
			t.Errorf("%s in the queue is the library's, want cliamp's", key)
		}
	}
	m.lib.visible = true
	m.keymap.visible = true // ?'s keymap over search
	m = libPress(t, m, "shift+down")
	if m.lib.searchTab != catalog.Local {
		t.Errorf("Shift+Down under the keymap chose %q", m.lib.searchTab)
	}
}

// A type chosen before the session's first rows arrive is kept when they
// choose the tab, if that tab has the type; otherwise the tab starts at All.
func TestSearchTypeChosenBeforeFirstLoad(t *testing.T) {
	for _, c := range []struct {
		name     string
		rows     func(string) tabRows
		wantTab  string
		wantType string
	}{
		{"same tab", selectorRows, catalog.Local, "Artists"},
		{"other tab", func(string) tabRows {
			return tabRows{catalog.Radio: {result("BBC", "Stations")}}
		}, catalog.Radio, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			m, _ := newSelectorSearch(t, c.rows)
			m = libEnter(t, m, "Search")
			updated, pending := m.Update(libKey("b")) // the query's pause not yet over
			m = libPress(t, updated.(Model), "shift+right")
			if m.lib.searchType != "Artists" {
				t.Fatalf("Shift+Right before the first rows: type %q, want Artists", m.lib.searchType)
			}
			m = libRun(t, m, pending)
			if m.lib.searchTab != c.wantTab || m.lib.searchType != c.wantType {
				t.Errorf("after the first rows: %q/%q, want %q/%q", m.lib.searchTab, m.lib.searchType, c.wantTab, c.wantType)
			}
			if c.wantType == "Artists" && !slices.Equal(libRowTitles(m), []string{"Berg"}) {
				t.Errorf("rows %v, want Local's artists", libRowTitles(m))
			}
		})
	}
}

// The search body teaches no keys in any hint mode: the selector keys are
// the key bar's and the keymap's alone.
func TestSearchBodyTeachesNoKeys(t *testing.T) {
	for _, mode := range []keyHintMode{keyHintsFull, keyHintsMinimal, keyHintsOff} {
		m, _ := newSelectorSearch(t, selectorRows)
		m.keyHints = mode
		m = libEnter(t, m, "Search")
		for _, body := range []string{m.renderLibraryBody(), func() string { m = typeText(t, m, "b"); return m.renderLibraryBody() }()} {
			for _, key := range []string{"Shift", "↑", "←", "Ctrl"} {
				if strings.Contains(body, key) {
					t.Errorf("hint mode %d: search body names %q: %q", mode, key, body)
				}
			}
		}
	}
}
