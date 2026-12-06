package model

// ddsonic: S sorts the radio lists (#297). A list opts in by implementing
// library.SortableLevel. S reorders the rows its last load returned, so it
// asks nothing and plays nothing, and the highlighted row stays highlighted:
// rows are told apart by where they came in the load, so two stations of
// one name stay two. The order lasts as long as the list is on the stack: a
// reload (a retry, a reread) lands in it, Back and Enter on another row
// starts the next list in its opening order. Nothing is saved.

import (
	"slices"

	"github.com/bjarneo/cliamp/library"
)

// libSortKey is S in a list it sorts.
var libSortKey = libKeyHelp{[]string{"S"}, "S", "Sort"}

// libOpeningSort is the order a frame for level opens in.
func libOpeningSort(level library.Level) library.Sort {
	if sl, ok := level.(library.SortableLevel); ok {
		return library.OpeningSort(sl)
	}
	return library.SortAZ
}

// setLoaded sets the rows a load returned: in a sortable level, in the
// frame's order, else as they came.
func (f *libFrame) setLoaded(entries []library.Entry) {
	if _, ok := f.level.(library.SortableLevel); !ok {
		f.loaded, f.order = nil, nil
		f.setEntries(entries)
		return
	}
	f.loaded = entries
	f.applySort()
}

// applySort shows the loaded rows in the frame's order.
func (f *libFrame) applySort() {
	f.order = library.LevelOrder(f.level.(library.SortableLevel), f.loaded, f.sort)
	rows := make([]library.Entry, len(f.order))
	for i, j := range f.order {
		rows[i] = f.loaded[j]
	}
	f.setEntries(rows)
}

// libSortable reports whether S sorts the top list now: a sortable level
// in the library view, loaded without error, with two rows S moves (two
// stations, in Favorites). While
// it loads, fails or signs in, S is neither shown nor acted on.
func (m *Model) libSortable() (library.SortableLevel, bool) {
	if !m.lib.visible {
		return nil, false
	}
	if _, searching := m.libSearchLevel(); searching {
		return nil, false
	}
	f := m.libTop()
	sl, ok := f.level.(library.SortableLevel)
	if !ok || f.loading() || f.err != nil || library.SortedRows(sl, f.loaded) < 2 || m.libSigningInHere(f) {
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

// libSort moves the top list to its next order, keeping the cursor on the
// row it was on.
func (m *Model) libSort() {
	if _, ok := m.libSortable(); !ok {
		return
	}
	f := m.libTop()
	at := -1
	if f.cursor >= 0 && f.cursor < len(f.order) {
		at = f.order[f.cursor]
	}
	f.sort = library.NextSort(f.sort)
	f.applySort()
	if i := slices.Index(f.order, at); i >= 0 {
		f.cursor = i
	}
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
