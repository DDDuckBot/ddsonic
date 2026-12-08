package favorites

// ddsonic: Local Music favorites (#324). The store must keep what it holds
// across restarts and never lose it to storage that is briefly unavailable.

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func localIDs(t *testing.T, l *Local, kind LocalKind) []string {
	t.Helper()
	items, err := l.Items(kind)
	if err != nil {
		t.Fatalf("items(%s): %v", kind, err)
	}
	var ids []string
	for _, it := range items {
		ids = append(ids, it.ID)
	}
	return ids
}

func TestLocalFavoritesPersistTracksAndAlbumsApart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "local_favorites.toml")
	l := LoadLocalAt(path)
	// An album's identity holds its folder and a NUL before its title.
	album := LocalItem{Kind: LocalAlbum, ID: "/m/Holst/Planets\x00the planets", Title: "The Planets", Artist: "Holst"}
	track := LocalItem{Kind: LocalTrack, ID: "/m/Holst/Planets/01 Mars = \"war\" #1.flac", Title: "Mars", Artist: "Holst"}
	for _, it := range []LocalItem{track, album} {
		if on, err := l.Toggle(it); err != nil || !on {
			t.Fatalf("toggle %v = %v, %v; want favorited", it, on, err)
		}
	}
	if !l.Contains(LocalTrack, track.ID) || l.Contains(LocalAlbum, track.ID) || !l.Contains(LocalAlbum, album.ID) {
		t.Fatal("a track and an album with their kinds must be told apart")
	}

	// A restart reads both back, with what they showed.
	again := LoadLocalAt(path)
	if got := localIDs(t, again, LocalTrack); !slices.Equal(got, []string{track.ID}) {
		t.Errorf("tracks after restart = %q", got)
	}
	items, _ := again.Items(LocalAlbum)
	if len(items) != 1 || items[0] != album {
		t.Errorf("albums after restart = %+v, want %+v", items, album)
	}

	// Unfavoriting removes only that one.
	if on, err := again.Toggle(track); err != nil || on {
		t.Fatalf("second toggle = %v, %v; want unfavorited", on, err)
	}
	if got := localIDs(t, LoadLocalAt(path), LocalTrack); len(got) != 0 {
		t.Errorf("tracks after unfavorite = %q", got)
	}
	if got := localIDs(t, LoadLocalAt(path), LocalAlbum); !slices.Equal(got, []string{album.ID}) {
		t.Errorf("albums after unfavoriting a track = %q", got)
	}
}

// A toggle applies this instance's intent to the file as it is now: a
// favorite another ddsonic saved meanwhile stays.
func TestLocalFavoritesKeepAnotherInstancesSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "local_favorites.toml")
	a, b := LoadLocalAt(path), LoadLocalAt(path)
	if _, err := a.Toggle(LocalItem{Kind: LocalTrack, ID: "/m/a.flac", Title: "A"}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Toggle(LocalItem{Kind: LocalTrack, ID: "/m/b.flac", Title: "B"}); err != nil {
		t.Fatal(err)
	}
	if got := localIDs(t, LoadLocalAt(path), LocalTrack); !slices.Equal(got, []string{"/m/a.flac", "/m/b.flac"}) {
		t.Errorf("tracks = %q, want both instances' favorites", got)
	}
}

// Storage that cannot be read is an error, never an empty list, and a
// toggle while it is unreadable writes nothing; once it reads again the
// favorites are all there.
func TestLocalFavoritesSurviveUnreadableStorage(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "local_favorites.toml")
	saved := LoadLocalAt(path)
	for _, id := range []string{"/m/a.flac", "/m/b.flac"} {
		if _, err := saved.Toggle(LocalItem{Kind: LocalTrack, ID: id, Title: id}); err != nil {
			t.Fatal(err)
		}
	}
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	// Unreadable at start: a directory stands where the file was (a read
	// error that holds for any user, root included).
	if err := os.Rename(path, path+".away"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	l := LoadLocalAt(path)
	if items, err := l.Items(LocalTrack); err == nil {
		t.Fatalf("unreadable favorites listed %+v with no error", items)
	}
	if _, err := l.Toggle(LocalItem{Kind: LocalTrack, ID: "/m/c.flac", Title: "C"}); err == nil {
		t.Fatal("a toggle over unreadable favorites succeeded")
	}
	if fi, err := os.Stat(path); err != nil || !fi.IsDir() {
		t.Fatalf("the unreadable path was replaced: %v, %v", fi, err)
	}

	// Readable again: the same store lists every favorite.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".away", path); err != nil {
		t.Fatal(err)
	}
	if got := localIDs(t, l, LocalTrack); !slices.Equal(got, []string{"/m/a.flac", "/m/b.flac"}) {
		t.Errorf("tracks once readable = %q", got)
	}

	// Unreadable after a good start: the store keeps its favorites, and a
	// failed save changes nothing, in memory or on disk.
	if err := os.Rename(path, path+".away"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Toggle(LocalItem{Kind: LocalTrack, ID: "/m/a.flac"}); err == nil {
		t.Fatal("an unfavorite over unreadable favorites succeeded")
	}
	if !l.Contains(LocalTrack, "/m/a.flac") {
		t.Error("a failed unfavorite dropped the favorite from memory")
	}
	if got := localIDs(t, l, LocalTrack); len(got) != 2 {
		t.Errorf("tracks while unreadable = %q, want the two kept", got)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".away", path); err != nil {
		t.Fatal(err)
	}
	if now, err := os.ReadFile(path); err != nil || string(now) != string(original) {
		t.Errorf("favorites file changed: %q, %v", now, err)
	}
}

// Entries without an identity, unknown sections and repeats are skipped;
// a missing title shows the identity's last part.
func TestLocalFavoritesParseLeniently(t *testing.T) {
	path := filepath.Join(t.TempDir(), "local_favorites.toml")
	data := "# kept by hand\n[[track]]\nid = \"/m/a.flac\"\n\n[[track]]\ntitle = \"no id\"\n\n[[playlist]]\nid = \"x\"\n\n[[track]]\nid = \"/m/a.flac\"\ntitle = \"again\"\n\n[[album]]\nid = \"/m/B\\x00b\"\ntitle = \"B\"\n"
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	l := LoadLocalAt(path)
	tracks, err := l.Items(LocalTrack)
	if err != nil || len(tracks) != 1 || tracks[0].ID != "/m/a.flac" || tracks[0].Title != "a.flac" {
		t.Errorf("tracks = %+v, %v", tracks, err)
	}
	if got := localIDs(t, l, LocalAlbum); !slices.Equal(got, []string{"/m/B\x00b"}) {
		t.Errorf("albums = %q", got)
	}
}
