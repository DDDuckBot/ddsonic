package model

// ddsonic: Radio → Recently Played, driven through the library's keys.

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/external/radio"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/playlist"
)

// newRecentModel is a library over a real radio provider, the real channel
// snapshot and a Recently Played history in a config directory of its own:
//
//	Radio   the library's Radio menu (Browse Stations, Favorites, Recently Played)
//	Chile   a radio list: two directory stations and a radios.toml station
//	Mixed   a list of no source holding a live stream
func newRecentModel(t *testing.T) (Model, *radio.RecentStations) {
	t.Helper()
	t.Setenv("DDSONIC_CONFIG_DIR", t.TempDir())
	favs := radio.LoadFavorites()
	prov := radio.New(radio.Options{Favorites: favs, Country: radio.CountryDeclined})
	prov.AppendCatalog([]radio.CatalogStation{
		{Name: "Radio Uno", URL: "https://uno.example/stream", Country: "Chile", Codec: "MP3", Bitrate: 128},
		{Name: "Radio Dos", URL: "https://dos.example/stream", Country: "Chile"},
	})
	station := func(id, title string) playlist.Track {
		tracks, err := prov.Tracks(id)
		if err != nil || len(tracks) != 1 {
			t.Fatalf("station %s: %v, %v", id, tracks, err)
		}
		tracks[0].Title = title // decorated, as a directory list shows it
		return tracks[0]
	}
	uno, dos := station("c:0", "Radio Uno [Chile · MP3 128k]"), station("c:1", "Radio Dos [Chile]")
	custom := playlist.Track{Path: "https://custom.example/live", Title: "My Station", Stream: true, Realtime: true}
	live := playlist.Track{Path: "https://elsewhere.example/live", Title: "Elsewhere", Stream: true, Realtime: true}

	store := radio.LoadRecentStations()
	m := Model{player: &playbackFakeEngine{}, playlist: playlist.New(), plVisible: 10}
	m.SetRadioFavorites(favs)
	recent := m.SetRecentStations(store)
	entries, err := library.Root(library.Sources{Radio: prov, Channels: snapshotChannels(t), RecentlyPlayed: recent}).Load(context.Background())
	if err != nil || len(entries) == 0 || entries[0].Title != "Radio" {
		t.Fatalf("library root = %+v, %v; want Radio first", entries, err)
	}
	tracks := func(title string, list ...playlist.Track) library.Level {
		return library.TrackLevel(title, prov, func(context.Context) ([]playlist.Track, error) { return slices.Clone(list), nil })
	}
	m.SetLibrary(library.Menu("Music",
		library.Entry{Title: "Radio", Open: entries[0].Open, Source: catalog.Radio},
		library.Entry{Title: "Chile", Open: tracks("Chile", uno, dos, custom), Source: catalog.Radio},
		library.Entry{Title: "Mixed", Open: tracks("Mixed", live)},
	))
	return m, store
}

func libBackToRoot(t *testing.T, m Model) Model {
	t.Helper()
	for len(m.lib.stack) > 1 {
		m = libPress(t, m, "esc")
	}
	return m
}

func recentTitles(t *testing.T, s *radio.RecentStations) []string {
	t.Helper()
	list, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, p := range list {
		names = append(names, p.Name)
	}
	return names
}

func libKeyLabel(m Model, key string) string {
	for _, r := range m.libraryKeyView().own {
		if slices.Contains(r.keys, key) {
			return r.label
		}
	}
	return ""
}

// Playing from Radio records each station once, most recent first, by the
// identity it plays under: a directory station under the directory's name
// (not its decorated row), a channel as the channel (not its song), a
// radios.toml station by its stream. A stream that did not come from Radio
// is not recorded. Recently Played lists them in that order and plays a
// station back as the station it was.
func TestRecentlyPlayedRecordsRadioPlays(t *testing.T) {
	m, store := newRecentModel(t)
	m = libEnter(t, m, "Chile")
	m = libEnter(t, m, "Radio Uno [Chile · MP3 128k]")
	m = libBackToRoot(t, m)
	m = libEnter(t, libEnter(t, libEnter(t, m, "Radio"), "Browse Stations"), library.ChannelsTitle)
	m = libEnter(t, m, "Lofi")
	if tr, _ := m.playlist.Track(0); tr.Path != "https://songs.example/lofi/1" {
		t.Fatalf("Lofi queued %+v", tr)
	}
	m = libBackToRoot(t, m)
	m = libEnter(t, libEnter(t, m, "Chile"), "My Station")
	m = libBackToRoot(t, m)
	m = libEnter(t, libEnter(t, m, "Chile"), "Radio Uno [Chile · MP3 128k]") // again: moves to the top
	m = libBackToRoot(t, m)
	m = libEnter(t, libEnter(t, m, "Mixed"), "Elsewhere")
	if tr, _ := m.playlist.Current(); tr.Path != "https://elsewhere.example/live" {
		t.Fatalf("playing %q", tr.Path)
	}

	want := []string{"Radio Uno", "My Station", "Lofi"}
	if got := recentTitles(t, store); !slices.Equal(got, want) {
		t.Fatalf("history = %q, want %q", got, want)
	}
	m = libEnter(t, libEnter(t, libBackToRoot(t, m), "Radio"), "Recently Played")
	if got := libRowTitles(m); !slices.Equal(got, want) {
		t.Fatalf("Recently Played = %q, want %q", got, want)
	}
	if libKeyLabel(m, "S") != "" {
		t.Error("S offered in Recently Played")
	}
	if f := m.libTop(); f.entries[2].Channel == nil || f.entries[2].Channel.ID != "lofi" {
		t.Errorf("Lofi row = %+v, want the channel", f.entries[2])
	}

	// Enter plays the station back as the directory station it was: f
	// stars it under the directory's name.
	m = libEnter(t, m, "Radio Uno")
	tr, _ := m.playlist.Current()
	if st, ok := radio.StationFromTrack(tr); !ok || st.Name != "Radio Uno" || st.URL != "https://uno.example/stream" || st.Bitrate != 128 {
		t.Fatalf("played %+v, want the directory station", tr)
	}
	if favKeyHint(m) != "Favorite" {
		t.Errorf("f on Radio Uno = %q, want Favorite", favKeyHint(m))
	}
	// The channel row queues the channel's songs, and stays one entry.
	m = libEnter(t, m, "Lofi")
	if tr, _ := m.playlist.Current(); tr.Path != "https://songs.example/lofi/1" {
		t.Fatalf("Lofi row played %+v", tr)
	}
	if got := recentTitles(t, store); !slices.Equal(got, []string{"Lofi", "Radio Uno", "My Station"}) {
		t.Errorf("history after replays = %q", got)
	}
}

// X asks first; a second X clears Recently Played, on disk too, and leaves
// what is playing alone. Any other key in between cancels.
func TestRecentlyPlayedClearsOnSecondX(t *testing.T) {
	m, store := newRecentModel(t)
	m = libEnter(t, libEnter(t, m, "Chile"), "Radio Dos [Chile]")
	m = libEnter(t, libEnter(t, libBackToRoot(t, m), "Radio"), "Recently Played")
	if got := libKeyLabel(m, "X"); got != "Clear" {
		t.Fatalf("X in Recently Played = %q, want Clear", got)
	}
	m = libPress(t, m, "X")
	if got := libKeyLabel(m, "X"); got != "Confirm clear" {
		t.Errorf("X after one press = %q, want Confirm clear", got)
	}
	if !strings.Contains(m.status.text, "X again") {
		t.Errorf("status = %q, want it to ask for X again", m.status.text)
	}
	m = libPress(t, m, "j") // cancels
	m = libPress(t, m, "X")
	if got := recentTitles(t, store); len(got) != 1 {
		t.Fatalf("history after X, j, X = %q, want it kept", got)
	}
	m = libPress(t, m, "X")
	if got := recentTitles(t, store); len(got) != 0 {
		t.Fatalf("history after X X = %q, want none", got)
	}
	if got := libRowTitles(m); len(got) != 0 {
		t.Errorf("Recently Played after clear = %q", got)
	}
	if libKeyLabel(m, "X") != "" {
		t.Error("X offered on an empty Recently Played")
	}
	if tr, _ := m.playlist.Current(); tr.Path != "https://dos.example/stream" || m.playlist.Len() != 3 {
		t.Errorf("clearing touched the queue: %q, %d tracks", tr.Path, m.playlist.Len())
	}

	// X does nothing in other lists.
	m = libEnter(t, libBackToRoot(t, m), "Chile")
	if libKeyLabel(m, "X") != "" {
		t.Error("X offered in a station list")
	}
}

// In Minimal, Recently Played's bar leaves X out until X asks; then it shows
// X Confirm clear, the key that answers, as a question keeps its keys.
func TestRecentlyPlayedMinimalBarShowsConfirmClear(t *testing.T) {
	m, _ := newRecentModel(t)
	m = libEnter(t, libEnter(t, m, "Chile"), "Radio Dos [Chile]")
	m = libEnter(t, libEnter(t, libBackToRoot(t, m), "Radio"), "Recently Played")
	m.keyHints = keyHintsMinimal
	bar := func(m Model) string {
		b, _ := m.libKeyBar(200)
		return strings.Join(strings.Fields(ansi.Strip(b)), " ")
	}
	if got := bar(m); strings.Contains(got, "Clear") {
		t.Errorf("minimal bar before X offers clearing: %q", got)
	}
	m = libPress(t, m, "X")
	if got := bar(m); !strings.Contains(got, "X Confirm clear") {
		t.Errorf("minimal bar after one X lacks X Confirm clear: %q", got)
	}
	m = libPress(t, m, "j") // cancels
	if got := bar(m); strings.Contains(got, "Clear") {
		t.Errorf("minimal bar after cancelling still offers clearing: %q", got)
	}
}
