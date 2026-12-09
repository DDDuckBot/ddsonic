package model

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/library"
)

// pinsModel is a library on the real Music root, with Spotify, Radio and
// Sounds, and Settings last, whose pins save into *saved (or fail with
// *fail).
func pinsModel(t *testing.T, start []library.Pin) (m Model, saved *[]string, fail *error) {
	t.Helper()
	pins := library.NewPins(start)
	src := library.Sources{Spotify: &libAuthProv{}, Radio: &libAuthProv{}, Sounds: true, Settings: true, Pins: pins}
	m = newLibraryModel(library.Root(src))
	saved, fail = new([]string), new(error)
	m.SetLibraryPins(pins, func(list []library.Pin) error {
		if *fail != nil {
			return *fail
		}
		*saved = nil
		for _, p := range list {
			*saved = append(*saved, p.Key())
		}
		return nil
	})
	return m, saved, fail
}

func pinTitles(m Model) []string {
	var out []string
	for _, e := range m.libTop().entries {
		out = append(out, e.Title)
	}
	return out
}

// pinSelect moves the cursor to the row titled title, failing if none.
func pinSelect(t *testing.T, m Model, title string) Model {
	t.Helper()
	m = libPress(t, m, "g")
	for range len(m.libTop().entries) {
		f := m.libTop()
		if f.entries[f.cursor].Title == title {
			return m
		}
		m = libPress(t, m, "j")
	}
	t.Fatalf("no row %q in %v", title, pinTitles(m))
	return m
}

func pinSelected(m Model) string {
	f := m.libTop()
	return f.entries[f.cursor].Title
}

func TestPinsArePinnedOpenedReorderedAndUnpinned(t *testing.T) {
	m, saved, _ := pinsModel(t, nil)
	if got := pinTitles(m); !slices.Equal(got, []string{"Spotify", "Radio", "Sounds", "Search", "Settings"}) {
		t.Fatalf("root = %v", got)
	}

	// P pins a destination of a source's menu.
	m = pinSelect(t, libPress(t, pinSelect(t, m, "Sounds"), "enter"), "Ambient Sounds")
	if got := libKeyLabel(m, "P"); got != "Pin" {
		t.Fatalf("P on Ambient Sounds = %q, want Pin", got)
	}
	m = libPress(t, m, "P")
	if !slices.Equal(*saved, []string{"sounds/ambient-sounds"}) {
		t.Fatalf("saved = %v", *saved)
	}
	if got := libKeyLabel(m, "P"); got != "Unpin" {
		t.Errorf("P on a pinned Ambient Sounds = %q, want Unpin", got)
	}
	// Back returns to the root, on the row that was opened, pins above.
	m = libPress(t, m, "esc")
	if got := pinTitles(m); !slices.Equal(got, []string{"Ambient Sounds", "Spotify", "Radio", "Sounds", "Search", "Settings"}) {
		t.Fatalf("root = %v", got)
	}
	if got := pinSelected(m); got != "Sounds" {
		t.Errorf("cursor on %q after Back, want Sounds", got)
	}

	// P on a source's root row pins the source.
	m = libPress(t, pinSelect(t, m, "Spotify"), "P")
	if !slices.Equal(*saved, []string{"sounds/ambient-sounds", "spotify"}) {
		t.Fatalf("saved = %v", *saved)
	}
	if got := pinTitles(m); !slices.Equal(got, []string{"Ambient Sounds", "Spotify", "Spotify", "Radio", "Sounds", "Search", "Settings"}) {
		t.Fatalf("root = %v", got)
	}

	// A pin opens its destination; Back returns to the root.
	m = libPress(t, libPress(t, m, "g"), "enter")
	if got := libCrumb(m); got != "Music / Ambient Sounds" {
		t.Fatalf("opened %q", got)
	}
	m = libPress(t, m, "esc")
	if len(m.lib.stack) != 1 || pinSelected(m) != "Ambient Sounds" {
		t.Fatalf("Back: %d frames, on %q", len(m.lib.stack), pinSelected(m))
	}

	// Shift+↓ moves a pin down, the cursor with it; nothing moves past the end.
	if got := libKeyLabel(m, "shift+down"); got != "Move pin" {
		t.Errorf("Shift+↓ on a pin = %q, want Move pin", got)
	}
	m = libPress(t, m, "shift+down")
	m = libPress(t, m, "shift+down")
	if !slices.Equal(*saved, []string{"spotify", "sounds/ambient-sounds"}) {
		t.Fatalf("saved = %v", *saved)
	}
	if f := m.libTop(); f.cursor != 1 || pinSelected(m) != "Ambient Sounds" {
		t.Errorf("cursor %d on %q, want 1 on Ambient Sounds", f.cursor, pinSelected(m))
	}
	if got := libKeyLabel(pinSelect(t, m, "Radio"), "shift+down"); got != "" {
		t.Errorf("Shift+↓ on an ordinary row = %q; want it only on pins", got)
	}

	// P on a pin unpins it; the last unpin leaves no section.
	m = libPress(t, libPress(t, m, "g"), "P")
	m = libPress(t, libPress(t, m, "g"), "P")
	if len(*saved) != 0 {
		t.Fatalf("saved = %v, want none", *saved)
	}
	if got := pinTitles(m); !slices.Equal(got, []string{"Spotify", "Radio", "Sounds", "Search", "Settings"}) {
		t.Fatalf("root = %v", got)
	}
	for _, e := range m.libTop().entries {
		if e.Section != "" {
			t.Errorf("%q in section %q with no pins", e.Title, e.Section)
		}
	}
}

func TestPinsRefuseItemsSearchAndSettings(t *testing.T) {
	m, _, _ := pinsModel(t, nil)
	for _, title := range []string{"Search", "Settings"} {
		if got := libKeyLabel(pinSelect(t, m, title), "P"); got != "" {
			t.Errorf("P on %s = %q, want none", title, got)
		}
	}
	// Spotify's Playlists, the list, is a destination (Cover Duck §21);
	// a playlist in it is not.
	sp := libPress(t, pinSelect(t, m, "Spotify"), "enter")
	if got := libKeyLabel(pinSelect(t, sp, "Playlists"), "P"); got != "Pin" {
		t.Errorf("P on Playlists = %q, want Pin", got)
	}
	if got := libKeyLabel(pinSelect(t, sp, "Favorites"), "P"); got != "Pin" {
		t.Errorf("P on Favorites = %q, want Pin", got)
	}
	// An item in a pinned destination cannot be pinned.
	s := libPress(t, pinSelect(t, m, "Sounds"), "enter")
	s = libPress(t, pinSelect(t, s, "Generated Noise"), "enter")
	if got := libKeyLabel(s, "P"); got != "" {
		t.Errorf("P on a noise = %q, want none", got)
	}
}

func TestPinsLimitCountsHiddenPinsAndFailedSaveKeepsThem(t *testing.T) {
	start := []library.Pin{{Source: catalog.Local}, {Source: catalog.Spotify}, {Source: catalog.Spotify, Dest: library.DestFavorites}, {Source: library.SoundsSource}, {Source: library.SoundsSource, Dest: library.DestAmbientSounds}}
	m, saved, fail := pinsModel(t, start)
	// Local is off: its pin is hidden, and still counts.
	if got := pinTitles(m)[:4]; !slices.Equal(got, []string{"Spotify", "Favorites", "Sounds", "Ambient Sounds"}) {
		t.Fatalf("pins = %v", got)
	}
	m = libPress(t, pinSelect(t, m, "Radio"), "P")
	if *saved != nil {
		t.Errorf("a sixth pin saved %v", *saved)
	}
	if !strings.Contains(m.status.text, "five") {
		t.Errorf("status %q, want the limit", m.status.text)
	}

	*fail = errors.New("disk full")
	m = libPress(t, libPress(t, m, "g"), "P")
	if *saved != nil || len(pinTitles(m)) != 9 {
		t.Errorf("a failed unpin changed the pins: saved %v, root %v", *saved, pinTitles(m))
	}
	if !strings.Contains(m.status.text, "disk full") {
		t.Errorf("status %q, want the error", m.status.text)
	}
}
