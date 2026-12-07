package library

// ddsonic: All Music was retired (#28). Music lists each source on its own
// and Search; nothing lists every source's albums or artists together. What
// it shared stays: Search is still the catalog's search of every source and
// rereads after any sync, and each source's own Albums still opens its rows
// and sorts with o.

import (
	"slices"
	"testing"

	"github.com/bjarneo/cliamp/catalog"
)

func TestMusicHasNoAllMusic(t *testing.T) {
	cat, live, _ := newCatalogFixture()
	cat.albums = append(cat.albums, catalog.Album{ID: 40, Ref: lref3(catalog.Local, "/m/c"), Title: "Cached", Artist: "Holst", Year: 1990})
	cat.albumTracks[40] = []catalog.Track{{ID: 41, Title: "Local track", AlbumID: 40, PlayableURI: "/m/c/1.flac"}}
	root := Root(Sources{Spotify: live, Local: &fakeProvider{name: "Local"}, Radio: &fakeProvider{name: "Radio"},
		MusicDir: "/m", Catalog: cat, Synced: spotifySynced(live), Sounds: true})
	if got, want := titles(load(t, root)), []string{"Spotify", "Local", "Radio", "Sounds", "Search"}; !slices.Equal(got, want) {
		t.Fatalf("Music = %v, want %v", got, want)
	}

	// Search is the catalog's, of every source, and so rereads after any
	// source's sync.
	search := child(t, root, "Search")
	if _, ok := search.(SearchLevel); !ok {
		t.Fatalf("Search is %T, not the catalog's search", search)
	}
	if cl, ok := search.(CatalogLevel); !ok || cl.CatalogProvider() != "" {
		t.Error("Search is not a catalog level of every source")
	}

	// Each source's Albums is its own, opens its own rows and sorts with S.
	// (The fake catalog lists every album to every source, so rows are
	// picked by catalog ID.)
	for _, tt := range []struct{ source, provider, id, path string }{
		{"Spotify", catalog.Spotify, "1", "spotify:track:t10"},
		{"Local", catalog.Local, "40", "/m/c/1.flac"},
	} {
		albums := child(t, child(t, root, tt.source), "Albums")
		if cl, ok := albums.(CatalogLevel); !ok || cl.CatalogProvider() != tt.provider {
			t.Errorf("%s Albums is not %s's catalog level", tt.source, tt.provider)
		}
		if sl, ok := albums.(SortableLevel); !ok {
			t.Errorf("%s Albums cannot be sorted", tt.source)
		} else if got := SortName(sl, NextSort(sl, OpeningSort(sl))); got != "Album Z–A" {
			t.Errorf("%s Albums S = %q, want Album Z–A", tt.source, got)
		}
		rows := load(t, albums)
		i := slices.IndexFunc(rows, func(e Entry) bool { return e.ID == tt.id })
		if i < 0 {
			t.Fatalf("%s Albums has no album %s", tt.source, tt.id)
		}
		if tracks := load(t, rows[i].Open); len(tracks) == 0 || tracks[0].Track == nil || tracks[0].Track.Path != tt.path {
			t.Errorf("%s album %s opens %+v, want its own track %s", tt.source, tt.id, tracks, tt.path)
		}
	}
}

// A second synced source is listed by itself too.
func TestSyncedSourcesHaveNoAllMusic(t *testing.T) {
	cat, live, _ := newCatalogFixture()
	beta := SyncedSource{Provider: "beta", Title: "Beta Music", Player: live, Collections: []string{catalog.CollectionPlaylists}}
	got := titles(load(t, Root(Sources{Spotify: live, Catalog: cat, Synced: []SyncedSource{spotifySource(live), beta}})))
	if want := []string{"Spotify", "Beta Music", "Search"}; !slices.Equal(got, want) {
		t.Errorf("Music = %v, want %v", got, want)
	}
}
