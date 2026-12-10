package model

// ddsonic: S sorts the radio lists (#297), the catalog Albums, Artists
// and Local Genres lists (#301), and the Favorite tracks of Local and
// Spotify (§11). A list opts in by implementing
// library.SortableLevel. S reorders the rows its last load returned, so it
// asks nothing and plays nothing, and each new order shows from its top,
// its first row highlighted. Rows are told apart by where they came in the
// load, so two stations of one name stay two, and a reload keeps the
// highlighted row (keepID). The order lasts as long as the list is on the stack: a
// reload (a retry, a reread) lands in it, Back and Enter on another row
// starts the next list in its opening order. Nothing is saved. An Albums
// list opens in Albums' default order, the one order Settings saves
// (library_settings_sorting_ddsonic.go).

import (
	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/library"
)

// libSortKey is S in a list it sorts.
var libSortKey = libKeyHelp{[]string{"S"}, "S", "Sort"}

// libOpeningSort is the order a frame for level opens in: an Albums list's
// in Albums' default order (Settings → Sorting → Albums), any other in its
// own. ddsonic: Homeward §16.
func (m *Model) libOpeningSort(level library.Level) library.Sort {
	if sl, ok := level.(library.SortableLevel); ok {
		return library.DefaultSort(sl, m.lib.albumSort.sort)
	}
	return library.SortAZ
}

// setLoaded sets the rows a load returned: in a sortable level, in the
// frame's order, else as they came.
func (f *libFrame) setLoaded(entries []library.Entry) {
	if _, ok := f.libPaged(); ok { // read in the frame's order (library_paging.go)
		f.loaded, f.order = entries, nil
		f.setEntries(entries)
		return
	}
	sl, ok := f.level.(library.SortableLevel)
	if !ok {
		f.loaded, f.order = nil, nil
		f.setEntries(entries)
		return
	}
	// An order the rows give nothing to sort by gives way to the next
	// they do: Favorites with no known time open A–Z (§11).
	// The first rows show in the order the list opened in where they offer
	// it, else in its own opening order; later loads keep the order shown,
	// so a sync never reshuffles an open list (Homeward §16).
	if f.fresh {
		f.loaded, f.sort, f.fresh = entries, library.FirstLoadedSort(sl, f.sort, entries), false
	} else {
		f.loaded, f.sort = entries, library.LoadedSort(sl, f.sort, entries)
	}
	f.applySort()
}

// applySort shows the loaded rows in the frame's order.
func (f *libFrame) applySort() {
	var rows []library.Entry
	f.order, rows = library.Arrange(f.level.(library.SortableLevel), f.loaded, f.sort)
	f.setEntries(rows)
}

// libSortable reports whether S sorts the top list now: a sortable level
// with another order to offer, in the library view, loaded without error,
// with two rows to order. While it loads, fails or signs in, S is neither
// shown nor acted on; a list of one order (Trending, Popular) names it in
// the header and never offers S.
func (m *Model) libSortable() (library.SortableLevel, bool) {
	if !m.lib.visible {
		return nil, false
	}
	if _, searching := m.libSearchLevel(); searching {
		return nil, false
	}
	f := m.libTop()
	sl, ok := f.level.(library.SortableLevel)
	if !ok || len(sl.Sorts()) < 2 || f.loading() || f.err != nil || len(f.loaded) < 2 || m.libSigningInHere(f) {
		return nil, false
	}
	return sl, true
}

// libSortKeys is S's row in the key bar, where S sorts.
func (m *Model) libSortKeys() []libKeyHelp {
	if _, ok := m.libSortable(); ok {
		return []libKeyHelp{libSortKey}
	}
	return nil
}

// libSort moves the top list to its next order and shows it from its top:
// the first row highlighted, the view scrolled to it. A user's re-sort is a
// fresh look at the list; a reload that lands keeps the highlight
// instead (setLoaded, keepID). A paged list, which holds only the rows
// looked at, is read again from its first page in the new order; the
// command is that read, nil for any other list. Nothing plays.
func (m *Model) libSort() tea.Cmd {
	if _, ok := m.libSortable(); !ok {
		return nil
	}
	f := m.libTop()
	f.sort = library.NextLoadedSort(f.level.(library.SortableLevel), f.sort, f.loaded)
	f.cursor, f.scroll = 0, 0
	if _, ok := f.libPaged(); ok {
		return m.libraryLoad()
	}
	f.applySort()
	return nil
}

// libSortName is the header's name for the top list's order, "" for a list
// S does not sort.
func (m *Model) libSortName() string {
	f := m.libTop()
	if sl, ok := f.level.(library.SortableLevel); ok {
		return library.SortName(sl, f.sort)
	}
	return ""
}
