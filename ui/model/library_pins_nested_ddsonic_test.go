package model

// ddsonic: Cover Duck §21 (#319). P pins the lists a source's menus lead
// to, at any depth the Library offers them, by the same identity whichever
// way the listener reached the row; opening a pin plays nothing.

import (
	"slices"
	"testing"

	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/playlist"
)

func nestedPinsModel(t *testing.T, start []library.Pin) (Model, *[]string, *discoverRadio) {
	t.Helper()
	t.Setenv("DDSONIC_CONFIG_DIR", t.TempDir())
	r := &discoverRadio{}
	pins := library.NewPins(start)
	m := Model{player: &playbackFakeEngine{}, playlist: playlist.New(), plVisible: 10}
	m.SetLibrary(library.Root(library.Sources{Radio: r, Sounds: true, Settings: true, Pins: pins}))
	saved := new([]string)
	m.SetLibraryPins(pins, func(list []library.Pin) error {
		*saved = nil
		for _, p := range list {
			*saved = append(*saved, p.Key())
		}
		return nil
	})
	return m, saved, r
}

func TestPinsNestedDestinationsAndGeneratedNoise(t *testing.T) {
	m, saved, r := nestedPinsModel(t, nil)

	// Sounds → Generated Noise is pinned as Ambient Sounds is.
	m = libEnter(t, libEnter(t, m, "Sounds"), "Generated Noise")
	m = libPress(t, m, "esc")
	if got := libKeyLabel(m, "P"); got != "Pin" {
		t.Fatalf("P on Generated Noise = %q, want Pin", got)
	}
	m = libPress(t, m, "P")
	m = libPress(t, m, "esc")

	// Radio → Discover → Trending Stations, two menus down.
	m = libEnter(t, libEnter(t, m, "Radio"), "Discover")
	libSelect(t, &m, "Trending Stations")
	if got := libKeyLabel(m, "P"); got != "Pin" {
		t.Fatalf("P on Trending Stations = %q, want Pin", got)
	}
	m = libPress(t, m, "P")
	// Surprise Me draws anew each time it opens: an action, not a place.
	libSelect(t, &m, "Surprise Me")
	if got := libKeyLabel(m, "P"); got != "" {
		t.Errorf("P on Radio's Surprise Me = %q, want none", got)
	}
	m = libPress(t, m, "esc")
	libSelect(t, &m, "Discover")
	m = libPress(t, m, "P")
	if want := []string{"sounds/generated-noise", "radio/discover/trending-stations", "radio/discover"}; !slices.Equal(*saved, want) {
		t.Fatalf("saved = %v, want %v", *saved, want)
	}
	m = libPress(t, m, "esc")
	if got := libRowTitles(m)[:3]; !slices.Equal(got, []string{"Generated Noise", "Trending Stations", "Discover"}) {
		t.Fatalf("pins = %v", got)
	}
	if e := m.libTop().entries[1]; e.Detail != "Radio / Discover" {
		t.Errorf("Trending Stations pin detail = %q", e.Detail)
	}

	// Through the Discover pin, Trending Stations is the same destination.
	m = libEnter(t, m, "Discover")
	libSelect(t, &m, "Trending Stations")
	if got := libKeyLabel(m, "P"); got != "Unpin" {
		t.Errorf("P on Trending Stations under the Discover pin = %q, want Unpin", got)
	}
	m = libPress(t, m, "esc")

	// Opening the nested pin opens the list and plays nothing; Back is
	// the root, on the pin.
	r.asked = nil
	m = libEnter(t, m, "Trending Stations")
	if got := libCrumb(m); got != "Music / Trending Stations" {
		t.Fatalf("opened %q", got)
	}
	if got := libRowTitles(m); len(got) != 3 || !slices.Equal(r.asked, []string{"trending"}) {
		t.Fatalf("Trending Stations = %v, asked %v", got, r.asked)
	}
	if m.playlist.Len() != 0 || m.player.IsPlaying() {
		t.Errorf("opening a pin queued %d tracks, playing %v", m.playlist.Len(), m.player.IsPlaying())
	}
	m = libPress(t, m, "esc")
	if len(m.lib.stack) != 1 || pinSelected(m) != "Trending Stations" {
		t.Fatalf("Back: %d frames, on %q", len(m.lib.stack), pinSelected(m))
	}
	// Settings stays last.
	if got := libRowTitles(m); got[len(got)-1] != "Settings" {
		t.Errorf("root = %v, want Settings last", got)
	}
}

// Rows deeper than a pinnable destination, and items in it, are not
// destinations: a station in Trending Stations cannot be pinned.
func TestPinsRefuseRowsInsideNestedDestinations(t *testing.T) {
	m, _, _ := nestedPinsModel(t, nil)
	m = libEnter(t, libEnter(t, libEnter(t, m, "Radio"), "Discover"), "Trending Stations")
	if got := libKeyLabel(m, "P"); got != "" {
		t.Errorf("P on a station = %q, want none", got)
	}
}
