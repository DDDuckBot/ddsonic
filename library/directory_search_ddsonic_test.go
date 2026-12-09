package library

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/provider"
)

// liveCountingRadio is a radio provider whose live directory search counts
// its calls.
type liveCountingRadio struct {
	directoryRadio
	live atomic.Int32
}

func (r *liveCountingRadio) SearchStations(q string) ([]provider.RankedTrack, error) {
	r.live.Add(1)
	return r.directoryRadio.SearchStations(q)
}

// directorySearchFixture is search over newSearchFixture's catalog, with a
// radio that searches live and a persistent directory.
func directorySearchFixture(t *testing.T, dir StationDirectory) (*liveCountingRadio, Level) {
	t.Helper()
	cat, sp, _ := newSearchFixture(t)
	r := &liveCountingRadio{directoryRadio: directoryRadio{fakeProvider{name: "Radio"}}}
	root := Root(Sources{Spotify: sp, Local: &fakeProvider{name: "Local"}, Radio: r, RadioDirectory: dir,
		MusicDir: "/m", Catalog: cat, Synced: spotifySynced(sp)})
	return r, child(t, root, "Search")
}

// directoryRow is the search's "Search the radio directory" row.
func directoryRow(t *testing.T, rows []Entry) Entry {
	t.Helper()
	for _, e := range rows {
		if e.Section == beyondSection && e.Source == catalog.Radio {
			return e
		}
	}
	t.Fatal("no \"Search the radio directory\" row")
	return Entry{}
}

// rowView is what a search row shows and where, without what it opens.
type rowView struct{ id, source, section, title, detail string }

func rowViews(rows []Entry) []rowView {
	out := make([]rowView, len(rows))
	for i, e := range rows {
		out[i] = rowView{e.ID, e.Source, e.Section, e.Title, e.Detail}
	}
	return out
}

// The search's explicit directory row searches the persistent directory
// once one is imported, and the live directory before, as it always did,
// and when the directory cannot say. Every other row of every tab, and the
// directory row itself, show the same either way; only what it opens
// changes. Searching never runs either directory search: only the row does.
func TestDirectoryRowSearchesTheImportedDirectory(t *testing.T) {
	dir := &fakeDirectory{names: []string{"Holst Mars FM", "Jazz Holst", "Rock FM", "Mars Holst Radio"}, size: 2}
	r, search := directorySearchFixture(t, dir)
	_, _, plain := newSearchFixture(t)
	want := rowViews(searchFor(t, plain, "holst mars"))

	// Before an import: the live search, its limit note and all.
	before := searchFor(t, search, "holst mars")
	if got := rowViews(before); !slices.Equal(got, want) {
		t.Errorf("rows before an import =\n%v\nwant\n%v", got, want)
	}
	live := directoryRow(t, before).Open
	if _, ok := live.(PagedLevel); ok {
		t.Fatal("before an import the directory row opens the persistent directory")
	}
	if got := titles(load(t, live)); !slices.Equal(got, []string{"Directory holst mars"}) || r.live.Load() != 1 {
		t.Errorf("before an import the row lists %q in %d live searches, want the live search's", got, r.live.Load())
	}

	dir.imported, dir.err = true, errors.New("database is locked")
	if _, ok := directoryRow(t, searchFor(t, search, "holst mars")).Open.(PagedLevel); ok {
		t.Error("with the directory failing the row opens it, want the live search")
	}

	// After: the persistent directory, best match first, a page at a time.
	dir.err, dir.calls = nil, nil
	r.live.Store(0)
	after := searchFor(t, search, "holst mars")
	if got := rowViews(after); !slices.Equal(got, want) {
		t.Errorf("rows after an import =\n%v\nwant\n%v", got, want)
	}
	if len(dir.calls) != 0 {
		t.Errorf("searching read the directory's stations %q; only the row does", dir.calls)
	}
	local := directoryRow(t, after).Open
	pl, ok := local.(PagedLevel)
	if !ok {
		t.Fatalf("after an import the row opens %T, want the persistent directory", local)
	}
	if local.Title() != "Radio directory" {
		t.Errorf("title = %q, want %q", local.Title(), "Radio directory")
	}
	ctx := context.Background()
	first, next, err := pl.LoadPage(ctx, OpeningSort(local.(SortableLevel)), "")
	if err != nil || !slices.Equal(titles(first), []string{"Holst Mars FM", "Mars Holst Radio"}) || next != "" {
		t.Fatalf("best match = %q, %q, %v", titles(first), next, err)
	}
	za, _, err := pl.LoadPage(ctx, SortZA, "")
	if err != nil || !slices.Equal(titles(za), []string{"Mars Holst Radio", "Holst Mars FM"}) {
		t.Fatalf("Z–A = %q, %v", titles(za), err)
	}
	if want := []string{"rel[holst mars]:", "za[holst mars]:"}; !slices.Equal(dir.calls, want) {
		t.Errorf("directory reads = %q, want %q", dir.calls, want)
	}
	if r.live.Load() != 0 {
		t.Errorf("the persistent directory's search ran %d live searches", r.live.Load())
	}
	if note := noteOf(local, true); note != nil {
		t.Errorf("note = %q; the persistent directory's search holds every match", note)
	}

	e := first[0]
	if e.ID != "radio-directory:uuid-Holst Mars FM" || e.Track == nil || e.Track.Path != "https://stream.example/Holst Mars FM" {
		t.Fatalf("row = %+v, want the station's directory identity and stream", e)
	}
	tracks, at, err := e.PlayFrom(ctx)
	if err != nil || at != 0 || len(tracks) != 1 || tracks[0].Path != e.Track.Path {
		t.Errorf("PlayFrom = %v, %d, %v, want the station alone", tracks, at, err)
	}
}

// The persistent directory's search opens best match first, which the
// directory ranks; S turns it A–Z, Z–A and back. The directory keeps no
// votes, so it offers no popularity order.
func TestDirectorySearchSorts(t *testing.T) {
	dir := &fakeDirectory{names: []string{"Holst"}, size: 2, imported: true}
	_, search := directorySearchFixture(t, dir)
	sl, ok := directoryRow(t, searchFor(t, search, "holst")).Open.(SortableLevel)
	if !ok {
		t.Fatal("the persistent directory's search is not sortable")
	}
	if got, want := sl.Sorts(), []Sort{SortNatural, SortAZ, SortZA}; !slices.Equal(got, want) {
		t.Errorf("sorts = %v, want %v", got, want)
	}
	var names []string
	for _, s := range sl.Sorts() {
		names = append(names, SortName(sl, s))
	}
	if want := []string{"Best Match", "A–Z", "Z–A"}; !slices.Equal(names, want) {
		t.Errorf("sort names = %q, want %q", names, want)
	}
}
