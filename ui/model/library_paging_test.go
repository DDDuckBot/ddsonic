package model

// ddsonic: All Stations, the full station directory, paged (#297).

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/bjarneo/cliamp/external/radio"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/playlist"
)

// pagedDirectory is a library.StationDirectory of n stations named
// "Station 000"…, paged by size; the page token is the next index. Every
// station matches any text, best match A–Z. It
// records each call, and whether its context was cancelled by then.
type pagedDirectory struct {
	n, size  int
	imported bool
	// expire makes the next continued page fail with ErrPageExpired.
	expire bool
	// strict fails a continued page whose token is past the query's rows,
	// as a store does with a token from another query.
	strict bool

	mu        sync.Mutex
	calls     []string
	cancelled int
}

func (d *pagedDirectory) Imported(context.Context) (bool, error) { return d.imported, nil }

func (d *pagedDirectory) Stations(ctx context.Context, q library.DirectoryQuery) (library.DirectoryPage, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	after, desc := q.After, q.Order == library.DirectoryByNameDesc
	order := map[library.DirectoryOrder]string{library.DirectoryByName: "az", library.DirectoryByNameDesc: "za",
		library.DirectoryByRelevance: "rel"}[q.Order]
	if q.Text != "" {
		order += "[" + q.Text + "]"
	}
	if q.Contains != "" { // ddsonic: the inline filter (#329)
		order += "{" + q.Contains + "}"
	}
	d.calls = append(d.calls, order+":"+after)
	if err := ctx.Err(); err != nil {
		d.cancelled++
		return library.DirectoryPage{}, err
	}
	if after != "" && d.expire {
		d.expire = false
		return library.DirectoryPage{}, library.ErrPageExpired
	}
	var ks []int // the stations the query selects, in its order
	for i := range d.n {
		k := i
		if desc {
			k = d.n - 1 - i
		}
		if strings.TrimSpace(q.Contains) == "" || strings.Contains(strings.ToLower(fmt.Sprintf("Station %03d", k)), strings.ToLower(q.Contains)) {
			ks = append(ks, k)
		}
	}
	from, _ := strconv.Atoi(cmpOr(after, "0"))
	if d.strict && after != "" && from >= len(ks) {
		return library.DirectoryPage{}, fmt.Errorf("page token %s is not this query's", after)
	}
	to := min(from+d.size, len(ks))
	var page library.DirectoryPage
	for i := from; i < to; i++ {
		k := ks[i]
		name := fmt.Sprintf("Station %03d", k)
		url := fmt.Sprintf("https://%03d.example/live", k)
		page.Stations = append(page.Stations, library.DirectoryStation{ID: strconv.Itoa(k), Track: playlist.Track{
			Path: url, Title: name, Stream: true, Realtime: true,
			ProviderMeta: map[string]string{"radio.name": name, "radio.url": url},
		}})
	}
	if to < len(ks) {
		page.Next = strconv.Itoa(to)
	}
	if after == "" {
		page.Total = len(ks) // as the store: a first page counts the query
	}
	return page, nil
}

func cmpOr(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func (d *pagedDirectory) callLog() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.calls)
}

// openAllStations opens Radio → Browse Stations → All Stations on dir.
func openAllStations(t *testing.T, dir *pagedDirectory) Model {
	t.Helper()
	tags := &sortTags{asked: new(int)}
	m := newLibraryModel(library.Root(library.Sources{Radio: sortRadio{tags: tags, asked: tags.asked}, RadioDirectory: dir}))
	m = resized(t, m, 120, 40)
	for _, title := range []string{"Radio", "Browse Stations", "All Stations"} {
		m = libEnter(t, m, title)
	}
	return m
}

// All Stations loads its first page only, then a page at a time as the
// cursor nears the last row loaded, never the whole directory. It says
// nothing of a limit; the cursor stops at the last row loaded until every
// row is, and only then wraps.
func TestAllStationsPagesAsTheCursorMoves(t *testing.T) {
	dir := &pagedDirectory{n: 1000, size: 100, imported: true}
	m := openAllStations(t, dir)
	f := m.libTop()
	if len(f.entries) != 100 || f.entries[0].Title != "Station 000" {
		t.Fatalf("opened on %d rows from %q, want the first page", len(f.entries), f.entries[0].Title)
	}
	if h := headerOf(m); !strings.Contains(h, "A–Z") {
		t.Errorf("header %q does not name A–Z", h)
	}
	wantInView(t, viewText(m), []string{"Station 000"}, []string{"Limited to"})
	if got := dir.callLog(); !slices.Equal(got, []string{"az:"}) {
		t.Fatalf("opening read %q, want the first page alone", got)
	}
	if m.libStationDetailsKeys() == nil {
		t.Error("a station of All Stations offers no i Details")
	}
	t.Setenv("DDSONIC_CONFIG_DIR", t.TempDir())
	m.SetRadioFavorites(radio.LoadFavorites())
	if m.libFavoriteKeys() == nil {
		t.Error("a station of All Stations offers no f Favorite")
	}

	for len(m.libTop().entries) == 100 && m.libTop().cursor < 99 {
		m = libPress(t, m, "down")
	}
	f = m.libTop()
	if ahead := m.libMoreAhead(); len(f.entries) != 200 || f.entries[100].Title != "Station 100" || f.cursor < 100-ahead-1 {
		t.Fatalf("near the end: %d rows at cursor %d (ahead %d); want the next page appended in order, only near the end", len(f.entries), f.cursor, ahead)
	}

	// G goes to the last row loaded, and the next page follows: no row in
	// the middle of the directory is taken for its end.
	m = libPress(t, m, "G")
	if f := m.libTop(); f.cursor != 199 || len(f.entries) != 300 {
		t.Fatalf("G: cursor %d of %d rows, want 199 of 300", f.cursor, len(f.entries))
	}
	m.libTop().cursor = len(m.libTop().entries) - 1
	dir.size = 1000 // the rest arrives in one page
	updated, cmd := m.Update(libKey("down"))
	m = updated.(Model)
	if f := m.libTop(); f.cursor != 299 {
		t.Errorf("down on the last row loaded moved to %d, want it to stay at 299 while more load", f.cursor)
	}
	m = libRun(t, m, cmd)
	if f := m.libTop(); len(f.entries) != 1000 || f.hasMore() {
		t.Fatalf("%d rows, more %v; want all 1000", len(f.entries), f.hasMore())
	}
	m.libTop().cursor = 999
	m = libPress(t, m, "down")
	if f := m.libTop(); f.cursor != 0 {
		t.Errorf("down on the last of all rows went to %d, want it to wrap to 0", f.cursor)
	}
	want := []string{"az:", "az:100", "az:200", "az:300"}
	if got := dir.callLog(); !slices.Equal(got, want) {
		t.Errorf("reads %q, want %q", got, want)
	}
}

// Enter plays the highlighted station alone, from its own stream; S then
// reads the list again from its top, Z–A, cursor and view at the top, and
// playback goes on as it was. A page still on its way for the old order is
// dropped.
func TestAllStationsPlaysDirectlyAndSIsContextual(t *testing.T) {
	dir := &pagedDirectory{n: 300, size: 100, imported: true}
	m := openAllStations(t, dir)
	for range 60 {
		m = libPress(t, m, "down")
	}
	if f := m.libTop(); f.scroll == 0 {
		t.Fatalf("cursor %d not scrolled", f.cursor)
	}
	m = libPress(t, m, "enter")
	e := m.player.(*playbackFakeEngine)
	if len(e.playCalls) != 1 || e.playCalls[0] != "https://060.example/live" || m.playlist.Len() != 1 {
		t.Fatalf("Enter played %q with %d queued, want Station 060 alone", e.playCalls, m.playlist.Len())
	}
	plays, stops := slices.Clone(e.playCalls), e.stopCalls

	// A next page asked for in A–Z, still on its way when S is pressed.
	m.libTop().cursor = len(m.libTop().entries) - 1
	updated, stale := m.Update(libKey("down"))
	m = updated.(Model)
	if stale == nil {
		t.Fatal("no next page was asked for near the end")
	}
	m = shiftS(t, m)
	f := m.libTop()
	if f.cursor != 0 || f.scroll != 0 || f.entries[0].Title != "Station 299" || len(f.entries) != 100 {
		t.Fatalf("after S: cursor %d, scroll %d, first %q of %d; want Z–A from the top", f.cursor, f.scroll, f.entries[0].Title, len(f.entries))
	}
	if h := headerOf(m); !strings.Contains(h, "Z–A") {
		t.Errorf("header %q does not name Z–A", h)
	}
	m = libRun(t, m, stale)
	if f := m.libTop(); len(f.entries) != 100 || f.entries[99].Title != "Station 200" {
		t.Errorf("the A–Z page landed in Z–A: %d rows, last %q", len(f.entries), f.entries[len(f.entries)-1].Title)
	}
	if !slices.Equal(e.playCalls, plays) || e.stopCalls != stops || !e.playing {
		t.Errorf("S changed playback: plays %q, %d stops, playing %v", e.playCalls, e.stopCalls, e.playing)
	}
	m = shiftS(t, m)
	if f := m.libTop(); f.entries[0].Title != "Station 000" || f.cursor != 0 {
		t.Errorf("S again: first %q, cursor %d; want A–Z from the top", f.entries[0].Title, f.cursor)
	}
}

// Leaving the list cancels its next page in flight; a directory replaced
// since the first page reads the list again from its first page.
func TestAllStationsCancelsAndRestartsOnAReplacedDirectory(t *testing.T) {
	dir := &pagedDirectory{n: 300, size: 100, imported: true}
	m := openAllStations(t, dir)
	m.libTop().cursor = 99
	updated, cmd := m.Update(libKey("down"))
	m = updated.(Model)
	m = libPress(t, m, "esc")
	if m.libTop().level.Title() != "Browse Stations" {
		t.Fatalf("esc left %q on top", m.libTop().level.Title())
	}
	m = libRun(t, m, cmd)
	if dir.cancelled != 1 {
		t.Errorf("the page in flight was not cancelled when the list was left (%d)", dir.cancelled)
	}

	m = libEnter(t, m, "All Stations")
	dir.expire = true
	m.libTop().cursor = 99
	m = libPress(t, m, "down")
	f := m.libTop()
	if len(f.entries) != 100 || f.entries[0].Title != "Station 000" || f.cursor != 99 || f.err != nil {
		t.Errorf("after the directory changed: %d rows from %q, cursor %d, err %v; want the first page read again, cursor kept", len(f.entries), f.entries[0].Title, f.cursor, f.err)
	}
	if got := dir.callLog(); !slices.Equal(got[len(got)-2:], []string{"az:100", "az:"}) {
		t.Errorf("reads %q, want the expired page then the first page again", got)
	}
}
