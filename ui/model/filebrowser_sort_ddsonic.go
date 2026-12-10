package model

// ddsonic: Local → Folders (the file browser) lists A–Z, and S turns it
// Z–A and back (Omakase V §11), in the library's name order: case and
// accents folded, leading punctuation dropped, Latin names first both ways,
// ties by path (library.SortedOrder). .. stays first and folders before
// files. There is no modification-time order: ddsonic plays music, it
// does not manage files. The order lasts while the browser is open, into
// other folders; it opens A–Z again, and nothing is saved.

import (
	"strings"

	"github.com/bjarneo/cliamp/library"
)

// fbSortOrder is the browser's order: A–Z, or Z–A once S turned it.
func (m *Model) fbSortOrder() library.Sort {
	if m.fileBrowser.za {
		return library.SortZA
	}
	return library.SortAZ
}

// fbSortName is the header's name for the order.
func (m *Model) fbSortName() string {
	if m.fileBrowser.za {
		return "Z–A"
	}
	return "A–Z"
}

// fbSortEntries puts the listing after .. in the browser's order, folders
// first, then files.
func (m *Model) fbSortEntries() {
	entries := m.fileBrowser.entries
	from := 0
	if len(entries) > 0 && entries[0].isParent {
		from = 1
	}
	rows := entries[from:]
	keyed := make([]library.Entry, len(rows))
	for i, e := range rows {
		section := "files"
		if e.isDir {
			section = "folders"
		}
		// The name without the listing's folder mark (/, @, ?).
		name := e.name
		if e.isDir {
			name = strings.TrimRight(name, "/@?")
		}
		keyed[i] = library.Entry{ID: e.path, Title: name, Section: section}
	}
	order := library.SortedOrder(keyed, m.fbSortOrder())
	sorted := make([]fbEntry, len(rows))
	for i, j := range order {
		sorted[i] = rows[j]
	}
	copy(rows, sorted)
}

// fbToggleSort is S: the other order, shown from its top. The selection
// stays; a filter keeps its matches, best first, as before.
func (m *Model) fbToggleSort() {
	m.fileBrowser.za = !m.fileBrowser.za
	m.fbSortEntries()
	if m.fileBrowser.search != "" {
		m.fbUpdateFilter()
	}
	m.fileBrowser.cursor, m.fileBrowser.scroll = 0, 0
}
