package model

// ddsonic: Radio → Discover (#297), driven through the library's own keys.

import (
	"errors"
	"slices"
	"testing"

	"github.com/bjarneo/cliamp/external/radio"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/provider"
)

// discoverRadio is a radio directory with trending stations and a random
// draw. Each draw names the station after how many draws came before it.
type discoverRadio struct {
	orderRadio
	asked []string
	err   error
}

func discoverStation(name string) playlist.Track {
	return playlist.Track{Path: "https://" + name + ".example/live", Title: name, Stream: true, Realtime: true,
		ProviderMeta: map[string]string{"radio.name": name, "radio.url": "https://" + name + ".example/live"}}
}

func (r *discoverRadio) TrendingStations() ([]provider.RankedTrack, error) {
	r.asked = append(r.asked, "trending")
	if r.err != nil {
		return nil, r.err
	}
	return unvoted(discoverStation("zulu"), discoverStation("alpha"), discoverStation("mike")), nil
}

func (r *discoverRadio) SurpriseStation() ([]playlist.Track, error) {
	r.asked = append(r.asked, "surprise")
	if r.err != nil {
		return nil, r.err
	}
	return []playlist.Track{discoverStation([]string{"first", "second"}[len(r.asked)%2])}, nil
}

func openDiscover(t *testing.T, r *discoverRadio) Model {
	t.Helper()
	t.Setenv("DDSONIC_CONFIG_DIR", t.TempDir())
	m := Model{player: &playbackFakeEngine{}, playlist: playlist.New(), plVisible: 10}
	m.SetRadioFavorites(radio.LoadFavorites()) // f stars a drawn station
	m.SetLibrary(library.Root(library.Sources{Radio: r}))
	m = libEnter(t, m, "Radio")
	if got := libRowTitles(m); !slices.Equal(got, []string{"Browse Stations", "Discover"}) {
		t.Fatalf("Radio = %q, want Browse Stations then Discover", got)
	}
	if m.libTop().cursor != 0 {
		t.Errorf("Radio opens on row %d, want Browse Stations", m.libTop().cursor)
	}
	m = libEnter(t, m, "Discover")
	if got := libRowTitles(m); !slices.Equal(got, []string{"Trending Stations", "Surprise Me"}) {
		t.Fatalf("Discover = %q", got)
	}
	if len(r.asked) != 0 {
		t.Fatalf("opening the menus asked the directory %q", r.asked)
	}
	return m
}

// Surprise Me shows the station it drew and plays nothing until Enter. Back
// and Enter again draw again, one request each time.
func TestDiscoverSurpriseMeDrawsWithoutPlaying(t *testing.T) {
	r := &discoverRadio{}
	m := openDiscover(t, r)
	m = libEnter(t, m, "Surprise Me")
	if got := libRowTitles(m); !slices.Equal(got, []string{"second"}) {
		t.Fatalf("draw = %q", got)
	}
	if m.playlist.Len() != 0 {
		t.Fatalf("the draw queued %d tracks before Enter", m.playlist.Len())
	}
	if favKeyHint(m) != "Favorite" {
		t.Errorf("f on the drawn station = %q, want Favorite", favKeyHint(m))
	}
	m = libPress(t, m, "esc")
	if f := m.libTop(); f.level.Title() != "Discover" || f.entries[f.cursor].Title != "Surprise Me" {
		t.Fatalf("back on %q row %d, want Discover on Surprise Me", f.level.Title(), f.cursor)
	}
	m = libPress(t, m, "enter")
	if got := libRowTitles(m); !slices.Equal(got, []string{"first"}) {
		t.Fatalf("second draw = %q", got)
	}
	m = libPress(t, m, "enter")
	if m.playlist.Len() != 1 || m.playlist.Index() != 0 {
		t.Fatalf("queue = %d tracks at %d, want the drawn station", m.playlist.Len(), m.playlist.Index())
	}
	if tr, _ := m.playlist.Track(0); tr.Path != "https://first.example/live" {
		t.Errorf("played %q, want the drawn station", tr.Path)
	}
	if m.activeScreen() != screenLibrary {
		t.Error("playing left the library")
	}
	if want := []string{"surprise", "surprise"}; !slices.Equal(r.asked, want) {
		t.Errorf("asked %q, want %q", r.asked, want)
	}
}

// Trending lists in the directory's order and Enter plays from the row
// selected, the list queued as shown.
func TestDiscoverTrendingPlaysInContext(t *testing.T) {
	r := &discoverRadio{}
	m := libEnter(t, openDiscover(t, r), "Trending Stations")
	if got := libRowTitles(m); !slices.Equal(got, []string{"zulu", "alpha", "mike"}) {
		t.Fatalf("trending = %q", got)
	}
	m.libTop().cursor = 1
	m = libPress(t, m, "enter")
	if m.playlist.Len() != 3 || m.playlist.Index() != 1 {
		t.Fatalf("queue = %d tracks at %d, want trending from alpha", m.playlist.Len(), m.playlist.Index())
	}
	if !slices.Equal(r.asked, []string{"trending"}) {
		t.Errorf("asked %q, want one trending request", r.asked)
	}
}

// A failed request shows the list's error, as other directory lists do.
func TestDiscoverShowsTheDirectoryError(t *testing.T) {
	r := &discoverRadio{err: errors.New("radio-browser: HTTP 503")}
	m := libEnter(t, openDiscover(t, r), "Surprise Me")
	if f := m.libTop(); f.err == nil || len(f.entries) != 0 {
		t.Fatalf("Surprise Me = %+v, %v; want the directory's error", f.entries, f.err)
	}
}
