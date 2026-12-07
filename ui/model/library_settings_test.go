package model

// ddsonic: the Library's Settings menu, with Artwork in Track Info.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/playlist"
)

// fakeArtworkSaver records the values Settings saves, failing with err.
type fakeArtworkSaver struct {
	saved []bool
	err   error
}

func (s *fakeArtworkSaver) save(on bool) error {
	if s.err != nil {
		return s.err
	}
	s.saved = append(s.saved, on)
	return nil
}

// settingsModel is the library with an album to play and Settings last,
// artwork configured on, loaded by f and saved by s, at 120×40, with
// Settings open.
func settingsModel(t *testing.T, f *fakeArt, s *fakeArtworkSaver) Model {
	t.Helper()
	album := library.TrackLevel("Mahler 5", nil, func(context.Context) ([]playlist.Track, error) {
		return tracksOf("I", "II", "III"), nil
	})
	root := library.Menu("Music",
		library.Entry{Title: "Local", Open: library.Menu("Local", library.Entry{Title: "Mahler 5", Open: album})},
		library.Entry{Title: "Settings", Open: library.Settings()},
	)
	m := newLibraryModel(root)
	m.player = &soundEngine{playbackFakeEngine: &playbackFakeEngine{}, speed: 1}
	m.SetFrameBorder(true)
	m.SetArtworkSetting(true, f.load, s.save)
	m = resized(t, m, 120, 40)
	m = libPress(t, m, "G")
	m = libPress(t, m, "l")
	if libCrumb(m) != "Music / Settings" {
		t.Fatalf("setup: at %q, want Settings", libCrumb(m))
	}
	return m
}

// artworkRow is the Artwork in Track Info row as the screen shows it.
func artworkRow(t *testing.T, m Model) string {
	t.Helper()
	for line := range strings.SplitSeq(stripAnsi(m.View().Content), "\n") {
		if strings.Contains(line, "Artwork in Track Info") {
			return strings.Join(strings.Fields(strings.Trim(line, "│> ")), " ")
		}
	}
	t.Fatalf("no Artwork in Track Info row:\n%s", stripAnsi(m.View().Content))
	return ""
}

// playAndOpenInfo goes back to Local, plays the album and opens the queue's
// track info.
func playAndOpenInfo(t *testing.T, m Model) (Model, string) {
	t.Helper()
	for _, k := range []string{"esc", "g", "l", "l", "enter", "tab"} {
		m = libPress(t, m, k)
	}
	if m.activeScreen() != screenMain || m.playlist.Len() != 3 {
		t.Fatalf("setup: screen %v, %d tracks; want the queue of 3", m.activeScreen(), m.playlist.Len())
	}
	return press(t, m, "i")
}

func TestArtworkSettingFailedSaveKeepsArtwork(t *testing.T) {
	f := &fakeArt{have: map[string]bool{"audio:I": true}}
	s := &fakeArtworkSaver{err: errors.New("disk full")}
	m := settingsModel(t, f, s)
	if got := artworkRow(t, m); got != "Artwork in Track Info On" {
		t.Fatalf("row = %q, want it On", got)
	}
	m = libPress(t, m, "enter")
	if got := artworkRow(t, m); got != "Artwork in Track Info On" {
		t.Errorf("after a failed save the row = %q, want it still On", got)
	}
	if status := stripAnsi(m.View().Content); !strings.Contains(status, "disk full") {
		t.Errorf("the failure is not shown:\n%s", status)
	}
	m, _ = playAndOpenInfo(t, m)
	if !hasArt(m) {
		t.Errorf("after a failed save the info view shows no artwork:\n%s", stripAnsi(m.View().Content))
	}
}

// backToSettings closes the info view and returns from the queue to
// Settings.
func backToSettings(t *testing.T, m Model) Model {
	t.Helper()
	m, _ = press(t, m, "i")
	for _, k := range []string{"tab", "esc", "esc", "G", "l"} {
		m = libPress(t, m, k)
	}
	if libCrumb(m) != "Music / Settings" {
		t.Fatalf("setup: at %q, want Settings", libCrumb(m))
	}
	return m
}

// toggle presses Enter on the selected setting and returns the raw output
// its command sends.
func toggle(t *testing.T, m Model) (Model, string) {
	t.Helper()
	updated, cmd := m.Update(libKey("enter"))
	return updated.(Model), rawOf(msgsOf(cmd))
}

func TestArtworkSettingAppliesAtOnce(t *testing.T) {
	f := &fakeArt{have: map[string]bool{"audio:I": true}}
	s := &fakeArtworkSaver{}
	m := settingsModel(t, f, s)
	m, _ = playAndOpenInfo(t, m)
	if !hasArt(m) || f.calls != 1 {
		t.Fatalf("setup: artwork shown %v after %d loads", hasArt(m), f.calls)
	}
	m = backToSettings(t, m)

	m, raw := toggle(t, m)
	if got := artworkRow(t, m); got != "Artwork in Track Info Off" {
		t.Errorf("row = %q, want Off", got)
	}
	if !slices.Equal(s.saved, []bool{false}) {
		t.Errorf("saved %v, want [false]", s.saved)
	}
	if !strings.Contains(raw, "a=d") {
		t.Errorf("turning off sent %q, want the terminal's image freed", raw)
	}
	if m.ArtworkCleanup() == "" {
		t.Error("no cleanup at exit for the image the terminal held")
	}
	m, _ = playAndOpenInfo(t, m)
	if hasArt(m) || f.calls != 1 {
		t.Errorf("off: artwork shown %v, %d loads; want none and no new load", hasArt(m), f.calls)
	}

	m = backToSettings(t, m)
	m, _ = toggle(t, m)
	if got := artworkRow(t, m); got != "Artwork in Track Info On" {
		t.Errorf("row = %q, want On", got)
	}
	if !slices.Equal(s.saved, []bool{false, true}) {
		t.Errorf("saved %v, want [false true]", s.saved)
	}
	m, _ = playAndOpenInfo(t, m)
	if !hasArt(m) || f.calls != 2 {
		t.Errorf("on again: artwork shown %v after %d loads; want it loaded again", hasArt(m), f.calls)
	}
}

func TestSettingsKeyBarSaysChange(t *testing.T) {
	m := settingsModel(t, &fakeArt{}, &fakeArtworkSaver{})
	bar := stripAnsi(m.View().Content)
	if !strings.Contains(bar, "Change") || strings.Contains(bar, "Open") {
		t.Errorf("the key bar on a setting does not say Enter changes it:\n%s", bar)
	}
	m = libPress(t, m, "esc")
	if bar := stripAnsi(m.View().Content); !strings.Contains(bar, "Open") || strings.Contains(bar, "Change") {
		t.Errorf("the root's key bar:\n%s", bar)
	}
}
