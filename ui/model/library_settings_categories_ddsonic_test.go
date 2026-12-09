package model

// ddsonic: Settings' categories (#318): Appearance (Artwork in Track Info,
// Border, Keyboard Hints, Theme), General (Auto Play) and Metadata & Lyrics
// (Metadata Enrichment), each alphabetized. Border applies at once; Auto Play is the
// saved default for the next launch and never starts playback.

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/library"
)

// categoriesModel is the library with an album, a queue of three tracks not
// playing, and Settings last; the border on and saved by border, Auto Play
// saved as autoPlay and saved by play, at 120×40, with Settings open.
func categoriesModel(t *testing.T, border, play *fakeArtworkSaver, autoPlay bool) (Model, *playbackFakeEngine) {
	t.Helper()
	engine := &playbackFakeEngine{}
	root := library.Menu("Music",
		library.Entry{Title: "Local", Open: library.Menu("Local")},
		library.Entry{Title: "Settings", Open: library.Settings()},
	)
	m := newLibraryModel(root)
	m.player = engine
	m.playlist.Add(tracksOf("I", "II", "III")...)
	m.SetFrameBorder(true)
	m.SetArtworkSetting(true, nil, nil)
	m.SetBorderSetting(border.save)
	m.SetAutoPlaySetting(autoPlay, play.save)
	m = resized(t, m, 120, 40)
	m = libPress(t, m, "G")
	m = libPress(t, m, "l")
	if libCrumb(m) != "Music / Settings" {
		t.Fatalf("setup: at %q, want Settings", libCrumb(m))
	}
	return m, engine
}

// openCategory moves to the category titled name in Settings and opens it
// with Enter.
func openCategory(t *testing.T, m Model, name string) Model {
	t.Helper()
	m = libPress(t, m, "g")
	for range len(m.libTop().entries) {
		if m.libTop().entries[m.libTop().cursor].Title == name {
			m = libPress(t, m, "enter")
			if want := "Music / Settings / " + name; libCrumb(m) != want {
				t.Fatalf("at %q, want %q", libCrumb(m), want)
			}
			return m
		}
		m = libPress(t, m, "j")
	}
	t.Fatalf("Settings has no %q", name)
	return m
}

// selectRow moves to the row titled name.
func selectRow(t *testing.T, m Model, name string) Model {
	t.Helper()
	m = libPress(t, m, "g")
	for range len(m.libTop().entries) {
		if m.libTop().entries[m.libTop().cursor].Title == name {
			return m
		}
		m = libPress(t, m, "j")
	}
	t.Fatalf("%q has no row %q", libCrumb(m), name)
	return m
}

// screenRow is the screen's row holding title, its words joined by spaces.
func screenRow(t *testing.T, m Model, title string) string {
	t.Helper()
	for line := range strings.SplitSeq(stripAnsi(m.View().Content), "\n") {
		if strings.Contains(line, title) {
			return strings.Join(strings.Fields(strings.Trim(line, "│> ")), " ")
		}
	}
	t.Fatalf("no %q row:\n%s", title, stripAnsi(m.View().Content))
	return ""
}

func titlesOf(entries []library.Entry) []string {
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.Title
	}
	return out
}

// Settings, last in Music, lists its categories A–Z; each holds its
// settings A–Z, and none is empty.
func TestSettingsCategoriesAreAlphabetizedAndReachable(t *testing.T) {
	m, _ := categoriesModel(t, &fakeArtworkSaver{}, &fakeArtworkSaver{}, false)
	cats := titlesOf(m.libTop().entries)
	if want := []string{"Appearance", "General", "Metadata & Lyrics", "Music Sources", "Playback", "Sorting"}; !slices.Equal(cats, want) {
		t.Fatalf("categories = %q, want %q", cats, want)
	}
	for _, tt := range []struct {
		category string
		rows     []string
	}{
		{"Appearance", []string{"Artwork in Track Info", "Border", "Keyboard Hints", "Theme"}},
		{"General", []string{"Auto Play"}},
		{"Metadata & Lyrics", []string{"Metadata Enrichment"}},
		{"Playback", []string{"Volume Normalization"}},
		{"Sorting", []string{"Albums"}}, // Homeward §16
	} {
		m = openCategory(t, m, tt.category)
		entries := m.libTop().entries
		if got := titlesOf(entries); !slices.Equal(got, tt.rows) {
			t.Errorf("%s = %q, want %q", tt.category, got, tt.rows)
		}
		for _, e := range entries {
			if e.Intent != library.IntentSetting || e.Detail == "" {
				t.Errorf("%s → %s is not a setting showing its value: %+v", tt.category, e.Title, e)
			}
		}
		m = libPress(t, m, "esc")
		if libCrumb(m) != "Music / Settings" || m.libTop().entries[m.libTop().cursor].Title != tt.category {
			t.Fatalf("Esc from %s: at %q, want Settings on it", tt.category, libCrumb(m))
		}
	}
}

// Enter on Border saves it and redraws the frame at once, without and
// then with its border; the row shows the value.
func TestBorderSettingAppliesAtOnce(t *testing.T) {
	s := &fakeArtworkSaver{}
	m, _ := categoriesModel(t, s, &fakeArtworkSaver{}, false)
	m = selectRow(t, openCategory(t, m, "Appearance"), "Border")
	if got := screenRow(t, m, "Border"); got != "Border On" || !m.layout.border || !strings.Contains(m.View().Content, "╭") {
		t.Fatalf("setup: row %q, border drawn %v", got, m.layout.border)
	}
	m = libPress(t, m, "enter")
	if got := screenRow(t, m, "Border"); got != "Border Off" {
		t.Errorf("row = %q, want Off", got)
	}
	if m.layout.border || strings.Contains(m.View().Content, "╭") {
		t.Errorf("the border is still drawn:\n%s", stripAnsi(m.View().Content))
	}
	m = libPress(t, m, "enter")
	if got := screenRow(t, m, "Border"); got != "Border On" || !m.layout.border || !strings.Contains(m.View().Content, "╭") {
		t.Errorf("on again: row %q, border drawn %v", got, m.layout.border)
	}
	if !slices.Equal(s.saved, []bool{false, true}) {
		t.Errorf("saved %v, want [false true]", s.saved)
	}
}

// A Border save that fails changes nothing on screen and says why.
func TestBorderSettingFailedSaveChangesNothing(t *testing.T) {
	m, _ := categoriesModel(t, &fakeArtworkSaver{err: errors.New("disk full")}, &fakeArtworkSaver{}, false)
	m = selectRow(t, openCategory(t, m, "Appearance"), "Border")
	m = libPress(t, m, "enter")
	if got := screenRow(t, m, "Border"); got != "Border On" || !m.layout.border || !m.lib.border {
		t.Errorf("after a failed save: row %q, border %v; want it still On", got, m.layout.border)
	}
	if view := stripAnsi(m.View().Content); !strings.Contains(view, "Border not changed") || !strings.Contains(view, "disk full") {
		t.Errorf("the failure is not shown:\n%s", view)
	}
}

// Enter on Auto Play saves the default for the next launch, says so, and
// plays nothing: the queue stays stopped and this launch's auto-play is
// left as it was.
func TestAutoPlaySettingSavesForTheNextLaunchAndPlaysNothing(t *testing.T) {
	s := &fakeArtworkSaver{}
	m, engine := categoriesModel(t, &fakeArtworkSaver{}, s, false)
	m = openCategory(t, m, "General")
	if view := stripAnsi(m.View().Content); !strings.Contains(view, "next launch") {
		t.Errorf("General does not say Auto Play applies from the next launch:\n%s", view)
	}
	if got := screenRow(t, m, "Auto Play"); got != "Auto Play Off" {
		t.Fatalf("setup: row %q, want Off", got)
	}
	for i, want := range []string{"On", "Off", "On"} {
		updated, cmd := m.Update(libKey("enter"))
		m = updated.(Model)
		for _, msg := range msgsOf(cmd) {
			updated, _ = m.Update(msg)
			m = updated.(Model)
		}
		if got := screenRow(t, m, "Auto Play"); got != "Auto Play "+want {
			t.Errorf("Enter %d: row %q, want %s", i+1, got, want)
		}
		if engine.playing || len(engine.playCalls) != 0 || m.autoPlay {
			t.Fatalf("Enter %d started playback: playing %v, plays %v, autoPlay %v", i+1, engine.playing, engine.playCalls, m.autoPlay)
		}
	}
	if !slices.Equal(s.saved, []bool{true, false, true}) {
		t.Errorf("saved %v, want [true false true]", s.saved)
	}
	if view := stripAnsi(m.View().Content); !strings.Contains(view, "Auto Play: On") || !strings.Contains(view, "next launch") {
		t.Errorf("the status does not say when it applies:\n%s", view)
	}
}

// A failed Auto Play save changes nothing and says why.
func TestAutoPlaySettingFailedSaveChangesNothing(t *testing.T) {
	m, engine := categoriesModel(t, &fakeArtworkSaver{}, &fakeArtworkSaver{err: errors.New("disk full")}, true)
	m = openCategory(t, m, "General")
	m = libPress(t, m, "enter")
	if got := screenRow(t, m, "Auto Play"); got != "Auto Play On" {
		t.Errorf("after a failed save the row = %q, want it still On", got)
	}
	if view := stripAnsi(m.View().Content); !strings.Contains(view, "Auto Play not changed") || !strings.Contains(view, "disk full") {
		t.Errorf("the failure is not shown:\n%s", view)
	}
	if engine.playing || m.autoPlay {
		t.Error("a failed save started playback")
	}
}

// The row shows the saved default, not this launch's --auto-play or
// --no-auto-play.
func TestAutoPlaySettingShowsTheSavedDefault(t *testing.T) {
	m, _ := categoriesModel(t, &fakeArtworkSaver{}, &fakeArtworkSaver{}, true)
	m.SetAutoPlay(false) // --no-auto-play
	m = openCategory(t, m, "General")
	if got := screenRow(t, m, "Auto Play"); got != "Auto Play On" {
		t.Errorf("row = %q, want the saved On", got)
	}
}
