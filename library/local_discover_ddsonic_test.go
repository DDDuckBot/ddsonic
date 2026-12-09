package library

// ddsonic (#326): Local → Discover over the real catalog and the real index
// of a synthetic music folder.

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/catalog/sqlite"
	"github.com/bjarneo/cliamp/catalogsync"
	"github.com/bjarneo/cliamp/catalogsync/localsrc"
	"github.com/bjarneo/cliamp/favorites"
)

// localGenresLevel is Local → Discover → Genres.
func localGenresLevel(t *testing.T, local Level) Level {
	t.Helper()
	return child(t, child(t, local, "Discover"), "Genres")
}

type discoverHome struct {
	t     *testing.T
	music string
	store *sqlite.Store
	favs  *favorites.Local
	local Level
}

func newDiscoverHome(t *testing.T, files ...string) *discoverHome {
	t.Helper()
	h := &discoverHome{t: t, music: filepath.Join(t.TempDir(), "Music")}
	if err := os.MkdirAll(h.music, 0o755); err != nil {
		t.Fatal(err)
	}
	h.add(files...)
	store, err := sqlite.Open(context.Background(), filepath.Join(t.TempDir(), "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	h.store = store
	h.favs = favorites.LoadLocalAt(filepath.Join(t.TempDir(), favorites.LocalFile))
	h.local = LocalCatalog(store, nil, h.music, h.favs)
	return h
}

func (h *discoverHome) add(files ...string) {
	h.t.Helper()
	for _, rel := range files {
		path := filepath.Join(h.music, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			h.t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(rel), 0o644); err != nil {
			h.t.Fatal(err)
		}
	}
}

// index is a startup's index of the folder, a little after the last one.
func (h *discoverHome) index() error {
	time.Sleep(3 * time.Millisecond)
	return catalogsync.New(h.store, nil, localsrc.New(h.music, h.store)).Sync(context.Background(), catalog.Local)
}

func (h *discoverHome) mustIndex() {
	h.t.Helper()
	if err := h.index(); err != nil {
		h.t.Fatal(err)
	}
}

func (h *discoverHome) discover(title string) Level {
	h.t.Helper()
	return child(h.t, child(h.t, h.local, "Discover"), title)
}

func TestLocalDiscoverMenu(t *testing.T) {
	h := newDiscoverHome(t)
	if got := titles(load(t, child(t, h.local, "Discover"))); !slices.Equal(got, []string{"Genres", "Surprise Me"}) {
		t.Errorf("Discover = %q", got)
	}
	if got := titles(load(t, h.discover("Surprise Me"))); !slices.Equal(got, []string{"Random Album", "Random Track", "Random Favorite Album", "Random Favorite Track"}) {
		t.Errorf("Surprise Me = %q", got)
	}
	// Without Local's favorites, there are none to draw from.
	noFavs := LocalCatalog(h.store, nil, h.music, nil)
	if got := titles(load(t, child(t, child(t, noFavs, "Discover"), "Surprise Me"))); !slices.Equal(got, []string{"Random Album", "Random Track"}) {
		t.Errorf("Surprise Me without favorites = %q", got)
	}
	// Genres is the list Local's menu had: sorted by S, reloaded by an index.
	g := localGenresLevel(t, h.local)
	if _, ok := g.(SortableLevel); !ok || g.Title() != "Genres" {
		t.Errorf("Genres is %T %q", g, g.Title())
	}
	if cl, ok := g.(CatalogLevel); !ok || cl.CatalogProvider() != catalog.Local {
		t.Errorf("Genres is not a local catalog level")
	}
}

// Surprise Me draws when a row opens and shows what it drew; nothing
// plays until Enter. Opening the row again draws afresh.
func TestLocalSurpriseMe(t *testing.T) {
	h := newDiscoverHome(t, "A/Alpha/01 a.flac", "B/Beta/01 b.flac", "C/Gamma/01 c.flac", "D/Delta/01 d.flac")
	for _, row := range []string{"Random Album", "Random Track"} {
		l := child(t, h.discover("Surprise Me"), row)
		if got := titles(load(t, l)); len(got) != 1 || !strings.HasPrefix(got[0], "Indexing your music") {
			t.Errorf("%s before the first index = %q", row, got)
		}
		if _, ok := l.(CatalogLevel); ok {
			t.Errorf("%s is reloaded by an index, which would draw again under the cursor", row)
		}
	}
	h.mustIndex()
	if err := os.Remove(filepath.Join(h.music, "D/Delta/01 d.flac")); err != nil {
		t.Fatal(err)
	}
	h.mustIndex() // Delta is gone

	drawn := map[string]bool{}
	for range 60 {
		rows := load(t, child(t, h.discover("Surprise Me"), "Random Album"))
		if len(rows) != 1 || rows[0].Open == nil || rows[0].Track != nil || rows[0].Play != nil || rows[0].LocalFavorite == nil {
			t.Fatalf("Random Album = %+v, want one album row that opens", rows)
		}
		drawn[rows[0].Title] = true
		tracks := load(t, child(t, h.discover("Surprise Me"), "Random Track"))
		if len(tracks) != 1 || tracks[0].Track == nil || tracks[0].LocalFavorite == nil {
			t.Fatalf("Random Track = %+v, want one track row", tracks)
		}
		if _, err := os.Stat(tracks[0].Track.Path); err != nil {
			t.Fatalf("drew a track that is not there: %v", err)
		}
	}
	if len(drawn) < 2 || drawn["Delta"] {
		t.Errorf("drawn albums = %v, want several, never Delta", drawn)
	}

	// Favorites: none yet, then one there and one gone.
	if got := titles(load(t, child(t, h.discover("Surprise Me"), "Random Favorite Album"))); !slices.Equal(got, []string{"No favorite albums yet. Press f on an album to add it."}) {
		t.Errorf("no favorite albums = %q", got)
	}
	if got := titles(load(t, child(t, h.discover("Surprise Me"), "Random Favorite Track"))); !slices.Equal(got, []string{"No favorite tracks yet. Press f on a track to add it."}) {
		t.Errorf("no favorite tracks = %q", got)
	}
	gamma := filepath.Join(h.music, "C/Gamma")
	for _, it := range []favorites.LocalItem{
		{Kind: favorites.LocalAlbum, ID: gamma + "\x00gamma", Title: "Gamma"},
		{Kind: favorites.LocalAlbum, ID: filepath.Join(h.music, "D/Delta") + "\x00delta", Title: "Delta"},
		{Kind: favorites.LocalTrack, ID: filepath.Join(gamma, "01 c.flac"), Title: "c"},
		{Kind: favorites.LocalTrack, ID: filepath.Join(h.music, "D/Delta/01 d.flac"), Title: "d"},
	} {
		if _, err := h.favs.Toggle(it); err != nil {
			t.Fatal(err)
		}
	}
	for range 20 {
		if got := titles(load(t, child(t, h.discover("Surprise Me"), "Random Favorite Album"))); !slices.Equal(got, []string{"Gamma"}) {
			t.Fatalf("Random Favorite Album = %q, want Gamma, never the missing Delta", got)
		}
		rows := load(t, child(t, h.discover("Surprise Me"), "Random Favorite Track"))
		if len(rows) != 1 || rows[0].Track == nil || rows[0].Track.Path != filepath.Join(gamma, "01 c.flac") {
			t.Fatalf("Random Favorite Track = %+v, want Gamma's track", rows)
		}
	}
	// Only missing favorites: says so.
	for _, it := range []favorites.LocalItem{{Kind: favorites.LocalAlbum, ID: gamma + "\x00gamma"}, {Kind: favorites.LocalTrack, ID: filepath.Join(gamma, "01 c.flac")}} {
		if _, err := h.favs.Toggle(it); err != nil {
			t.Fatal(err)
		}
	}
	if got := titles(load(t, child(t, h.discover("Surprise Me"), "Random Favorite Album"))); !slices.Equal(got, []string{"None of your favorite albums is in the library now."}) {
		t.Errorf("only missing favorite albums = %q", got)
	}
	if got := titles(load(t, child(t, h.discover("Surprise Me"), "Random Favorite Track"))); !slices.Equal(got, []string{"None of your favorite tracks is in the library now."}) {
		t.Errorf("only missing favorite tracks = %q", got)
	}
}

// An index with no music says so in Surprise Me as in Albums.
func TestLocalSurpriseMeEmptyLibrary(t *testing.T) {
	h := newDiscoverHome(t)
	if err := catalogsync.New(h.store, nil, localsrc.NewDefault(h.music, h.store)).Sync(context.Background(), catalog.Local); err != nil {
		t.Fatal(err)
	}
	for _, row := range []string{"Random Album", "Random Track"} {
		if got := titles(load(t, child(t, h.discover("Surprise Me"), row))); !slices.Equal(got, []string{"No music found in " + h.music}) {
			t.Errorf("%s of an empty library = %q", row, got)
		}
	}
}
