package model

// ddsonic: the Library's Settings menu, with Artwork in Track Info.

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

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
// Settings → Appearance open.
func settingsModel(t *testing.T, f *fakeArt, s *fakeArtworkSaver) Model {
	t.Helper()
	_, m := settingsModelFrom(t, f, s, true)
	return m
}

// settingsModelFrom is settingsModel with artwork configured on or off. It
// also returns the model as main keeps it: the copy made before the program
// runs, on which main frees, after a signal, the image the terminal holds
// (ArtworkCleanup).
func settingsModelFrom(t *testing.T, f *fakeArt, s *fakeArtworkSaver, on bool) (pre, m Model) {
	t.Helper()
	album := library.TrackLevel("Mahler 5", nil, func(context.Context) ([]playlist.Track, error) {
		return tracksOf("I", "II", "III"), nil
	})
	root := library.Menu("Music",
		library.Entry{Title: "Local", Open: library.Menu("Local", library.Entry{Title: "Mahler 5", Open: album})},
		library.Entry{Title: "Settings", Open: library.Settings()},
	)
	m = newLibraryModel(root)
	m.player = &soundEngine{playbackFakeEngine: &playbackFakeEngine{}, speed: 1}
	m.SetFrameBorder(true)
	m.SetArtworkSetting(on, f.load, s.save)
	pre = m
	m = resized(t, m, 120, 40)
	m = libPress(t, m, "G")
	m = libPress(t, m, "l")
	m = libPress(t, m, "l")
	if libCrumb(m) != "Music / Settings / Appearance" {
		t.Fatalf("setup: at %q, want Settings → Appearance", libCrumb(m))
	}
	return pre, m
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

// playAndOpenInfo goes back from Settings → Appearance to Local, plays the album and opens the queue's
// track info.
func playAndOpenInfo(t *testing.T, m Model) (Model, string) {
	t.Helper()
	for _, k := range []string{"esc", "esc", "g", "l", "l", "enter", "tab"} {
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
// Settings → Appearance.
func backToSettings(t *testing.T, m Model) Model {
	t.Helper()
	m, _ = press(t, m, "i")
	for _, k := range []string{"tab", "esc", "esc", "G", "l", "l"} {
		m = libPress(t, m, k)
	}
	if libCrumb(m) != "Music / Settings / Appearance" {
		t.Fatalf("setup: at %q, want Settings → Appearance", libCrumb(m))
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

// After a signal, main frees the terminal's image with the model it kept
// from before the program ran (main.go). Artwork turned on in Settings, or
// turned off and on again, is freed there too, as is artwork turned off
// with its image still with the terminal.
func TestArtworkSettingCleanupFromThePreRunModel(t *testing.T) {
	for _, tt := range []struct {
		name    string
		config  bool
		toggles int  // Enters in Settings before the image is shown
		offLast bool // one more Enter, after the image is shown
	}{
		{"configured off, turned on", false, 1, false},
		{"configured on, turned off and on again", true, 2, false},
		{"configured on, image shown, turned off", true, 0, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeArt{have: map[string]bool{"audio:I": true}}
			pre, m := settingsModelFrom(t, f, &fakeArtworkSaver{}, tt.config)
			for range tt.toggles {
				m, _ = toggle(t, m)
			}
			m, _ = playAndOpenInfo(t, m)
			if !hasArt(m) {
				t.Fatalf("setup: no artwork shown:\n%s", stripAnsi(m.View().Content))
			}
			if tt.offLast {
				m = backToSettings(t, m)
				m, _ = toggle(t, m)
				if got := artworkRow(t, m); got != "Artwork in Track Info Off" {
					t.Fatalf("setup: row = %q, want Off", got)
				}
			}
			if !strings.Contains(m.ArtworkCleanup(), "a=d") {
				t.Errorf("the running model frees nothing at exit: %q", m.ArtworkCleanup())
			}
			if !strings.Contains(pre.ArtworkCleanup(), "a=d") {
				t.Errorf("main's pre-run model frees nothing at exit: %q", pre.ArtworkCleanup())
			}
		})
	}
}

// Quitting through Update frees the image of artwork turned on in
// Settings, as it does artwork configured on (TestQuitFreesTheImage).
func TestArtworkSettingQuitFreesTheImage(t *testing.T) {
	f := &fakeArt{have: map[string]bool{"audio:I": true}}
	_, m := settingsModelFrom(t, f, &fakeArtworkSaver{}, false)
	m, _ = toggle(t, m)
	m, _ = playAndOpenInfo(t, m)
	if !hasArt(m) {
		t.Fatal("setup: no artwork shown")
	}
	updated, cmd := m.Update(queueKey("q"))
	if raw := rawOf(msgsOf(cmd)); !strings.Contains(raw, "a=d") || !updated.(Model).quitting {
		t.Errorf("quitting sent %q, want the image freed", raw)
	}
}

// openInfoHolding opens the info view and runs what it starts, but holds
// back the messages of kinds hold: a load or a write still on its way.
func openInfoHolding(t *testing.T, m Model, hold func(tea.Msg) bool) (Model, []tea.Msg) {
	t.Helper()
	for _, k := range []string{"esc", "esc", "g", "l", "l", "enter", "tab"} {
		m = libPress(t, m, k)
	}
	updated, cmd := m.Update(queueKey("i"))
	m = updated.(Model)
	var held []tea.Msg
	pending := msgsOf(cmd)
	for len(pending) > 0 {
		msg := pending[0]
		pending = pending[1:]
		switch msg.(type) {
		case artworkLoadedMsg, artworkWrittenMsg:
			if hold(msg) {
				held = append(held, msg)
				continue
			}
			updated, next := m.Update(msg)
			m = updated.(Model)
			pending = append(pending, msgsOf(next)...)
		}
	}
	return m, held
}

// An image write still on its way when artwork is turned off may land
// after the delete: main's pre-run model frees the image again at exit, and
// the late acknowledgement changes nothing.
func TestArtworkSettingOffWithAWriteInFlight(t *testing.T) {
	f := &fakeArt{have: map[string]bool{"audio:I": true}}
	pre, m := settingsModelFrom(t, f, &fakeArtworkSaver{}, false)
	m, _ = toggle(t, m) // on, in Settings
	m, held := openInfoHolding(t, m, func(msg tea.Msg) bool { _, ok := msg.(artworkWrittenMsg); return ok })
	if len(held) != 1 || !hasArt(m) {
		t.Fatalf("setup: %d writes held, artwork shown %v", len(held), hasArt(m))
	}
	m = backToSettings(t, m)
	m, raw := toggle(t, m)
	if !strings.Contains(raw, "a=d") {
		t.Errorf("turning off sent %q, want the image freed", raw)
	}
	updated, cmd := m.Update(held[0])
	m = updated.(Model)
	if raw := rawOf(msgsOf(cmd)); raw != "" || m.lib.art != nil {
		t.Errorf("the late acknowledgement sent %q, artwork %v; want nothing", raw, m.lib.art != nil)
	}
	for name, model := range map[string]Model{"running": m, "pre-run": pre} {
		if !strings.Contains(model.ArtworkCleanup(), "a=d") {
			t.Errorf("the %s model frees nothing at exit", name)
		}
	}
}

// A load still on its way when artwork is turned off is dropped; turned on
// again, the next open loads afresh and shows it.
func TestArtworkSettingOffWithALoadInFlight(t *testing.T) {
	f := &fakeArt{have: map[string]bool{"audio:I": true}}
	pre, m := settingsModelFrom(t, f, &fakeArtworkSaver{}, true)
	m, held := openInfoHolding(t, m, func(msg tea.Msg) bool { _, ok := msg.(artworkLoadedMsg); return ok })
	if len(held) != 1 || hasArt(m) {
		t.Fatalf("setup: %d loads held, artwork shown %v", len(held), hasArt(m))
	}
	m = backToSettings(t, m)
	m, raw := toggle(t, m)
	if raw != "" {
		t.Errorf("turning off with no image sent %q", raw)
	}
	updated, cmd := m.Update(held[0])
	m = updated.(Model)
	if raw := rawOf(msgsOf(cmd)); raw != "" || m.lib.art != nil {
		t.Errorf("the late load sent %q, artwork %v; want it dropped", raw, m.lib.art != nil)
	}
	if pre.ArtworkCleanup() != "" || m.ArtworkCleanup() != "" {
		t.Errorf("cleanup with no image ever sent: %q, %q", pre.ArtworkCleanup(), m.ArtworkCleanup())
	}
	m, _ = toggle(t, m)
	m, _ = playAndOpenInfo(t, m)
	if !hasArt(m) || f.calls != 2 {
		t.Errorf("on again: artwork shown %v after %d loads; want it loaded afresh", hasArt(m), f.calls)
	}
	if !strings.Contains(pre.ArtworkCleanup(), "a=d") {
		t.Error("main's pre-run model frees nothing at exit")
	}
}
