package model

// ddsonic (#329): the contextual inline filter. / in a list opens a line
// above its rows, and what is typed narrows the list at once to the rows
// whose name holds it, case and accents folded. The list stays the list:
// its order, its sort (S), its rows' identity, and what Enter does on a
// row are the same as without the filter. Up and Down move among the
// matches while the line has the keyboard; Enter opens or plays the
// highlighted row as from the whole list, an album or playlist playing
// whole; Esc clears the filter and shows the whole list again, the
// highlighted row still highlighted. The filter is the list's own: Back
// from a row it opened finds it as it was, and leaving the list drops it.
// / in a navigation menu still opens Search.
//
// A list the library holds whole is narrowed in memory. A list of the
// persistent radio directory, read a page at a time, asks the directory
// for its matches (library.NarrowableLevel), so the filter covers the
// whole list and the count is the directory's. Nothing is asked of a
// provider: a list's rows are those its own load read.

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/ui"
)

// libFilterField names the filter's line for the shared text editor.
const libFilterField = "lib-filter"

// libFilter is a list's inline filter.
type libFilter struct {
	// on is set while the filter's line shows; text is what it holds.
	on   bool
	text string
	// input is set while the line has the keyboard.
	input bool
	// gen is a paged list's text still settling (its pause, libFilterTickMsg),
	// 0 when none is; until it settles and its matches land the rows shown
	// are an older text's, which Enter does not act on (r2).
	gen uint64
}

// libFilterPending reports whether f is a paged list whose rows are not
// yet the matches of its filter's text: the pause before the query, or
// the query in flight.
func (f *libFrame) libFilterPending() bool {
	if _, ok := f.level.(library.NarrowableLevel); !ok || !f.filter.on {
		return false
	}
	return f.filter.gen != 0 || f.loading()
}

// libFilterKey is / where it filters.
var libFilterKey = libKeyHelp{[]string{"/"}, "/", "Filter"}

// libFilterInputKeys are the filter line's own keys; it takes every other
// key as text.
var libFilterInputKeys = []libKeyHelp{
	{[]string{"up", "down"}, "↑ ↓", "Move"},
	{[]string{"enter"}, "Enter", "Open"},
	{[]string{"esc"}, "Esc", "Clear filter"},
	{[]string{"tab"}, "Tab", "List keys"},
}

// libFilterClearKey is Esc in a filtered list without the keyboard.
var libFilterClearKey = libKeyHelp{[]string{"esc"}, "Esc", "Clear filter"}

// libFilterable reports whether / filters the top list: a list, not a
// navigation menu or Search, loaded without error and not signing in.
func (m *Model) libFilterable() bool {
	if !m.libraryEnabled() || !m.lib.visible {
		return false
	}
	if _, searching := m.libSearchLevel(); searching {
		return false
	}
	f := m.libTop()
	if library.IsMenu(f.level) || f.err != nil || m.libSigningInHere(f) {
		return false
	}
	_, pending := m.libPending(f)
	return !pending
}

// narrowing reports whether f's filter narrows its rows: it holds text.
func (f *libFrame) narrowing() bool {
	return f.filter.on && strings.TrimSpace(f.filter.text) != ""
}

// narrow is the rows of f.all the filter keeps, and their track numbers,
// setting f.shown; with nothing to narrow by, all of them.
func (f *libFrame) narrow() ([]library.Entry, []int) {
	f.shown = nil
	if _, paged := f.level.(library.NarrowableLevel); paged || !f.narrowing() { // a paged list's directory narrows it
		return f.all, f.allNumbers
	}
	if len(f.folded) != len(f.all) { // folded once per load, not per key
		f.folded = make([]string, len(f.all))
		for i, e := range f.all {
			f.folded[i] = catalog.Fold(libFilterName(e))
		}
	}
	needle := catalog.Fold(f.filter.text)
	shown := []int{}
	for i, name := range f.folded {
		if strings.Contains(name, needle) {
			shown = append(shown, i)
		}
	}
	entries := make([]library.Entry, len(shown))
	numbers := make([]int, len(shown))
	for i, k := range shown {
		entries[i], numbers[i] = f.all[k], f.allNumbers[k]
	}
	f.shown = shown
	return entries, numbers
}

// foldContains reports whether name, case and accents folded, holds
// needle, itself folded (catalog.Fold): the one match of every contextual
// filter, contiguous and unranked (owner decision 7586331292).
func foldContains(name, needle string) bool {
	return strings.Contains(catalog.Fold(name), needle)
}

// libFilterName is the name the filter matches: the name the row shows.
func libFilterName(e library.Entry) string {
	if libIsTrackRow(e) {
		return library.CleanText(trackViewName(*e.Track))
	}
	return library.CleanText(e.Title)
}

// allIndex is the row of f.all that row i of f.entries is.
func (f *libFrame) allIndex(i int) int {
	if f.shown == nil || i < 0 || i >= len(f.shown) {
		return i
	}
	return f.shown[i]
}

// libOpenFilter opens the top list's filter, or gives its line the
// keyboard again.
func (m *Model) libOpenFilter() {
	f := m.libTop()
	if !f.filter.on {
		f.filter = libFilter{on: true}
	}
	f.filter.input = true
	m.libAdjustScroll()
}

// libSetFilter makes text the filter's and narrows the list to it. The
// highlighted row stays highlighted while it matches; else the first
// match is. A paged list asks its directory for the matches after a
// short pause, as Search does, from the first.
func (m *Model) libSetFilter(text string) tea.Cmd {
	f := m.libTop()
	if nl, ok := f.level.(library.NarrowableLevel); ok {
		f.filter.text = text
		f.level = nl.Narrowed(text)
		// ddsonic (#330): the old text's next page is not the new text's;
		// drop its token and any page of it still in flight.
		f.stopMore()
		f.next = ""
		gen := nextRequest(&m.lib.filterGen)
		f.filter.gen = gen
		return tea.Tick(librarySearchDebounce, func(time.Time) tea.Msg { return libFilterTickMsg{gen: gen} })
	}
	keep := f.allIndex(f.cursor)
	f.filter.text = text
	f.refilter()
	f.cursor, f.scroll = 0, 0
	for i := range f.entries {
		if f.allIndex(i) == keep {
			f.cursor = i
		}
	}
	m.libAdjustScroll()
	return nil
}

// libClearFilter closes the filter and shows the whole list, the row
// highlighted in the filtered list highlighted in it. A paged list is read
// again whole, on until that row (libSeekPages).
func (m *Model) libClearFilter() tea.Cmd {
	f := m.libTop()
	if nl, ok := f.level.(library.NarrowableLevel); ok {
		keep := ""
		if f.cursor >= 0 && f.cursor < len(f.entries) {
			keep = f.entries[f.cursor].ID
		}
		nextRequest(&m.lib.filterGen) // drops a filter still settling
		f.filter = libFilter{}
		f.level = nl.Narrowed("")
		// The whole list is a different list of rows: only the station's
		// identity (keep) finds its row; without it, the top (r3).
		f.cursor, f.scroll = 0, 0
		cmd := m.libraryLoadAt(keep)
		f.keepID = keep
		return cmd
	}
	keep := f.allIndex(f.cursor)
	f.filter = libFilter{}
	f.refilter()
	f.cursor = min(max(keep, 0), max(len(f.entries)-1, 0))
	m.libAdjustScroll()
	return nil
}

// libFilterTickMsg reads a paged list's matches for the filter typed
// before it, unless more typing has superseded it.
type libFilterTickMsg struct{ gen uint64 }

// handleLibFilterTick reads the settled filter's matches from the first.
func (m *Model) handleLibFilterTick(msg libFilterTickMsg) tea.Cmd {
	if msg.gen != m.lib.filterGen || !m.libraryEnabled() {
		return nil
	}
	f := m.libTop()
	if _, ok := f.level.(library.NarrowableLevel); !ok || !f.filter.on || f.filter.gen != msg.gen {
		return nil // the list it was typed in is not in front
	}
	f.filter.gen = 0 // the query runs: libraryLoad marks the frame loading
	f.cursor, f.scroll = 0, 0
	return m.libraryLoad()
}

// libFilterSeekRows is the most rows a paged list reads to find the row to
// highlight once its filter is cleared; a row further down, or gone, leaves
// the list at its top.
const libFilterSeekRows = 10000

// libSeekPages reads the pages of pl after first until the row whose ID is
// seek is loaded, the list ends or libFilterSeekRows are read: one load,
// whose rows the list shows at once. A failing page ends it with the rows
// read so far, whose next page the list reads as usual.
func libSeekPages(ctx context.Context, pl library.PagedLevel, s library.Sort, first libraryLoadedMsg, seek string) tea.Msg {
	msg := first
	found := func() bool {
		return seek == "" || slices.ContainsFunc(msg.entries, func(e library.Entry) bool { return e.ID == seek })
	}
	for msg.err == nil && msg.next != "" && !found() && len(msg.entries) < libFilterSeekRows {
		entries, next, err := pl.LoadPage(ctx, s, msg.next)
		if err != nil {
			break
		}
		msg.entries, msg.next = append(msg.entries, entries...), next
	}
	return msg
}

// handleLibFilterInput takes the keys while the filter's line has the
// keyboard: every printable key is text.
func (m *Model) handleLibFilterInput(msg tea.KeyPressMsg) tea.Cmd {
	f := m.libTop()
	switch msg.String() {
	case "ctrl+c":
		return m.quit()
	case "esc":
		return m.libClearFilter()
	case "tab":
		f.filter.input = false
		return nil
	case "enter":
		// A sole match is never opened by typing: only Enter does, on the
		// row highlighted among the current text's matches. While a paged
		// list's matches are still to come, Enter does nothing, and is not
		// kept for later; the line keeps the keyboard (r2).
		if f.libFilterPending() {
			return nil
		}
		f.filter.input = false
		return m.libraryActivate()
	case "up", "down":
		n := len(f.entries)
		switch {
		case n == 0:
		case msg.String() == "up" && f.hasMore():
			f.cursor = max(f.cursor-1, 0)
		case msg.String() == "up":
			f.cursor = (f.cursor - 1 + n) % n
		case f.hasMore():
			f.cursor = min(f.cursor+1, n-1)
		default:
			f.cursor = (f.cursor + 1) % n
		}
		m.libAdjustScroll()
		return m.libMore()
	}
	text := f.filter.text
	if msg.Code == tea.KeySpace && msg.Text == "" {
		m.insertText(libFilterField, &text, " ")
	} else if !m.editText(libFilterField, &text, msg) {
		return nil
	}
	if text == f.filter.text {
		return nil
	}
	return m.libSetFilter(text)
}

// libFilterLine is the filter's line above the rows, "" without one: the
// text, and how many of the list's rows match.
func (m *Model) libFilterLine() string {
	f := m.libTop()
	if !f.filter.on {
		return ""
	}
	count := m.formatListMatchCount(len(f.entries), len(f.all)) // a list held whole: both live
	if _, ok := f.level.(library.NarrowableLevel); ok {
		// The directory counts the matches where it reads them; a narrowed
		// read does not count the whole list, so no total is shown (r3).
		count = fmt.Sprintf("%d matches", f.libTotal())
	}
	if f.filter.input {
		return m.filterCountHeader(libFilterField, f.filter.text, count)
	}
	return dimStyle.Render(truncate("  / "+f.filter.text, max(ui.PanelWidth-len(count)-2, 1))) + dimStyle.Render("  "+count)
}
