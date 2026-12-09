package model

// ddsonic: S sorts the Artists lists of Local and of a synced source, and
// Local Genres (#301), driven through the library's own keys over a real
// catalog file holding synthetic albums.

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/catalog/sqlite"
	"github.com/bjarneo/cliamp/library"
)

// categoryAlbum is an album as the category tests save it: its artist and
// the genre its tracks carry ("" for none).
type categoryAlbum struct {
	title, artist, genre string
	year                 int // 0 is unknown
}

// categoryStore is a catalog file holding albums in provider's library, each
// with one track, and their artists.
func categoryStore(t *testing.T, provider string, albums []categoryAlbum) *sqlite.Store {
	t.Helper()
	store, err := sqlite.Open(context.Background(), filepath.Join(t.TempDir(), "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	applyCategories(t, store, provider, albums)
	return store
}

// applyCategories syncs albums into store as provider's library now.
func applyCategories(t *testing.T, store *sqlite.Store, provider string, albums []categoryAlbum) {
	t.Helper()
	ref := func(id string) catalog.Ref { return catalog.Ref{Provider: provider, ProviderID: id} }
	var recs []catalog.AlbumRecord
	var tracks []catalog.TrackRecord
	var artists []catalog.ArtistRecord
	for _, a := range albums {
		ar := catalog.ArtistRecord{Ref: ref("ar-" + a.artist), Name: a.artist}
		al := catalog.AlbumRecord{Ref: ref("al-" + a.title), Title: a.title, Year: a.year, Artists: []catalog.ArtistRecord{ar}}
		recs = append(recs, al)
		tracks = append(tracks, catalog.TrackRecord{Ref: ref("tr-" + a.title), Title: a.title + " 1",
			Album: &al, Artists: []catalog.ArtistRecord{ar}, Genre: a.genre, PlayableURI: "/m/" + a.title})
		if !slices.ContainsFunc(artists, func(x catalog.ArtistRecord) bool { return x.Name == a.artist }) {
			artists = append(artists, ar)
		}
	}
	// One collection holds the albums, their tracks and their artists, as
	// Local's index holds them.
	if err := store.ApplySnapshot(context.Background(), catalog.Snapshot{Provider: provider,
		Collection: catalog.CollectionAlbums, Albums: recs, Tracks: tracks, Artists: artists}); err != nil {
		t.Fatal(err)
	}
}

// categoryModel opens source → list: source "Spotify", a synced source, or
// "Local"; list "Artists" or "Genres" (Local's is under Discover, #326).
func categoryModel(t *testing.T, source, list string, albums []categoryAlbum) (Model, *sqlite.Store) {
	t.Helper()
	var menu library.Level
	var store *sqlite.Store
	if source == "Local" {
		store = categoryStore(t, catalog.Local, albums)
		menu = library.LocalCatalog(store, nil, "/music", nil)
	} else {
		store = categoryStore(t, catalog.Spotify, albums)
		menu = library.SyncedMenu(store, library.SyncedSource{Provider: catalog.Spotify, Title: "Spotify",
			Collections: []string{catalog.CollectionAlbums, catalog.CollectionArtists}})
	}
	m := newLibraryModel(library.Menu("Music", library.Entry{Title: source, Open: menu}))
	m = resized(t, m, 120, 40)
	m = libEnter(t, m, source)
	if source == "Local" && list == "Genres" {
		m = libEnter(t, m, "Discover")
	}
	return libEnter(t, m, list), store
}

// The artists the orders are checked on: one in another script, an
// accented one, a lowercase one.
var artistSortFixture = []categoryAlbum{
	{"One", "Zappa", "", 0},
	{"Two", "abba", "", 0},
	{"Three", "Émile", "", 0},
	{"Four", "Ωmega", "", 0},
	{"Five", "Blur", "", 0},
}

// S cycles Artists through A–Z (the order it opens in) and Z–A, and back.
// The header names the order, each shows from its top, and a name in
// another script follows the Latin ones both ways.
func TestSortArtistsCyclesAZ(t *testing.T) {
	for _, source := range []string{"Spotify", "Local"} {
		t.Run(source, func(t *testing.T) {
			m, _ := categoryModel(t, source, "Artists", artistSortFixture)
			if got := keyHint(m, "S"); got != "Sort" {
				t.Errorf("key bar S = %q, want Sort", got)
			}
			az := []string{"abba", "Blur", "Émile", "Zappa", "Ωmega"}
			steps := []struct {
				name string
				rows []string
			}{
				{"A–Z", az},
				{"Z–A", []string{"Zappa", "Émile", "Blur", "abba", "Ωmega"}},
				{"A–Z", az},
			}
			for i, step := range steps {
				if i > 0 {
					m = libPress(t, m, "j")
					m = shiftS(t, m)
				}
				if got := libRowTitles(m); !slices.Equal(got, step.rows) {
					t.Errorf("%s: rows %q, want %q", step.name, got, step.rows)
				}
				if h := m.libHeaderLine(); !strings.Contains(h, "Artists · "+step.name) {
					t.Errorf("%s: header %q does not name it", step.name, h)
				}
				if f := m.libTop(); f.cursor != 0 || f.scroll != 0 {
					t.Errorf("%s: cursor %d, scroll %d; want the top", step.name, f.cursor, f.scroll)
				}
			}
		})
	}
}

// A sync that lands while Artists is open keeps the order S chose and the
// highlighted artist, and lists an artist the sync added in that order.
func TestSortArtistsSurvivesASync(t *testing.T) {
	for _, source := range []string{"Spotify", "Local"} {
		t.Run(source, func(t *testing.T) {
			m, store := categoryModel(t, source, "Artists", artistSortFixture)
			m = shiftS(t, m) // Z–A
			libSelect(t, &m, "Blur")
			provider := catalog.Spotify
			if source == "Local" {
				provider = catalog.Local
			}
			applyCategories(t, store, provider, append(slices.Clone(artistSortFixture), categoryAlbum{"Six", "Coil", "", 0}))
			updated, cmd := m.Update(CatalogSyncMsg{Provider: provider, Phase: CatalogSyncCollectionDone})
			m = libRun(t, updated.(Model), cmd)
			if got, want := libRowTitles(m), []string{"Zappa", "Émile", "Coil", "Blur", "abba", "Ωmega"}; !slices.Equal(got, want) {
				t.Errorf("after the sync rows %q, want Z–A %q", got, want)
			}
			if h := m.libHeaderLine(); !strings.Contains(h, "Artists · Z–A") {
				t.Errorf("after the sync header %q, want Z–A", h)
			}
			if got := libRowTitles(m)[m.libTop().cursor]; got != "Blur" {
				t.Errorf("after the sync %q highlighted, want Blur kept", got)
			}
		})
	}
}

// The genres the orders are checked on, with as many albums as the catalog
// counts: Rock 3, Électro 2, jazz 1, Ωdeon 2. An album with no genre tag is
// in no genre.
var genreSortFixture = []categoryAlbum{
	{"R1", "A", "Rock", 0}, {"R2", "B", "rock", 0}, {"R3", "C", "Rock", 0},
	{"E1", "A", "Électro", 0}, {"E2", "B", "Électro", 0},
	{"J1", "C", "jazz", 0},
	{"O1", "A", "Ωdeon", 0}, {"O2", "B", "Ωdeon", 0},
	{"Untagged", "D", "", 0},
}

// S cycles Local Genres through A–Z (the order it opens in), Z–A, Most
// Albums and Fewest Albums, and back, by the album counts the rows show.
// A genre in another script follows the Latin ones in A–Z and Z–A; genres
// of one count are in name order.
func TestSortLocalGenresByNameAndAlbums(t *testing.T) {
	m, _ := categoryModel(t, "Local", "Genres", genreSortFixture)
	if got := keyHint(m, "S"); got != "Sort" {
		t.Errorf("key bar S = %q, want Sort", got)
	}
	az := []string{"Électro", "jazz", "Rock", "Ωdeon"}
	steps := []struct {
		name string
		rows []string
	}{
		{"A–Z", az},
		{"Z–A", []string{"Rock", "jazz", "Électro", "Ωdeon"}},
		{"Most Albums", []string{"Rock", "Électro", "Ωdeon", "jazz"}},
		{"Fewest Albums", []string{"jazz", "Électro", "Ωdeon", "Rock"}},
		{"A–Z", az},
	}
	for i, step := range steps {
		if i > 0 {
			m = libPress(t, m, "j")
			m = shiftS(t, m)
		}
		if got := libRowTitles(m); !slices.Equal(got, step.rows) {
			t.Errorf("%s: rows %q, want %q", step.name, got, step.rows)
		}
		if h := m.libHeaderLine(); !strings.Contains(h, "Genres · "+step.name) {
			t.Errorf("%s: header %q does not name it", step.name, h)
		}
		if f := m.libTop(); f.cursor != 0 || f.scroll != 0 {
			t.Errorf("%s: cursor %d, scroll %d; want the top", step.name, f.cursor, f.scroll)
		}
	}
	m = libEnter(t, m, "Rock")
	if got := libRowTitles(m); len(got) != 3 {
		t.Errorf("Rock opened %q, want its 3 albums", got)
	}
}

// S leaves alone the catalog lists it does not sort: an artist's own
// albums keep their newest-first order, Playlists keep theirs, and an
// empty list's note offers nothing to sort. There S is not offered and
// changes nothing.
func TestSortCategoriesOnlyWhereItApplies(t *testing.T) {
	ozawa := []categoryAlbum{
		{title: "Mahler", artist: "Ozawa", year: 1980},
		{title: "Bartók", artist: "Ozawa", year: 2001},
		{title: "Zemlinsky", artist: "Ozawa", year: 1990},
		{title: "Other", artist: "Abbado", year: 1970},
	}
	newestFirst := []string{"Bartók", "Zemlinsky", "Mahler"}
	cases := map[string]struct {
		model func(t *testing.T) Model
		rows  []string // nil: as they were
	}{
		"Local: an artist's albums": {func(t *testing.T) Model {
			m, _ := categoryModel(t, "Local", "Artists", ozawa)
			return libEnter(t, m, "Ozawa")
		}, newestFirst},
		"Spotify: an artist's albums": {func(t *testing.T) Model {
			m, _ := categoryModel(t, "Spotify", "Artists", ozawa)
			return libEnter(t, m, "Ozawa")
		}, newestFirst},
		"Local: a genre's albums": {func(t *testing.T) Model {
			m, _ := categoryModel(t, "Local", "Genres", genreSortFixture)
			return libEnter(t, m, "Rock")
		}, nil},
		"Local: Artists with no music": {func(t *testing.T) Model {
			m, _ := categoryModel(t, "Local", "Artists", nil)
			return m
		}, nil},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			m := c.model(t)
			if c.rows != nil && !slices.Equal(libRowTitles(m), c.rows) {
				t.Fatalf("rows %q, want %q", libRowTitles(m), c.rows)
			}
			if got := keyHint(m, "S"); got != "" {
				t.Errorf("key bar offers S as %q", got)
			}
			m = libPress(t, m, "j")
			rows, cursor, header := libRowTitles(m), m.libTop().cursor, m.libHeaderLine()
			m = shiftS(t, m)
			if !slices.Equal(libRowTitles(m), rows) || m.libTop().cursor != cursor || m.libHeaderLine() != header {
				t.Errorf("S changed %q at %d to %q at %d, header %q", rows, cursor, libRowTitles(m), m.libTop().cursor, m.libHeaderLine())
			}
		})
	}
}
