package model

// ddsonic (Homeward §16, #301): Settings → Sorting → Albums is the order
// every source's Albums list opens in. S still changes an open list's
// order for as long as it is open, and saves nothing.

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/catalogsync/spotifysrc"
	"github.com/bjarneo/cliamp/library"
)

// albumDefaultModel is the library with source's Albums (as albumSortModel
// builds it) not yet open, Albums' default order set to def.
func albumDefaultModel(t *testing.T, source string, albums []sortAlbum, def library.Sort) Model {
	t.Helper()
	var menu library.Level
	if source == "Local" {
		menu = library.LocalCatalog(albumSortStore(t, catalog.Local, albums), nil, "/music", nil)
	} else {
		menu = library.SyncedMenu(albumSortStore(t, catalog.Spotify, albums), library.SyncedSource{
			Provider: catalog.Spotify, Title: "Spotify", Collections: []string{catalog.CollectionAlbums, catalog.CollectionArtists}})
	}
	m := newLibraryModel(library.Menu("Music", library.Entry{Title: source, Open: menu}))
	m.SetAlbumSortSetting(def, nil)
	m = resized(t, m, 120, 40)
	return libEnter(t, m, source)
}

// Albums opens in the default order on Spotify and Local alike, from its
// top. S moves on from it through the usual cycle; the order S chose lasts
// while the list is open, and Albums opened again is back in the default.
func TestAlbumsOpenInTheDefaultOrder(t *testing.T) {
	for _, source := range []string{"Spotify", "Local"} {
		t.Run(source, func(t *testing.T) {
			m := albumDefaultModel(t, source, albumSortFixture, library.SortArtistAZ)
			m = libEnter(t, m, "Albums")
			if h := m.libHeaderLine(); !strings.Contains(h, "· Artist A–Z") {
				t.Fatalf("header %q, want Artist A–Z", h)
			}
			if got, want := libRowTitles(m), []string{"Beta", "Zeta", "Ωmega", "Émile", "alpha"}; !slices.Equal(got, want) {
				t.Errorf("rows %q, want %q", got, want)
			}
			if f := m.libTop(); f.cursor != 0 || f.scroll != 0 {
				t.Errorf("cursor %d, scroll %d; want the top", f.cursor, f.scroll)
			}
			m = shiftS(t, m)
			if h := m.libHeaderLine(); !strings.Contains(h, "· Artist Z–A") {
				t.Errorf("S: header %q, want Artist Z–A", h)
			}
			m = libPress(t, m, "esc")
			m = libEnter(t, m, "Albums")
			if h := m.libHeaderLine(); !strings.Contains(h, "· Artist A–Z") {
				t.Errorf("reopened: header %q, want the default Artist A–Z", h)
			}
		})
	}
}

// With no default set, Albums opens Album A–Z, as before.
func TestAlbumsWithoutADefaultOpenAlbumAZ(t *testing.T) {
	m := albumDefaultModel(t, "Local", albumSortFixture, library.SortNatural)
	m = libEnter(t, m, "Albums")
	if h := m.libHeaderLine(); !strings.Contains(h, "· Album A–Z") {
		t.Errorf("header %q, want Album A–Z", h)
	}
}

// A default the rows give nothing to sort by opens Album A–Z, the list's
// own opening order, not the next order of the cycle: Newest Release
// without a single year.
func TestAlbumsDefaultWithoutItsDataOpensAlbumAZ(t *testing.T) {
	undated := []sortAlbum{{"Zeta", "Abbado", 0}, {"alpha", "Ozawa", 0}, {"Beta", "Muti", 0}}
	m := albumDefaultModel(t, "Local", undated, library.SortMost)
	m = libEnter(t, m, "Albums")
	if h := m.libHeaderLine(); !strings.Contains(h, "· Album A–Z") {
		t.Errorf("header %q, want Album A–Z", h)
	}
	if got, want := libRowTitles(m), []string{"alpha", "Beta", "Zeta"}; !slices.Equal(got, want) {
		t.Errorf("rows %q, want %q", got, want)
	}

	// Saved albums with added dates but no year: S's cycle would go on to
	// Recently Added, the default does not.
	yearless := slices.Clone(addedSortFixture)
	for i := range yearless {
		yearless[i].year = 0
	}
	store := addedStore(t, qualified(catalog.Spotify, yearless))
	menu := library.SyncedMenu(store, library.SyncedSource{Provider: catalog.Spotify, Title: "Spotify",
		Collections: []string{catalog.CollectionAlbums}, AlbumDates: spotifysrc.AlbumDates(store)})
	m = newLibraryModel(library.Menu("Music", library.Entry{Title: "Spotify", Open: menu}))
	m.SetAlbumSortSetting(library.SortMost, nil)
	m = resized(t, m, 120, 40)
	m = libEnter(t, m, "Spotify")
	m = libEnter(t, m, "Albums")
	if h := m.libHeaderLine(); !strings.Contains(h, "· Album A–Z") {
		t.Errorf("Spotify without years: header %q, want Album A–Z", h)
	}
}

// A sync that brings the dates a Recently Added default needed does not
// reshuffle the open list: it stays Album A–Z, with its highlight, until
// Albums is opened again.
func TestAlbumsDefaultAwaitsTheNextOpenAfterASync(t *testing.T) {
	store := addedStore(t, precontract(catalog.Spotify, addedSortFixture))
	menu := library.SyncedMenu(store, library.SyncedSource{Provider: catalog.Spotify, Title: "Spotify",
		Collections: []string{catalog.CollectionAlbums}, AlbumDates: spotifysrc.AlbumDates(store)})
	m := newLibraryModel(library.Menu("Music", library.Entry{Title: "Spotify", Open: menu}))
	m.SetAlbumSortSetting(library.SortRecentlyAdded, nil)
	m = resized(t, m, 120, 40)
	m = libEnter(t, m, "Spotify")
	m = libEnter(t, m, "Albums")
	if h := m.libHeaderLine(); !strings.Contains(h, "· Album A–Z") {
		t.Fatalf("undated: header %q, want Album A–Z", h)
	}
	m = libPress(t, m, "j")
	selected := m.libTop().entries[m.libTop().cursor].Title

	if err := store.ApplySnapshot(context.Background(), qualified(catalog.Spotify, addedSortFixture)); err != nil {
		t.Fatal(err)
	}
	updated, cmd := m.Update(CatalogSyncMsg{Provider: catalog.Spotify, Phase: CatalogSyncCollectionDone, Collection: catalog.CollectionAlbums})
	m = libRun(t, updated.(Model), cmd)
	if h := m.libHeaderLine(); !strings.Contains(h, "· Album A–Z") {
		t.Errorf("after the sync: header %q, want Album A–Z kept", h)
	}
	if got := m.libTop().entries[m.libTop().cursor].Title; got != selected {
		t.Errorf("after the sync: highlighted %q, want %q kept", got, selected)
	}

	m = libPress(t, m, "esc")
	m = libEnter(t, m, "Albums")
	if h := m.libHeaderLine(); !strings.Contains(h, "· Recently Added") {
		t.Errorf("reopened: header %q, want the default Recently Added", h)
	}
}

// The Albums default is Albums' alone: Artists, which share A–Z and Z–A,
// open A–Z under an Album Z–A default.
func TestAlbumsDefaultLeavesArtistsAlone(t *testing.T) {
	m := albumDefaultModel(t, "Spotify", albumSortFixture, library.SortZA)
	m = libEnter(t, m, "Artists")
	if h := m.libHeaderLine(); !strings.Contains(h, "· A–Z") || strings.Contains(h, "Z–A") {
		t.Errorf("Artists header %q, want A–Z", h)
	}
}
