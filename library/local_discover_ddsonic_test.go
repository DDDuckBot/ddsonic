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

func (h *discoverHome) recent() []string {
	h.t.Helper()
	return titles(load(h.t, h.discover("Recently Added")))
}

func TestLocalDiscoverMenu(t *testing.T) {
	h := newDiscoverHome(t)
	if got := titles(load(t, child(t, h.local, "Discover"))); !slices.Equal(got, []string{"Genres", "Recently Added", "Surprise Me"}) {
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

// Recently Added lists the albums that joined after the first index,
// latest first; a rescan, a retag, another disc and storage that is not
// there keep each album's place; no album is dated by its files.
func TestLocalRecentlyAdded(t *testing.T) {
	h := newDiscoverHome(t, "Holst/The Planets/01 Mars.flac", "Holst/The Planets/02 Venus.flac", "Ravel/Boléro/01 Boléro.flac")
	if got := h.recent(); len(got) != 1 || !strings.HasPrefix(got[0], "Indexing your music") {
		t.Errorf("before the first index = %q", got)
	}
	h.mustIndex()
	if got := h.recent(); !slices.Equal(got, []string{"No albums have joined your music since it was first indexed."}) {
		t.Errorf("after the first index = %q", got)
	}
	h.add("Bach/Goldberg Variations/CD2/01 Aria da capo.flac", "Bach/Goldberg Variations/CD1/01 Aria.flac")
	h.mustIndex()
	h.add("Mahler/Symphony No. 5/01 Trauermarsch.flac")
	h.mustIndex()
	want := []string{"Symphony No. 5", "Goldberg Variations"}
	if got := h.recent(); !slices.Equal(got, want) {
		t.Fatalf("recently added = %q, want %q", got, want)
	}
	// An album opens as in Albums: its discs and tracks in order.
	rows := load(t, h.discover("Recently Added"))
	if rows[1].Open == nil || rows[1].Track != nil || rows[1].Play != nil {
		t.Fatalf("an album row plays or does not open: %+v", rows[1])
	}
	var paths []string
	for _, e := range load(t, rows[1].Open) {
		paths = append(paths, strings.TrimPrefix(e.Track.Path, h.music+"/"))
	}
	if !slices.Equal(paths, []string{"Bach/Goldberg Variations/CD1/01 Aria.flac", "Bach/Goldberg Variations/CD2/01 Aria da capo.flac"}) {
		t.Errorf("Goldberg's tracks = %q", paths)
	}
	if nl, ok := h.discover("Recently Added").(NotedLevel); !ok || len(nl.Note(false)) == 0 {
		t.Error("Recently Added does not say what it lists")
	}

	// A rescan, a changed file (retagged), and a new track of an album
	// already there keep the order: nothing is newly added.
	h.mustIndex()
	if err := os.WriteFile(filepath.Join(h.music, "Holst/The Planets/01 Mars.flac"), []byte("retagged, longer"), 0o644); err != nil {
		t.Fatal(err)
	}
	h.add("Bach/Goldberg Variations/CD1/02 Variatio 1.flac")
	h.mustIndex()
	if got := h.recent(); !slices.Equal(got, want) {
		t.Errorf("after a rescan, a retag and another track = %q", got)
	}

	// The music folder unmounted (missing) and back, and empty (an empty
	// mount point) and back: the index is kept, and nothing is new.
	away := filepath.Join(t.TempDir(), "away")
	if err := os.Rename(h.music, away); err != nil {
		t.Fatal(err)
	}
	if err := h.index(); err == nil {
		t.Error("an index of a missing folder succeeded")
	}
	if got := h.recent(); !slices.Equal(got, want) {
		t.Errorf("while the folder is missing = %q", got)
	}
	if err := os.Mkdir(h.music, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := h.index(); err == nil {
		t.Error("an index of an empty folder over a full index succeeded")
	}
	if got := h.recent(); !slices.Equal(got, want) {
		t.Errorf("while the folder is empty = %q", got)
	}
	if err := os.Remove(h.music); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(away, h.music); err != nil {
		t.Fatal(err)
	}
	h.mustIndex()
	if got := h.recent(); !slices.Equal(got, want) {
		t.Errorf("after the folder came back = %q", got)
	}

	// A subfolder that cannot be read keeps its albums as they were.
	if os.Geteuid() != 0 {
		bach := filepath.Join(h.music, "Bach")
		if err := os.Chmod(bach, 0); err != nil {
			t.Fatal(err)
		}
		h.mustIndex()
		got := h.recent()
		if err := os.Chmod(bach, 0o755); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, want) {
			t.Errorf("while Bach cannot be read = %q", got)
		}
		h.mustIndex()
		if got := h.recent(); !slices.Equal(got, want) {
			t.Errorf("after Bach can be read again = %q", got)
		}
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
