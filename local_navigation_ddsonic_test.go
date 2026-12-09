package main

// ddsonic (#324, Omakase IV §4): Local's own menu as main wires it, over a
// synthetic config directory and music folder. Local → Playlists holds the
// saved playlist files alone, saved playlists named Favorites and Recently
// Played among them; Recently Played sits on Local's menu under Favorites,
// listing the play history as before; the inherited favorites.toml's Local
// tracks are in Local → Favorites, once, and the file itself is untouched.
// Nothing leaves the process.

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/catalog/sqlite"
	"github.com/bjarneo/cliamp/catalogsync"
	"github.com/bjarneo/cliamp/catalogsync/localsrc"
	"github.com/bjarneo/cliamp/config"
	"github.com/bjarneo/cliamp/external/local"
	"github.com/bjarneo/cliamp/favorites"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/ui/model"
)

// navEngine is the player as far as a local file goes: PlayAt records the
// path and opens it, failing as the decoder would without the file.
type navEngine struct {
	idleEngine
	played *[]string
}

func (navEngine) SetPlaybackGeneration(uint64)                             {}
func (navEngine) BeginPreload() uint64                                     { return 0 }
func (navEngine) Preload(string, time.Duration) error                      { return nil }
func (navEngine) PreloadForGeneration(string, time.Duration, uint64) error { return nil }
func (navEngine) StreamErr() error                                         { return nil }
func (navEngine) StreamTitle() string                                      { return "" }

func (e navEngine) PlayAt(path string, _, _ time.Duration) error {
	*e.played = append(*e.played, path)
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	return f.Close()
}

// navLibrary is the synthetic music folder.
var navLibrary = []string{
	"Holst/The Planets/01 Mars.mp3",
	"Holst/The Planets/02 Venus.mp3",
	"Ravel/Boléro/01 Boléro.mp3",
}

// navHome is a config directory and music folder as an owner's would hold
// them before this change, and the library main wires over them.
type navHome struct {
	t           *testing.T
	cfg, music  string
	store       *sqlite.Store
	rt          *catalogRuntime
	m           model.Model
	favs        *favorites.Local
	played      []string
	legacyBytes []byte
}

func (h *navHome) path(rel string) string { return filepath.Join(h.music, rel) }

func writeNav(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func newNavHome(t *testing.T) *navHome {
	t.Helper()
	ctx := context.Background()
	h := &navHome{t: t, cfg: t.TempDir(), music: filepath.Join(t.TempDir(), "My Music")}
	t.Setenv("DDSONIC_CONFIG_DIR", h.cfg)
	for _, rel := range navLibrary {
		writeNav(t, h.path(rel), rel)
	}
	mars, venus, bolero := h.path(navLibrary[0]), h.path(navLibrary[1]), h.path(navLibrary[2])
	// Saved playlists, two named as the virtual playlists are.
	writeNav(t, filepath.Join(h.cfg, "playlists", "Favorites.toml"), fmt.Sprintf("[[track]]\npath = %q\ntitle = \"My Favorites Song\"\n", bolero))
	writeNav(t, filepath.Join(h.cfg, "playlists", "Recently Played.toml"), fmt.Sprintf("[[track]]\npath = %q\ntitle = \"My Recently Played Song\"\n", venus))
	writeNav(t, filepath.Join(h.cfg, "playlists", "Road Trip.toml"), fmt.Sprintf("[[track]]\npath = %q\ntitle = \"Road Song\"\n", mars))
	// The play history, newest first, and favorites.toml: a Local track
	// and a radio stream.
	writeNav(t, filepath.Join(h.cfg, "history.toml"), fmt.Sprintf(
		"[[entry]]\nplayed_at = \"2026-12-01T10:00:00Z\"\npath = %q\ntitle = \"Venus (history)\"\n\n"+
			"[[entry]]\nplayed_at = \"2026-11-30T10:00:00Z\"\npath = \"https://radio.example.invalid/live\"\ntitle = \"Radio (history)\"\n\n"+
			"[[entry]]\nplayed_at = \"2026-11-29T10:00:00Z\"\npath = %q\ntitle = \"Mars (history)\"\n", venus, mars))
	legacy := fmt.Sprintf("[[entry]]\nfavorited_at = \"2026-01-02T10:00:00Z\"\npath = \"https://radio.example.invalid/live\"\ntitle = \"Radio\"\n\n"+
		"[[entry]]\nfavorited_at = \"2026-01-01T10:00:00Z\"\npath = %q\ntitle = \"Mars (legacy)\"\n", mars)
	writeNav(t, filepath.Join(h.cfg, "favorites.toml"), legacy)
	h.legacyBytes = []byte(legacy)

	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	h.store = store
	h.rt = &catalogRuntime{store: store, providers: map[string]*providerSync{}, retryMin: time.Hour, retryMax: time.Hour}
	h.rt.ctx, h.rt.cancel = context.WithCancel(ctx)
	t.Cleanup(h.rt.close)
	h.rt.setSources(source{Source: localsrc.New(h.music, store)})
	if err := catalogsync.New(store, nil, localsrc.New(h.music, store)).Sync(ctx, catalog.Local); err != nil {
		t.Fatal(err)
	}
	h.start()
	return h
}

// start is a ddsonic startup over the home: the providers, the favorites
// (with favorites.toml's Local tracks) and the library.
func (h *navHome) start() {
	h.t.Helper()
	h.m = model.New(navEngine{played: &h.played}, playlist.New(), nil, "", nil, nil, config.SaveFunc{})
	src := librarySources([]model.ProviderEntry{{Key: "local", Provider: local.New()}}, h.music, h.rt)
	h.favs = localFavorites(&h.m, h.rt)
	src.LocalFavorites = h.favs
	h.m.SetLibrary(library.Root(src))
	h.send(tea.WindowSizeMsg{Width: 120, Height: 40})
}

var navDelivered = map[string]bool{"model.libraryLoadedMsg": true, "model.libraryPlayMsg": true}

func (h *navHome) send(msg tea.Msg) {
	h.t.Helper()
	updated, cmd := h.m.Update(msg)
	h.m = updated.(model.Model)
	h.run(cmd)
}

func (h *navHome) run(cmd tea.Cmd) {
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
		} else if navDelivered[fmt.Sprintf("%T", msg)] {
			h.send(msg)
		}
	case <-time.After(200 * time.Millisecond): // a timer
	}
}

func (h *navHome) screen() string { return ansi.Strip(h.m.View().Content) }

func (h *navHome) key(k string) {
	h.t.Helper()
	switch k {
	case "enter":
		h.send(tea.KeyPressMsg{Code: tea.KeyEnter})
	case "esc":
		h.send(tea.KeyPressMsg{Code: tea.KeyEscape})
	default:
		h.send(tea.KeyPressMsg{Code: []rune(k)[0], Text: k})
	}
}

// open moves the cursor to the row whose text is title and presses Enter.
func (h *navHome) open(title string) {
	h.t.Helper()
	for range 15 {
		for _, line := range strings.Split(h.screen(), "\n") {
			i := strings.Index(line, "> ")
			if i < 0 {
				continue
			}
			row := strings.TrimSpace(line[i+2:])
			if n := strings.Index(row, ". "); n > 0 && strings.Trim(row[:n], "0123456789") == "" {
				row = row[n+2:] // a numbered row
			}
			if strings.HasPrefix(row, title) {
				h.key("enter")
				return
			}
		}
		h.key("j")
	}
	h.t.Fatalf("no row %q to open:\n%s", title, h.screen())
}

// rows are the titles the library's top list shows, through the level the
// UI walks.
func (h *navHome) rows(l library.Level) []string {
	h.t.Helper()
	entries, err := l.Load(context.Background())
	if err != nil {
		h.t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if e.Section != "" {
			out = append(out, "§"+e.Section)
		}
		out = append(out, e.Title)
	}
	return out
}

func navChild(t *testing.T, l library.Level, title string) library.Level {
	t.Helper()
	entries, err := l.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Title == title && e.Open != nil {
			return e.Open
		}
	}
	t.Fatalf("%s has no %q to open", l.Title(), title)
	return nil
}

func (h *navHome) localMenu() library.Level {
	h.t.Helper()
	src := librarySources([]model.ProviderEntry{{Key: "local", Provider: local.New()}}, h.music, h.rt)
	src.LocalFavorites = h.favs
	return navChild(h.t, library.Root(src), "Local")
}

func TestLocalPlaylistsHoldSavedPlaylistsAlone(t *testing.T) {
	h := newNavHome(t)
	menu := h.localMenu()
	if got := h.rows(menu); len(got) < 6 || !slices.Equal(got[:5], []string{"Favorites", "Recently Played", "Playlists", "Albums", "Artists"}) || got[len(got)-1] != "Folders" {
		t.Errorf("Local = %q, want Favorites, Recently Played, Playlists, then the index and Folders", got)
	}

	// Playlists: the three files, by their own names, under no heading;
	// neither virtual playlist.
	lists := navChild(t, menu, "Playlists")
	if got := h.rows(lists); !slices.Equal(got, []string{"Favorites", "Recently Played", "Road Trip"}) {
		t.Errorf("Local → Playlists = %q, want the saved playlists alone", got)
	}
	for title, want := range map[string]string{"Favorites": "My Favorites Song", "Recently Played": "My Recently Played Song", "Road Trip": "Road Song"} {
		if got := h.rows(navChild(t, lists, title)); !slices.Equal(got, []string{want}) {
			t.Errorf("saved playlist %s = %q, want its file's track %q", title, got, want)
		}
	}
	for _, name := range []string{"Favorites.toml", "Recently Played.toml", "Road Trip.toml"} {
		if _, err := os.Stat(filepath.Join(h.cfg, "playlists", name)); err != nil {
			t.Errorf("saved playlist %s: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(h.cfg, "playlists", "Favorites (Local).toml")); err == nil {
		t.Error("the saved Favorites playlist was renamed")
	}
}

func TestLocalRecentlyPlayedMovedToLocalMenu(t *testing.T) {
	h := newNavHome(t)
	h.open("Local")
	h.open("Recently Played")
	// The whole history, newest first, as the virtual playlist listed it.
	if got := h.rows(navChild(t, h.localMenu(), "Recently Played")); !slices.Equal(got, []string{"Venus (history)", "Radio (history)", "Mars (history)"}) {
		t.Errorf("Local → Recently Played = %q", got)
	}
	screen := h.screen()
	if !strings.Contains(screen, "Venus (history)") || !strings.Contains(screen, "Mars (history)") {
		t.Fatalf("Recently Played on screen:\n%s", screen)
	}
	h.open("Mars (history)")
	if len(h.played) == 0 || h.played[len(h.played)-1] != h.path(navLibrary[0]) {
		t.Fatalf("Enter on Mars played %q", h.played)
	}
	// It plays in the history's context, as the virtual playlist did.
	if s := h.screen(); !strings.Contains(s, "Playing: Mars (history) (3 tracks)") {
		t.Errorf("Mars did not play in the history's context:\n%s", s)
	}
	h.key("esc")
	h.open("Playlists")
	h.open("Recently Played")
	if s := h.screen(); !strings.Contains(s, "My Recently Played Song") || strings.Contains(s, "Venus (history)") {
		t.Errorf("Local → Playlists → Recently Played is not the saved playlist:\n%s", s)
	}
}

func TestLegacyFavoritesInLocalFavoritesOnce(t *testing.T) {
	h := newNavHome(t)
	mars := h.path(navLibrary[0])
	tracks := navChild(t, navChild(t, h.localMenu(), "Favorites"), "Tracks")
	if got := h.rows(tracks); !slices.Equal(got, []string{"Unknown Artist - 01 Mars"}) {
		t.Errorf("Local → Favorites → Tracks = %q, want favorites.toml's Local track", got)
	}
	data, _ := os.ReadFile(filepath.Join(h.cfg, "favorites.toml"))
	if !bytes.Equal(data, h.legacyBytes) {
		t.Error("favorites.toml was written")
	}

	// Removed with f, it stays removed through further startups.
	if on, err := h.favs.Toggle(favorites.LocalItem{Kind: favorites.LocalTrack, ID: mars}); err != nil || on {
		t.Fatalf("unfavorite Mars = %v, %v", on, err)
	}
	for range 2 {
		h.start()
		if got := h.rows(navChild(t, navChild(t, h.localMenu(), "Favorites"), "Tracks")); len(got) != 1 || strings.Contains(got[0], "Mars") {
			t.Fatalf("after a restart Local → Favorites → Tracks = %q, want none", got)
		}
	}
	data, _ = os.ReadFile(filepath.Join(h.cfg, "favorites.toml"))
	if !bytes.Equal(data, h.legacyBytes) {
		t.Error("favorites.toml was written")
	}
}
