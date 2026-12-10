package model

// ddsonic: f favorites and unfavorites Local's tracks and albums (#324),
// from a real index of a synthetic folder through the library's screen.

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/catalog/sqlite"
	"github.com/bjarneo/cliamp/catalogsync"
	"github.com/bjarneo/cliamp/catalogsync/localsrc"
	"github.com/bjarneo/cliamp/favorites"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/playlist"
)

// newLocalFavModel is Music → Local over a real index of a folder holding
// one album, The Planets, of two files, with the favorites at path.
func newLocalFavModel(t *testing.T) (Model, *favorites.Local, string) {
	t.Helper()
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "Music")
	for _, rel := range []string{"Holst/The Planets/01 Mars.mp3", "Holst/The Planets/02 Venus.mp3"} {
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(rel), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	if err := catalogsync.New(store, nil, localsrc.New(dir, store)).Sync(ctx, catalog.Local); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), favorites.LocalFile)
	favs := favorites.LoadLocalAt(path)
	m := Model{player: &playbackFakeEngine{}, playlist: playlist.New(), plVisible: 10}
	m.SetLocalFavorites(favs)
	m.SetLibrary(library.Root(library.Sources{Catalog: store, MusicDir: dir, LocalFavorites: favs}))
	return sized(m, 100, 30), favs, path
}

func TestFavoriteKeyTogglesLocalTracksAndAlbums(t *testing.T) {
	m, favs, path := newLocalFavModel(t)
	m = openRow(t, m, "Local")
	m = openRow(t, m, "Albums")
	libSelect(t, &m, "The Planets")
	if got := favKeyHint(m); got != "Favorite" {
		t.Fatalf("f on an album = %q, want Favorite", got)
	}

	m = libPress(t, m, "f")
	wantView(t, "album favorited", m, []string{"Favorited album: The Planets"})
	if got := favKeyHint(m); got != "Unfavorite" {
		t.Errorf("f on a favorite album = %q, want Unfavorite", got)
	}
	album := m.libTop().entries[m.libTop().cursor].LocalFavorite
	if album == nil || !favorites.LoadLocalAt(path).Contains(favorites.LocalAlbum, album.ID) {
		t.Fatal("the album was not saved")
	}

	// A track of the album.
	m = pressAll(t, m, "enter")
	track := m.libTop().entries[0]
	if track.LocalFavorite == nil {
		t.Fatalf("track row %+v names no favorite", track)
	}
	if got := favKeyHint(m); got != "Favorite" {
		t.Fatalf("f on a track = %q", got)
	}
	m = libPress(t, m, "f")
	wantView(t, "track favorited", m, []string{"Favorited track: " + track.LocalFavorite.Title})

	// Both appear in Local → Favorites, and f there removes them.
	m = pressAll(t, m, "esc", "esc")
	m = openRow(t, m, "Favorites")
	m = openRow(t, m, "Tracks")
	if rows := m.libTop().entries; len(rows) != 1 || rows[0].Track == nil || rows[0].Track.Path != track.Track.Path {
		t.Fatalf("Favorites → Tracks = %+v", rows)
	}
	m = libPress(t, m, "f")
	wantView(t, "track removed", m, []string{"Removed track: " + track.LocalFavorite.Title})
	if favs.Contains(favorites.LocalTrack, track.LocalFavorite.ID) {
		t.Error("the track is still a favorite")
	}
	if rows := m.libTop().entries; len(rows) != 1 || rows[0].Track != nil || rows[0].LocalFavorite != nil {
		t.Errorf("Favorites → Tracks after removing the last = %+v, want the hint row alone", rows)
	}
	if got := favKeyHint(m); got != "" {
		t.Errorf("f on the hint row = %q, want none", got)
	}

	m = pressAll(t, m, "esc")
	m = openRow(t, m, "Albums")
	if got := libRowTitles(m); len(got) != 1 || got[0] != "The Planets" {
		t.Fatalf("Favorites → Albums = %v", got)
	}
	m = libPress(t, m, "f")
	wantView(t, "album removed", m, []string{"Removed album: The Planets"})
}

// A save that fails says so and changes nothing.
func TestFavoriteKeyReportsAFailedLocalSave(t *testing.T) {
	m, favs, path := newLocalFavModel(t)
	if err := os.Mkdir(path, 0o700); err != nil { // unreadable: a folder where the file goes
		t.Fatal(err)
	}
	m = openRow(t, m, "Local")
	m = openRow(t, m, "Albums")
	libSelect(t, &m, "The Planets")
	m = libPress(t, m, "f")
	wantView(t, "failed save", m, []string{"Favorite save failed"})
	if favs.Contains(favorites.LocalAlbum, m.libTop().entries[m.libTop().cursor].LocalFavorite.ID) {
		t.Error("a failed save favorited the album")
	}
	if got := favKeyHint(m); got != "Favorite" {
		t.Errorf("f after a failed save = %q, want Favorite", got)
	}
}

// f on a Local row with no store does nothing and offers nothing.
func TestFavoriteKeyWithoutLocalFavorites(t *testing.T) {
	m, _, _ := newLocalFavModel(t)
	m.localFavs = nil
	m = openRow(t, m, "Local")
	m = openRow(t, m, "Albums")
	libSelect(t, &m, "The Planets")
	if got := favKeyHint(m); got != "" {
		t.Errorf("f without the store = %q", got)
	}
	if _, cmd := pressKey(m, "f"); cmd != nil {
		t.Error("f without the store started a save")
	}
}
