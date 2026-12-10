package model

// ddsonic: S lists Spotify's saved Albums by the date each was saved (#294),
// only when the catalog holds Spotify's own dates: a snapshot written under
// the saved-albums rules that never stand the sync time in for a date
// Spotify did not give (spotifysrc.GenuineAlbumDates). Driven through the
// library's own keys over a real catalog file; nothing reads the network.

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/catalog/sqlite"
	"github.com/bjarneo/cliamp/catalogsync/spotifysrc"
	"github.com/bjarneo/cliamp/library"
)

// addedAlbum is a saved album as the test saves it: a year of 0 is
// unknown, and so is a zero added date.
type addedAlbum struct {
	title, artist string
	year          int
	added         time.Time
}

func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 12, 0, 0, 0, time.UTC) }

// The albums the date orders are checked on: two saved the same moment,
// two Spotify gave no date for, one of them with a release year.
var addedSortFixture = []addedAlbum{
	{"Delta", "Abbado", 2001, day(2024, 3, 1)},
	{"alpha", "Ozawa", 0, day(2024, 3, 1)},
	{"Beta", "Muti", 1975, time.Time{}},
	{"Zeta", "Karajan", 1990, day(2020, 1, 1)},
	{"Gamma", "Solti", 0, time.Time{}},
	{"Kappa", "Böhm", 0, day(2022, 6, 15)},
}

// addedRecords is albums as Spotify's saved-albums snapshot carries them.
func addedRecords(provider string, albums []addedAlbum) []catalog.AlbumRecord {
	ref := func(id string) catalog.Ref { return catalog.Ref{Provider: provider, ProviderID: id} }
	var recs []catalog.AlbumRecord
	for _, a := range albums {
		recs = append(recs, catalog.AlbumRecord{Ref: ref("al-" + a.title), Title: a.title, Year: a.year,
			AddedAt: a.added, Artists: []catalog.ArtistRecord{{Ref: ref("ar-" + a.artist), Name: a.artist}}})
	}
	return recs
}

// qualified is a saved-albums snapshot as this build's Spotify sync writes
// it (spotifysrc): Spotify's own dates, or unknown.
func qualified(provider string, albums []addedAlbum) catalog.Snapshot {
	return catalog.Snapshot{Provider: provider, Collection: catalog.CollectionAlbums,
		Albums: addedRecords(provider, albums), ProviderAddedAt: true, Version: 1}
}

// precontract is the same snapshot as an earlier build wrote it: an album
// Spotify gave no date for took the sync time.
func precontract(provider string, albums []addedAlbum) catalog.Snapshot {
	return catalog.Snapshot{Provider: provider, Collection: catalog.CollectionAlbums,
		Albums: addedRecords(provider, albums)}
}

func addedStore(t *testing.T, snaps ...catalog.Snapshot) *sqlite.Store {
	t.Helper()
	store, err := sqlite.Open(context.Background(), filepath.Join(t.TempDir(), "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	for _, s := range snaps {
		if err := store.ApplySnapshot(context.Background(), s); err != nil {
			t.Fatal(err)
		}
	}
	return store
}

// addedSortModel opens Spotify → Albums as main wires it: the synced
// source reads its dates through spotifysrc.AlbumDates. No Player is set,
// so anything that asked Spotify would fail the test.
func addedSortModel(t *testing.T, store *sqlite.Store) Model {
	t.Helper()
	menu := library.SyncedMenu(store, library.SyncedSource{Provider: catalog.Spotify, Title: "Spotify",
		Collections: []string{catalog.CollectionAlbums}, AlbumDates: spotifysrc.AlbumDates(store)})
	m := newLibraryModel(library.Menu("Music", library.Entry{Title: "Spotify", Open: menu}))
	m = resized(t, m, 120, 40)
	m = libEnter(t, m, "Spotify")
	return libEnter(t, m, "Albums")
}

// sortCycle presses S len(want)-1 times and checks the header names each
// order in turn, the first the order the list shows now.
func sortCycle(t *testing.T, m Model, want []string) Model {
	t.Helper()
	for i, name := range want {
		if i > 0 {
			m = shiftS(t, m)
		}
		if h := m.libHeaderLine(); !strings.Contains(h, "· "+name) {
			t.Fatalf("S %d: header %q, want %s", i, h, name)
		}
	}
	return m
}

var (
	cycleWithAdded = []string{"Album A–Z", "Album Z–A", "Artist A–Z", "Artist Z–A",
		"Newest Release", "Oldest Release", "Recently Added", "Oldest Added", "Album A–Z"}
	cycleWithoutAdded = []string{"Album A–Z", "Album Z–A", "Artist A–Z", "Artist Z–A",
		"Newest Release", "Oldest Release", "Album A–Z"}
)

// A qualified catalog adds Recently Added and Oldest Added after the
// release orders. Albums Spotify gave no date for come last both ways;
// albums saved together, and the undated ones, are in title order both
// ways. Each order shows from its top, and the row highlighted is the
// album the list shows there, so Enter and play act on it. The other
// orders are unchanged.
func TestSortSavedAlbumsByAddedDate(t *testing.T) {
	m := addedSortModel(t, addedStore(t, qualified(catalog.Spotify, addedSortFixture)))
	want := map[string][]string{
		"Album A–Z":      {"alpha", "Beta", "Delta", "Gamma", "Kappa", "Zeta"},
		"Album Z–A":      {"Zeta", "Kappa", "Gamma", "Delta", "Beta", "alpha"},
		"Artist A–Z":     {"Delta", "Kappa", "Zeta", "Beta", "alpha", "Gamma"},
		"Artist Z–A":     {"Gamma", "alpha", "Beta", "Zeta", "Kappa", "Delta"},
		"Newest Release": {"Delta", "Zeta", "Beta", "alpha", "Gamma", "Kappa"},
		"Oldest Release": {"Beta", "Zeta", "Delta", "alpha", "Gamma", "Kappa"},
		"Recently Added": {"alpha", "Delta", "Kappa", "Zeta", "Beta", "Gamma"},
		"Oldest Added":   {"Zeta", "Kappa", "alpha", "Delta", "Beta", "Gamma"},
	}
	for i, name := range cycleWithAdded {
		if i > 0 {
			m = libPress(t, m, "j")
			m = shiftS(t, m)
		}
		if h := m.libHeaderLine(); !strings.Contains(h, "· "+name) {
			t.Fatalf("S %d: header %q, want %s", i, h, name)
		}
		if got := libRowTitles(m); !slices.Equal(got, want[name]) {
			t.Errorf("%s: rows %q, want %q", name, got, want[name])
		}
		f := m.libTop()
		if f.cursor != 0 || f.scroll != 0 {
			t.Errorf("%s: cursor %d, scroll %d; want the top", name, f.cursor, f.scroll)
		}
		if sel := f.entries[f.cursor]; sel.Title != want[name][0] || sel.Open == nil {
			t.Errorf("%s: highlighted row %q (opens %v), want album %q", name, sel.Title, sel.Open != nil, want[name][0])
		}
	}
}

// A catalog an earlier build wrote mixes Spotify's dates with the sync
// time it stood in for those Spotify did not give, with nothing to tell
// them apart: no date order is offered, however many dates look genuine.
// The ordinary sync that rewrites the albums under this build's rules
// brings the date orders in with its reload, which keeps the order chosen.
func TestSortSavedAlbumsByAddedDateOnlyOnceQualified(t *testing.T) {
	store := addedStore(t, precontract(catalog.Spotify, addedSortFixture))
	m := addedSortModel(t, store)
	m = sortCycle(t, m, cycleWithoutAdded)
	for _, e := range m.libTop().loaded {
		if !e.Added.IsZero() {
			t.Errorf("precontract row %q carries added date %v", e.Title, e.Added)
		}
	}

	m = shiftS(t, m) // Album Z–A
	if err := store.ApplySnapshot(context.Background(), qualified(catalog.Spotify, addedSortFixture)); err != nil {
		t.Fatal(err)
	}
	updated, cmd := m.Update(CatalogSyncMsg{Provider: catalog.Spotify, Phase: CatalogSyncCollectionDone, Collection: catalog.CollectionAlbums})
	m = libRun(t, updated.(Model), cmd)
	if h := m.libHeaderLine(); !strings.Contains(h, "· Album Z–A") {
		t.Fatalf("after the sync: header %q, want the order kept", h)
	}
	m = sortCycle(t, m, cycleWithAdded[1:])
}

// Albums Spotify gave no date at all are no order to offer: S cycles the
// orders it would without them, as Albums without years drop the release
// orders.
func TestSortSavedAlbumsWithoutDatesOffersNoAddedOrders(t *testing.T) {
	undated := slices.Clone(addedSortFixture)
	for i := range undated {
		undated[i].added = time.Time{}
	}
	m := addedSortModel(t, addedStore(t, qualified(catalog.Spotify, undated)))
	sortCycle(t, m, cycleWithoutAdded)
}

// The date orders are Spotify's saved albums' alone. A synced source given
// no date reader offers none, and Local Music never does, whatever its
// catalog holds: its index time is when ddsonic read a file.
func TestSortAddedDateOnlyForSpotifySavedAlbums(t *testing.T) {
	t.Run("synced source without dates", func(t *testing.T) {
		store := addedStore(t, qualified(catalog.Spotify, addedSortFixture))
		menu := library.SyncedMenu(store, library.SyncedSource{Provider: catalog.Spotify, Title: "Spotify",
			Collections: []string{catalog.CollectionAlbums}})
		m := newLibraryModel(library.Menu("Music", library.Entry{Title: "Spotify", Open: menu}))
		m = resized(t, m, 120, 40)
		m = libEnter(t, m, "Spotify")
		m = libEnter(t, m, "Albums")
		sortCycle(t, m, cycleWithoutAdded)
	})
	t.Run("Local", func(t *testing.T) {
		store := addedStore(t, qualified(catalog.Local, addedSortFixture))
		m := newLibraryModel(library.Menu("Music", library.Entry{Title: "Local",
			Open: library.LocalCatalog(store, nil, "/music", nil)}))
		m = resized(t, m, 120, 40)
		m = libEnter(t, m, "Local")
		m = libEnter(t, m, "Albums")
		sortCycle(t, m, cycleWithoutAdded)
	})
}
