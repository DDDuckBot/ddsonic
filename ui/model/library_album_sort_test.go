package model

// ddsonic: S sorts the Albums lists of Local and of a synced source (#301),
// driven through the library's own keys over a real catalog file.

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/catalog/sqlite"
	"github.com/bjarneo/cliamp/library"
)

// sortAlbum is an album as the test saves it: a year of 0 is unknown.
type sortAlbum struct {
	title, artist string
	year          int
}

// albumSortStore is a catalog file holding albums in provider's Albums.
func albumSortStore(t *testing.T, provider string, albums []sortAlbum) *sqlite.Store {
	t.Helper()
	store, err := sqlite.Open(context.Background(), filepath.Join(t.TempDir(), "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	ref := func(id string) catalog.Ref { return catalog.Ref{Provider: provider, ProviderID: id} }
	var recs []catalog.AlbumRecord
	for _, a := range albums {
		recs = append(recs, catalog.AlbumRecord{Ref: ref("al-" + a.title), Title: a.title, Year: a.year,
			Artists: []catalog.ArtistRecord{{Ref: ref("ar-" + a.artist), Name: a.artist}}})
	}
	if err := store.ApplySnapshot(context.Background(), catalog.Snapshot{
		Provider: provider, Collection: catalog.CollectionAlbums, Albums: recs}); err != nil {
		t.Fatal(err)
	}
	return store
}

// albumSortModel opens source → Albums: "Spotify", a synced source, or
// "Local".
func albumSortModel(t *testing.T, source string, albums []sortAlbum) Model {
	t.Helper()
	var menu library.Level
	if source == "Local" {
		menu = library.LocalCatalog(albumSortStore(t, catalog.Local, albums), nil, "/music", nil)
	} else {
		menu = library.SyncedMenu(albumSortStore(t, catalog.Spotify, albums), library.SyncedSource{
			Provider: catalog.Spotify, Title: "Spotify", Collections: []string{catalog.CollectionAlbums}})
	}
	m := newLibraryModel(library.Menu("Music", library.Entry{Title: source, Open: menu}))
	m = resized(t, m, 120, 40)
	m = libEnter(t, m, source)
	return libEnter(t, m, "Albums")
}

// The albums the orders are checked on: a title in another script, an
// accented one, a lowercase one, two of one artist and of one year, and one
// whose year the source did not give.
var albumSortFixture = []sortAlbum{
	{"Zeta", "Abbado", 1999},
	{"alpha", "Ozawa", 2010},
	{"Émile", "Muti", 0},
	{"Beta", "Abbado", 2010},
	{"Ωmega", "Karajan", 1985},
}

// S cycles Albums through Album A–Z (the order it opens in), Album Z–A,
// Artist A–Z, Artist Z–A, Newest Release and Oldest Release, and back. The
// header names the order, each shows from its top, and a name in another
// script follows the Latin ones both ways. Unknown years come last both
// ways; ties are in title order. o no longer reorders anything.
func TestSortAlbumsCyclesTheirOrders(t *testing.T) {
	for _, source := range []string{"Spotify", "Local"} {
		t.Run(source, func(t *testing.T) {
			m := albumSortModel(t, source, albumSortFixture)
			if got := keyHint(m, "S"); got != "Sort" {
				t.Errorf("key bar S = %q, want Sort", got)
			}
			if got := keyHint(m, "o"); got != "" {
				t.Errorf("key bar still offers o as %q", got)
			}
			steps := []struct {
				name string
				rows []string
			}{
				{"Album A–Z", []string{"alpha", "Beta", "Émile", "Zeta", "Ωmega"}},
				{"Album Z–A", []string{"Zeta", "Émile", "Beta", "alpha", "Ωmega"}},
				{"Artist A–Z", []string{"Beta", "Zeta", "Ωmega", "Émile", "alpha"}},
				{"Artist Z–A", []string{"alpha", "Émile", "Ωmega", "Beta", "Zeta"}},
				{"Newest Release", []string{"alpha", "Beta", "Zeta", "Ωmega", "Émile"}},
				{"Oldest Release", []string{"Ωmega", "Zeta", "alpha", "Beta", "Émile"}},
				{"Album A–Z", []string{"alpha", "Beta", "Émile", "Zeta", "Ωmega"}},
			}
			for i, step := range steps {
				if i > 0 {
					m = libPress(t, m, "j")
					m = libPress(t, m, "j")
					m = shiftS(t, m)
				}
				if got := libRowTitles(m); !slices.Equal(got, step.rows) {
					t.Errorf("%s: rows %q, want %q", step.name, got, step.rows)
				}
				if !strings.Contains(m.libHeaderLine(), "· "+step.name) {
					t.Errorf("%s: header %q does not name it", step.name, m.libHeaderLine())
				}
				if f := m.libTop(); f.cursor != 0 || f.scroll != 0 {
					t.Errorf("%s: cursor %d, scroll %d; want the top", step.name, f.cursor, f.scroll)
				}
			}

			m = libPress(t, m, "j")
			rows, cursor, header := libRowTitles(m), m.libTop().cursor, m.libHeaderLine()
			m = libPress(t, m, "o")
			if !slices.Equal(libRowTitles(m), rows) || m.libTop().cursor != cursor || m.libHeaderLine() != header {
				t.Errorf("o changed Albums: %q at %d, %q", libRowTitles(m), m.libTop().cursor, m.libHeaderLine())
			}
		})
	}
}

// An order S chose is the list's while it is open: Albums opened again
// starts Album A–Z, and nothing is kept for another list.
func TestSortAlbumsIsTemporary(t *testing.T) {
	m := albumSortModel(t, "Spotify", albumSortFixture)
	m = shiftS(t, m)
	m = shiftS(t, m)
	if !strings.Contains(m.libHeaderLine(), "Artist A–Z") {
		t.Fatalf("header %q, want Artist A–Z", m.libHeaderLine())
	}
	m = libPress(t, m, "esc")
	m = libEnter(t, m, "Albums")
	if !strings.Contains(m.libHeaderLine(), "Album A–Z") || libRowTitles(m)[0] != "alpha" {
		t.Errorf("reopened Albums: header %q, rows %q; want Album A–Z", m.libHeaderLine(), libRowTitles(m))
	}
}

// Release orders need release years the source gave: with none, S cycles
// the title and artist orders only.
func TestSortAlbumsWithoutYearsOffersNoReleaseOrders(t *testing.T) {
	var albums []sortAlbum
	for i := range 3 {
		albums = append(albums, sortAlbum{fmt.Sprintf("Album %d", i), fmt.Sprintf("Artist %d", 3-i), 0})
	}
	m := albumSortModel(t, "Local", albums)
	for i, want := range []string{"Album Z–A", "Artist A–Z", "Artist Z–A", "Album A–Z", "Album Z–A"} {
		m = shiftS(t, m)
		if h := m.libHeaderLine(); !strings.Contains(h, "· "+want) {
			t.Errorf("S %d: header %q, want %s", i+1, h, want)
		}
	}
}
