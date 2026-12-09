package library

// ddsonic: Local → Favorites (#324), from a real index of a synthetic music
// folder: favorites keep their identity across rescans, an unmounted
// folder, a deleted file and a restart, and play through the catalog's own
// rows. Nothing here reaches the network.

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/catalog/sqlite"
	"github.com/bjarneo/cliamp/catalogsync"
	"github.com/bjarneo/cliamp/catalogsync/localsrc"
	"github.com/bjarneo/cliamp/favorites"
)

type localFavLib struct {
	t     *testing.T
	dir   string
	store *sqlite.Store
	eng   *catalogsync.Engine
	path  string // the favorites file, in a config folder apart from the music
	favs  *favorites.Local
}

func newLocalFavLib(t *testing.T) *localFavLib {
	t.Helper()
	store, err := sqlite.Open(context.Background(), filepath.Join(t.TempDir(), "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	l := &localFavLib{t: t, dir: filepath.Join(t.TempDir(), "Music"), store: store}
	l.eng = catalogsync.New(store, nil, localsrc.New(l.dir, store))
	l.path = filepath.Join(t.TempDir(), favorites.LocalFile)
	l.favs = favorites.LoadLocalAt(l.path)
	return l
}

// write creates a synthetic audio file: no tags, so the index names it by
// its file and its album by its folder.
func (l *localFavLib) write(rel, content string) {
	l.t.Helper()
	path := filepath.Join(l.dir, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		l.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		l.t.Fatal(err)
	}
}

func (l *localFavLib) sync() error {
	return l.eng.Sync(context.Background(), catalog.Local)
}

func (l *localFavLib) local() Level {
	l.t.Helper()
	return child(l.t, Root(Sources{Catalog: l.store, MusicDir: l.dir, LocalFavorites: l.favs}), "Local")
}

// musicTree fingerprints every file under the music folder: its bytes,
// mode and modification time, and the folders themselves.
func (l *localFavLib) musicTree() map[string]string {
	l.t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(l.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		sum := ""
		if !d.IsDir() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			sum = fmt.Sprintf("%x", sha256.Sum256(data))
		}
		out[path] = info.Mode().String() + info.ModTime().String() + sum
		return nil
	})
	if err != nil {
		l.t.Fatal(err)
	}
	return out
}

func rowWithPath(t *testing.T, rows []Entry, path string) Entry {
	t.Helper()
	for _, e := range rows {
		if e.Track != nil && e.Track.Path == path {
			return e
		}
	}
	t.Fatalf("no track row playing %s in %+v", path, rows)
	return Entry{}
}

func rowTitled(t *testing.T, rows []Entry, title string) Entry {
	t.Helper()
	for _, e := range rows {
		if e.Title == title {
			return e
		}
	}
	t.Fatalf("no row %q in %v", title, titles(rows))
	return Entry{}
}

func TestLocalFavoritesKeepTheirIdentity(t *testing.T) {
	ctx := context.Background()
	l := newLocalFavLib(t)
	l.write("Holst/The Planets/01 Mars.mp3", "mars")
	l.write("Holst/The Planets/02 Venus.mp3", "venus")
	l.write("Ravel/Bolero/01 Bolero.mp3", "bolero")
	if err := l.sync(); err != nil {
		t.Fatal(err)
	}
	mars := filepath.Join(l.dir, "Holst/The Planets/01 Mars.mp3")
	venus := filepath.Join(l.dir, "Holst/The Planets/02 Venus.mp3")

	// Local opens on Favorites, then its other lists in their order.
	if got, want := titles(load(t, l.local())), []string{"Favorites", "Albums", "Artists", "Discover", "Folders"}; !slices.Equal(got, want) {
		t.Fatalf("Local = %v, want %v", got, want)
	}
	if got := titles(load(t, child(t, l.local(), "Favorites"))); !slices.Equal(got, []string{"Tracks", "Albums"}) {
		t.Fatalf("Local → Favorites = %v, want Tracks, Albums", got)
	}

	// The album and track rows of Local's lists name what f favorites.
	albumRow := rowTitled(t, load(t, child(t, l.local(), "Albums")), "The Planets")
	if albumRow.LocalFavorite == nil || albumRow.LocalFavorite.Kind != favorites.LocalAlbum || albumRow.LocalFavorite.Title != "The Planets" {
		t.Fatalf("album row's favorite = %+v", albumRow.LocalFavorite)
	}
	marsRow := rowWithPath(t, load(t, albumRow.Open), mars)
	if marsRow.LocalFavorite == nil || marsRow.LocalFavorite.Kind != favorites.LocalTrack || marsRow.LocalFavorite.ID != mars {
		t.Fatalf("track row's favorite = %+v", marsRow.LocalFavorite)
	}

	before := l.musicTree()
	for _, it := range []*favorites.LocalItem{marsRow.LocalFavorite, albumRow.LocalFavorite} {
		if on, err := l.favs.Toggle(*it); err != nil || !on {
			t.Fatalf("favorite %+v = %v, %v", it, on, err)
		}
	}
	if after := l.musicTree(); !mapsEqual(before, after) {
		t.Fatal("favoriting changed the music folder")
	}

	// wantFavorites checks Favorites as the listener sees it: Mars a
	// playable catalog track, The Planets an album opening its tracks.
	wantFavorites := func(when string, albumTracks int) {
		t.Helper()
		tracks := load(t, child(t, child(t, l.local(), "Favorites"), "Tracks"))
		if len(tracks) != 1 {
			t.Fatalf("%s: Favorites → Tracks = %+v", when, tracks)
		}
		row := rowWithPath(t, tracks, mars)
		if row.LocalFavorite == nil || row.LocalFavorite.ID != mars || row.Play != nil {
			t.Errorf("%s: favorite track row = %+v", when, row)
		}
		albums := load(t, child(t, child(t, l.local(), "Favorites"), "Albums"))
		if got := titles(albums); !slices.Equal(got, []string{"The Planets"}) {
			t.Fatalf("%s: Favorites → Albums = %v", when, got)
		}
		if albums[0].Open == nil || albums[0].LocalFavorite == nil {
			t.Fatalf("%s: favorite album row = %+v", when, albums[0])
		}
		if got := load(t, albums[0].Open); len(got) != albumTracks {
			t.Errorf("%s: The Planets opens %d tracks, want %d", when, len(got), albumTracks)
		}
	}
	wantFavorites("favorited", 2)

	// An ordinary refresh: a new file, a touched one, an unchanged rescan.
	l.write("Ravel/Bolero/02 Pavane.mp3", "pavane")
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(venus, later, later); err != nil {
		t.Fatal(err)
	}
	if err := l.sync(); err != nil {
		t.Fatal(err)
	}
	if err := l.sync(); err != nil {
		t.Fatal(err)
	}
	wantFavorites("after a refresh", 2)

	// A restart reads the same favorites.
	l.favs = favorites.LoadLocalAt(l.path)
	wantFavorites("after a restart", 2)

	// The music folder unavailable (an unmounted drive): the sync fails,
	// the index stays, and Favorites with it.
	if err := os.Rename(l.dir, l.dir+".unmounted"); err != nil {
		t.Fatal(err)
	}
	if err := l.sync(); err == nil {
		t.Fatal("a sync of a missing folder succeeded")
	}
	wantFavorites("music folder missing", 2)
	if err := os.Rename(l.dir+".unmounted", l.dir); err != nil {
		t.Fatal(err)
	}

	// A favorite whose file is gone stays, marked, until f removes it.
	if err := os.Remove(mars); err != nil {
		t.Fatal(err)
	}
	if err := l.sync(); err != nil {
		t.Fatal(err)
	}
	tracks := load(t, child(t, child(t, l.local(), "Favorites"), "Tracks"))
	if len(tracks) != 1 || tracks[0].Track != nil || tracks[0].Detail != NotInLibrary || tracks[0].LocalFavorite == nil ||
		tracks[0].LocalFavorite.ID != mars || tracks[0].Play == nil {
		t.Fatalf("Favorites → Tracks with Mars deleted = %+v", tracks)
	}
	if _, err := tracks[0].Play(ctx); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("Enter on a missing favorite = %v, want not in the library", err)
	}
	if !l.favs.Contains(favorites.LocalTrack, mars) {
		t.Error("the sync dropped Mars from the favorites")
	}
	l.favs = favorites.LoadLocalAt(l.path)
	if !l.favs.Contains(favorites.LocalTrack, mars) {
		t.Error("Mars is no longer saved")
	}

	// The album's last file gone: the album row stays, marked.
	if err := os.Remove(venus); err != nil {
		t.Fatal(err)
	}
	if err := l.sync(); err != nil {
		t.Fatal(err)
	}
	albums := load(t, child(t, child(t, l.local(), "Favorites"), "Albums"))
	if len(albums) != 1 || albums[0].Title != "The Planets" || albums[0].Detail != NotInLibrary || albums[0].Open != nil || albums[0].Play == nil {
		t.Fatalf("Favorites → Albums with The Planets gone = %+v", albums)
	}

	// Files back: both are playable catalog rows again, as they were.
	l.write("Holst/The Planets/01 Mars.mp3", "mars")
	l.write("Holst/The Planets/02 Venus.mp3", "venus")
	if err := l.sync(); err != nil {
		t.Fatal(err)
	}
	wantFavorites("files restored", 2)
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// Favorites → Albums sorts as Local → Albums does, and opens Album A–Z,
// a missing album among the rest; Tracks lists the newest favorite first.
func TestLocalFavoritesOrder(t *testing.T) {
	l := newLocalFavLib(t)
	l.write("b/Zeta/1.mp3", "z")
	l.write("a/Alpha/1.mp3", "a")
	l.write("c/Mu/1.mp3", "m")
	if err := l.sync(); err != nil {
		t.Fatal(err)
	}
	for _, title := range []string{"Zeta", "Mu", "Alpha"} {
		row := rowTitled(t, load(t, child(t, l.local(), "Albums")), title)
		if _, err := l.favs.Toggle(*row.LocalFavorite); err != nil {
			t.Fatal(err)
		}
	}
	gone := favorites.LocalItem{Kind: favorites.LocalAlbum, ID: filepath.Join(l.dir, "d/Beta") + "\x00beta", Title: "Beta"}
	if _, err := l.favs.Toggle(gone); err != nil {
		t.Fatal(err)
	}
	albums := child(t, child(t, l.local(), "Favorites"), "Albums")
	if got := titles(load(t, albums)); !slices.Equal(got, []string{"Alpha", "Beta", "Mu", "Zeta"}) {
		t.Errorf("Favorites → Albums = %v, want Album A–Z", got)
	}
	s, ok := albums.(SortableLevel)
	local, _ := child(t, l.local(), "Albums").(SortableLevel)
	if !ok || local == nil || !slices.Equal(s.Sorts(), local.Sorts()) || s.Ranking() != local.Ranking() {
		t.Errorf("Favorites → Albums sorts %v, want Local → Albums' sorts", s)
	}
	if _, ok := albums.(CatalogLevel); !ok {
		t.Error("Favorites → Albums is not reread when the index changes")
	}

	for _, rel := range []string{"a/Alpha/1.mp3", "c/Mu/1.mp3"} {
		if _, err := l.favs.Toggle(favorites.LocalItem{Kind: favorites.LocalTrack, ID: filepath.Join(l.dir, rel), Title: rel}); err != nil {
			t.Fatal(err)
		}
	}
	tracks := load(t, child(t, child(t, l.local(), "Favorites"), "Tracks"))
	if len(tracks) != 2 || tracks[0].Track.Path != filepath.Join(l.dir, "c/Mu/1.mp3") {
		t.Errorf("Favorites → Tracks = %+v, want the newest favorite first", tracks)
	}
}

// Without the store, or without the catalog the favorites play through,
// Local offers no Favorites.
func TestLocalFavoritesNeedTheStoreAndTheCatalog(t *testing.T) {
	l := newLocalFavLib(t)
	l.write("a/A/1.mp3", "a")
	if err := l.sync(); err != nil {
		t.Fatal(err)
	}
	noStore := child(t, Root(Sources{Catalog: l.store, MusicDir: l.dir}), "Local")
	if got := titles(load(t, noStore)); slices.Contains(got, "Favorites") {
		t.Errorf("Local without the store = %v", got)
	}
	live := child(t, Root(Sources{Local: &fakeProvider{name: "Local"}, LocalFavorites: l.favs}), "Local")
	if got := titles(load(t, live)); slices.Contains(got, "Favorites") {
		t.Errorf("Local without the catalog = %v", got)
	}
	// Spotify and Radio rows never carry a local favorite.
	for _, e := range load(t, child(t, Root(Sources{Radio: &fakeProvider{name: "Radio"}, LocalFavorites: l.favs}), "Radio")) {
		if e.LocalFavorite != nil {
			t.Errorf("Radio row %q carries a local favorite", e.Title)
		}
	}
}

// Unreadable favorites are the list's error, never an empty list.
func TestLocalFavoritesUnreadableIsAnError(t *testing.T) {
	l := newLocalFavLib(t)
	l.write("a/A/1.mp3", "a")
	if err := l.sync(); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(l.path, 0o700); err != nil {
		t.Fatal(err)
	}
	l.favs = favorites.LoadLocalAt(l.path)
	for _, list := range []string{"Tracks", "Albums"} {
		if rows, err := child(t, child(t, l.local(), "Favorites"), list).Load(context.Background()); err == nil {
			t.Errorf("unreadable Favorites → %s = %+v with no error", list, rows)
		}
	}
}
