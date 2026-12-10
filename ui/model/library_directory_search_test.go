package model

// ddsonic: the search's radio directory row on the persistent directory
// (#297).

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/bjarneo/cliamp/catalog/sqlite"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/provider"
)

// liveSearchRadio is a radio provider whose live directory search counts
// its calls.
type liveSearchRadio struct {
	*plainProv
	live *atomic.Int32
}

func (r liveSearchRadio) SearchStations(q string) ([]provider.RankedTrack, error) {
	r.live.Add(1)
	return []provider.RankedTrack{{Track: playlist.Track{Path: "https://live.example/" + q, Title: "Live " + q, Stream: true}}}, nil
}

// openDirectorySearch searches for text and opens the radio directory row.
func openDirectorySearch(t *testing.T, dir *pagedDirectory, live *atomic.Int32, text string) Model {
	t.Helper()
	store, err := sqlite.Open(context.Background(), filepath.Join(t.TempDir(), "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	m := newLibraryModel(library.Root(library.Sources{Radio: liveSearchRadio{plainProv: &plainProv{}, live: live}, RadioDirectory: dir, Catalog: store}))
	m = resized(t, m, 120, 40)
	m = libEnter(t, m, "Search") // #329: Search opens from its row only
	m = libPress(t, typeText(t, m, text), "enter")
	libSelect(t, &m, "Search the radio directory for “"+text+"”")
	return libPress(t, m, "enter")
}

// Once a directory is imported, the radio directory row lists its matches
// a page at a time, best match first, with no limit note and no live
// search. S reads them again A–Z from the top, playback untouched; Enter
// plays the highlighted station alone; leaving cancels a page in flight.
// Before an import the row is the live search, its limit note and all.
func TestDirectorySearchRowReadsTheImportedDirectory(t *testing.T) {
	live := new(atomic.Int32)
	dir := &pagedDirectory{n: 300, size: 100, imported: true}
	m := openDirectorySearch(t, dir, live, "mars")
	f := m.libTop()
	if f.level.Title() != "Radio directory" || len(f.entries) != 100 || !f.hasMore() {
		t.Fatalf("opened %q on %d rows (more %v), want the first page of the directory's matches", f.level.Title(), len(f.entries), f.hasMore())
	}
	if h := headerOf(m); !strings.Contains(h, "Best Match") {
		t.Errorf("header %q does not name Best Match", h)
	}
	wantInView(t, viewText(m), []string{"Station 000"}, []string{"Limited to"})
	if got := dir.callLog(); !slices.Equal(got, []string{"rel[mars]:"}) {
		t.Fatalf("reads %q, want the first page best match first", got)
	}
	if m.libStationDetailsKeys() == nil {
		t.Error("a station of the directory's search offers no i Details")
	}

	m.libTop().cursor = 5
	m = libPress(t, m, "enter")
	e := m.player.(*playbackFakeEngine)
	if len(e.playCalls) != 1 || e.playCalls[0] != "https://005.example/live" || m.playlist.Len() != 1 {
		t.Fatalf("Enter played %q with %d queued, want Station 005 alone", e.playCalls, m.playlist.Len())
	}
	plays := slices.Clone(e.playCalls)

	m = shiftS(t, m)
	if f := m.libTop(); f.cursor != 0 || f.scroll != 0 || !strings.Contains(headerOf(m), "A–Z") {
		t.Errorf("after S: cursor %d, scroll %d, header %q; want A–Z from the top", f.cursor, f.scroll, headerOf(m))
	}
	if !slices.Equal(e.playCalls, plays) || !e.playing {
		t.Errorf("S changed playback: plays %q, playing %v", e.playCalls, e.playing)
	}

	m.libTop().cursor = 99
	updated, cmd := m.Update(libKey("down"))
	m = updated.(Model)
	m = libPress(t, m, "esc")
	m = libRun(t, m, cmd)
	if dir.cancelled != 1 {
		t.Errorf("the page in flight was not cancelled when the list was left (%d)", dir.cancelled)
	}
	if got, want := dir.callLog(), []string{"rel[mars]:", "az[mars]:", "az[mars]:100"}; !slices.Equal(got, want) {
		t.Errorf("reads %q, want %q", got, want)
	}
	if live.Load() != 0 {
		t.Errorf("%d live directory searches; the persistent directory answered", live.Load())
	}

	// Before an import: the live search, as it always was.
	dir = &pagedDirectory{n: 300, size: 100}
	m = openDirectorySearch(t, dir, live, "mars")
	if got := libRowTitles(m); !slices.Equal(got, []string{"Live mars"}) || live.Load() != 1 || len(dir.callLog()) != 0 {
		t.Errorf("before an import the row lists %q in %d live searches and %d directory reads", got, live.Load(), len(dir.callLog()))
	}
	if h := headerOf(m); !strings.Contains(h, "Most Popular") {
		t.Errorf("header %q, want the live search's Most Popular", h)
	}
}
