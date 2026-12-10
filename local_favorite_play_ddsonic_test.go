package main

// ddsonic (#324, Omakase IV §3): a favorite Local track plays its file, as
// main wires the library. With Spotify configured, openCatalog wraps the
// store with the Spotify album filler (fillingCatalog), so the library reads
// Local → Favorites through that wrapper, not the bare store. The music
// folder is synthetic; the Spotify account is a fake that is never synced,
// so nothing leaves the process.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/catalog/sqlite"
	"github.com/bjarneo/cliamp/catalogsync"
	"github.com/bjarneo/cliamp/catalogsync/localsrc"
	"github.com/bjarneo/cliamp/catalogsync/spotifysrc"
	"github.com/bjarneo/cliamp/config"
	"github.com/bjarneo/cliamp/favorites"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/ui/model"
)

// fileEngine is the player as far as a local file goes: PlayAt opens the
// path, and fails as the decoder would when there is no such file. It
// records each path it was given.
type fileEngine struct {
	idleEngine
	played *[]string
}

func (e fileEngine) SetPlaybackGeneration(uint64)                             {}
func (e fileEngine) BeginPreload() uint64                                     { return 0 }
func (e fileEngine) Preload(string, time.Duration) error                      { return nil }
func (e fileEngine) PreloadForGeneration(string, time.Duration, uint64) error { return nil }
func (e fileEngine) StreamErr() error                                         { return nil }
func (e fileEngine) StreamTitle() string                                      { return "" }

func (e fileEngine) PlayAt(path string, _, _ time.Duration) error {
	*e.played = append(*e.played, path)
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	return f.Close()
}

// favoriteHome is the library as main wires it over a synthetic music
// folder: the runtime's store with Spotify configured, the local index of
// the folder, and Local's favorites in a private file.
type favoriteHome struct {
	t              *testing.T
	m              model.Model
	store          *sqlite.Store
	music, favPath string
	played         []string
}

// The synthetic library: a two-disc album and a single-disc one, with
// spaces, punctuation and non-ASCII names, as a real folder has them.
var favoriteLibrary = []string{
	"Holst/The Planets, Op. 32 (1916)/CD1/01 - Mars, the Bringer of War.mp3",
	"Holst/The Planets, Op. 32 (1916)/CD2/01 - Uranus, the Magician.mp3",
	"Dvořák/Symfonie č. 9 „Z Nového světa“/02 - Largo (Ó, domove).mp3",
}

// startFavoriteHome opens Music → Local. stored, when given, is what
// local_favorites.toml holds before ddsonic starts, given the music folder.
func startFavoriteHome(t *testing.T, stored func(music string) string) *favoriteHome {
	t.Helper()
	ctx := context.Background()
	t.Setenv("DDSONIC_CONFIG_DIR", t.TempDir())
	music := filepath.Join(t.TempDir(), "My Music")
	for _, rel := range favoriteLibrary {
		path := filepath.Join(music, rel)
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
	rt := &catalogRuntime{store: store, providers: map[string]*providerSync{}, retryMin: time.Hour, retryMax: time.Hour}
	rt.ctx, rt.cancel = context.WithCancel(ctx)
	t.Cleanup(rt.close)
	// As openCatalog with Spotify configured: its source and the filler,
	// then the music folder's index.
	sp := spotifysrc.New(&spotifyAccount{})
	rt.filler = catalogsync.NewFiller(store, sp, catalogsync.DefaultPacing)
	local := localsrc.New(music, store)
	rt.setSources(source{Source: sp, refresh: 2 * time.Hour, worker: rt.filler}, source{Source: local})
	if _, ok := rt.catalog().(fillingCatalog); !ok {
		t.Fatalf("the runtime's catalog is %T, want the filling catalog main gives the library with Spotify", rt.catalog())
	}
	h := &favoriteHome{store: store, music: music, favPath: filepath.Join(t.TempDir(), favorites.LocalFile)}
	h.index(t)

	h.t = t
	if stored != nil {
		if err := os.WriteFile(h.favPath, []byte(stored(music)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	h.m = model.New(fileEngine{played: &h.played}, playlist.New(), nil, "", nil, nil, config.SaveFunc{})
	favs := favorites.LoadLocalAt(h.favPath)
	h.m.SetLocalFavorites(favs)
	src := librarySources([]model.ProviderEntry{{Key: "local", Provider: fakePlayer{"Local"}}}, music, rt)
	src.LocalFavorites = favs
	h.m.SetLibrary(library.Root(src))
	h.send(tea.WindowSizeMsg{Width: 120, Height: 40})
	h.open("Local")
	return h
}

// index rescans the music folder, as every startup does.
func (h *favoriteHome) index(t *testing.T) {
	t.Helper()
	if err := catalogsync.New(h.store, nil, localsrc.New(h.music, h.store)).Sync(context.Background(), catalog.Local); err != nil {
		t.Fatal(err)
	}
}

// delivered are the results of commands the screen waits on: loads, a
// favorite's save, and a play's tracks. Timers and the rest are dropped.
var delivered = map[string]bool{
	"model.libraryLoadedMsg": true, "model.libLocalFavoriteSavedMsg": true, "model.libraryPlayMsg": true,
}

func (h *favoriteHome) send(msg tea.Msg) {
	h.t.Helper()
	updated, cmd := h.m.Update(msg)
	h.m = updated.(model.Model)
	h.run(cmd)
}

func (h *favoriteHome) run(cmd tea.Cmd) {
	h.t.Helper()
	if cmd == nil {
		return
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	select {
	case msg := <-done:
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, c := range batch {
				h.run(c)
			}
		} else if delivered[fmt.Sprintf("%T", msg)] {
			h.send(msg)
		}
	case <-time.After(200 * time.Millisecond): // a timer
	}
}

func (h *favoriteHome) screen() string { return ansi.Strip(h.m.View().Content) }

func (h *favoriteHome) press(keys ...string) {
	h.t.Helper()
	for _, k := range keys {
		if k == "enter" {
			h.send(tea.KeyPressMsg{Code: tea.KeyEnter})
			continue
		}
		h.send(tea.KeyPressMsg{Code: []rune(k)[0], Text: k})
	}
}

func (h *favoriteHome) want(when string, want []string, not ...string) {
	h.t.Helper()
	screen := h.screen()
	for _, w := range want {
		if !strings.Contains(screen, w) {
			h.t.Fatalf("%s: the screen lacks %q:\n%s", when, w, screen)
		}
	}
	for _, n := range not {
		if strings.Contains(screen, n) {
			h.t.Fatalf("%s: the screen shows %q:\n%s", when, n, screen)
		}
	}
}

// open moves the cursor to the row that shows title and opens or plays it.
func (h *favoriteHome) open(title string) {
	h.t.Helper()
	for range 12 {
		for _, line := range strings.Split(h.screen(), "\n") {
			if strings.Contains(line, "> ") && strings.Contains(line, title) {
				h.press("enter")
				return
			}
		}
		h.press("j")
	}
	h.t.Fatalf("no row %q to open:\n%s", title, h.screen())
}

func (h *favoriteHome) back() { h.send(tea.KeyPressMsg{Code: tea.KeyEscape}) }

// lastPlayed is the path the player was last given, which must be a file.
func (h *favoriteHome) lastPlayed(when string) string {
	h.t.Helper()
	if len(h.played) == 0 {
		h.t.Fatalf("%s: nothing was played:\n%s", when, h.screen())
	}
	path := h.played[len(h.played)-1]
	if _, err := os.Stat(path); err != nil {
		h.t.Fatalf("%s: the player was given %q: %v", when, path, err)
	}
	return path
}

func TestLocalFavoriteTrackPlaysItsFile(t *testing.T) {
	h := startFavoriteHome(t, nil)
	mars := filepath.Join(h.music, favoriteLibrary[0])
	largo := filepath.Join(h.music, favoriteLibrary[2])

	// Ordinary playback: Albums → The Planets → Mars, then f favorites it.
	h.open("Albums")
	h.open("The Planets, Op. 32 (1916)")
	h.open("Mars, the Bringer of War")
	if got := h.lastPlayed("Albums → Mars"); got != mars {
		t.Fatalf("Albums → Mars played %q, want %q", got, mars)
	}
	h.press("f")
	h.want("Mars favorited", []string{"Favorited track: Mars, the Bringer of War"})
	h.back() // the album too, from its row in Albums
	h.press("f")
	h.want("The Planets favorited", []string{"Favorited album: The Planets, Op. 32 (1916)"})
	h.back()
	h.open("Albums")
	h.open("Symfonie č. 9 „Z Nového světa“")
	h.press("f")
	h.want("Largo favorited", []string{"Favorited track: Largo (Ó, domove)"})
	h.back()
	h.back()

	// Local → Favorites → Tracks: each favorite is its library row and
	// plays its own file.
	h.open("Favorites")
	h.open("Tracks")
	h.want("favorite tracks", []string{"Largo (Ó, domove)", "Mars, the Bringer of War"}, library.NotInLibrary)
	h.open("Mars, the Bringer of War")
	if got := h.lastPlayed("Favorites → Tracks → Mars"); got != mars {
		t.Fatalf("Favorites → Tracks → Mars played %q, want %q", got, mars)
	}
	h.want("Mars playing", nil, "not found", "no longer in the library")
	h.open("Largo (Ó, domove)")
	if got := h.lastPlayed("Favorites → Tracks → Largo"); got != largo {
		t.Fatalf("Favorites → Tracks → Largo played %q, want %q", got, largo)
	}
	h.back()

	// Local → Favorites → Albums plays its album's tracks, as before.
	h.open("Albums")
	h.open("The Planets, Op. 32 (1916)")
	h.open("Uranus, the Magician")
	if got, want := h.lastPlayed("Favorites → Albums → Uranus"), filepath.Join(h.music, favoriteLibrary[1]); got != want {
		t.Fatalf("Favorites → Albums → Uranus played %q, want %q", got, want)
	}
}

// A favorite whose file is gone stays, marked, plays nothing, and comes
// back when its file does; its stored entry is never removed.
func TestLocalFavoriteTrackUnavailableStays(t *testing.T) {
	h := startFavoriteHome(t, nil)
	mars := filepath.Join(h.music, favoriteLibrary[0])
	h.open("Albums")
	h.open("The Planets, Op. 32 (1916)")
	h.press("f")
	h.want("Mars favorited", []string{"Favorited track: Mars, the Bringer of War"})
	h.back()
	h.back()
	stored := func() bool {
		return favorites.LoadLocalAt(h.favPath).Contains(favorites.LocalTrack, mars)
	}
	if !stored() {
		t.Fatalf("the favorite was not stored under the file's path")
	}

	hidden := mars + ".away"
	if err := os.Rename(mars, hidden); err != nil {
		t.Fatal(err)
	}
	h.index(t)
	h.send(model.CatalogChangedMsg{Provider: catalog.Local})
	h.open("Favorites")
	h.open("Tracks")
	h.want("a gone favorite", []string{"Mars, the Bringer of War", library.NotInLibrary})
	before := len(h.played)
	h.press("enter")
	h.want("Enter on a gone favorite", []string{"no longer in the library"})
	if len(h.played) != before {
		t.Fatalf("a gone favorite gave the player %q", h.played[before:])
	}
	if !stored() {
		t.Fatal("the gone favorite was removed from local_favorites.toml")
	}

	if err := os.Rename(hidden, mars); err != nil {
		t.Fatal(err)
	}
	h.index(t)
	h.send(model.CatalogChangedMsg{Provider: catalog.Local})
	h.want("the favorite back", []string{"Mars, the Bringer of War"}, library.NotInLibrary)
	h.press("enter")
	if got := h.lastPlayed("the favorite back"); got != mars {
		t.Fatalf("the favorite back played %q, want %q", got, mars)
	}
}

// A local_favorites.toml saved before the correction, as the owner's is,
// is read as it is and its tracks play: nothing is migrated or rewritten.
func TestLocalFavoriteTrackStoredBeforePlays(t *testing.T) {
	var before string
	h := startFavoriteHome(t, func(music string) string {
		before = fmt.Sprintf("[[track]]\nid = %q\ntitle = %q\nartist = %q\n",
			filepath.Join(music, favoriteLibrary[2]), "Largo (Ó, domove)", "Unknown Artist")
		return before
	})
	h.open("Favorites")
	h.open("Tracks")
	h.want("the stored favorite", []string{"Largo (Ó, domove)"}, library.NotInLibrary)
	h.open("Largo (Ó, domove)")
	if got, want := h.lastPlayed("the stored favorite"), filepath.Join(h.music, favoriteLibrary[2]); got != want {
		t.Fatalf("the stored favorite played %q, want %q", got, want)
	}
	data, err := os.ReadFile(h.favPath)
	if err != nil || string(data) != before {
		t.Fatalf("local_favorites.toml = %q, %v; want it as it was", data, err)
	}
}
