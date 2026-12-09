package model

// ddsonic: a paged directory list's header counts the whole list (#297).

import (
	"regexp"
	"strconv"
	"testing"

	"github.com/bjarneo/cliamp/library"
)

var headerPosition = regexp.MustCompile(`\s(\d+)/(\d+)\b`)

// headerPos is the position/total the header shows, or -1s without one.
func headerPos(t *testing.T, m Model) (pos, total int) {
	t.Helper()
	h := headerOf(m)
	match := headerPosition.FindStringSubmatch(h)
	if match == nil {
		return -1, -1
	}
	pos, _ = strconv.Atoi(match[1])
	total, _ = strconv.Atoi(match[2])
	return pos, total
}

// All Stations' header counts every station of the directory, not the
// rows loaded: as pages load, when S reads it again Z–A, and after the
// directory was replaced under it. The breadcrumb is the one it always
// was; only the total is the list's.
func TestAllStationsHeaderCountsTheWholeDirectory(t *testing.T) {
	dir := &pagedDirectory{n: 1000, size: 100, imported: true}
	m := openAllStations(t, dir)
	if pos, total := headerPos(t, m); pos != 1 || total != 1000 {
		t.Fatalf("opened header %q at %d/%d, want 1/1000", headerOf(m), pos, total)
	}
	for m.libTop().cursor < 120 {
		m = libPress(t, m, "down")
	}
	if f := m.libTop(); len(f.entries) <= 100 {
		t.Fatalf("%d rows loaded, want a second page", len(f.entries))
	}
	if pos, total := headerPos(t, m); pos != 121 || total != 1000 {
		t.Errorf("after a page more, header at %d/%d, want 121/1000", pos, total)
	}
	m = libPress(t, m, "S")
	if pos, total := headerPos(t, m); pos != 1 || total != 1000 {
		t.Errorf("after S, header at %d/%d, want 1/1000", pos, total)
	}

	// Replaced with fewer stations: the next page finds it so, and the
	// list, read again, counts the new directory.
	dir.mu.Lock()
	dir.n, dir.expire = 40, true
	dir.mu.Unlock()
	for range 200 {
		if f := m.libTop(); len(f.entries) == 40 || f.cursor >= len(f.entries)-1 {
			break
		}
		m = libPress(t, m, "down")
	}
	if pos, total := headerPos(t, m); total != 40 || len(m.libTop().entries) != 40 || pos < 1 {
		t.Errorf("after the directory was replaced: %d rows, header %d/%d; want 40 counted", len(m.libTop().entries), pos, total)
	}
}

// A paged list that cannot count its rows (a /pattern/ search, which
// would read the whole directory to know) shows the rows it has.
func TestUncountedPagedListShowsItsLoadedRows(t *testing.T) {
	m := openAllStations(t, &pagedDirectory{n: 250, size: 100, imported: true})
	f := m.libTop()
	f.level = uncountedPaged{f.level.(library.PagedLevel)}
	m = libRun(t, m, m.libraryLoad())
	if pos, total := headerPos(t, m); pos != 1 || total != 100 {
		t.Errorf("header at %d/%d, want 1/100, the rows loaded", pos, total)
	}
}

// uncountedPaged is a PagedLevel and nothing more.
type uncountedPaged struct{ library.PagedLevel }
