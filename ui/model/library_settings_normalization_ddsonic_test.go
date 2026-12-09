package model

// ddsonic (#261 §14): Settings → Playback → Volume Normalization. Enter
// steps through Off, Track and Album and saves the choice; it applies from
// the next track.

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/library"
)

type fakeModeSaver struct {
	saved []string
	err   error
}

func (s *fakeModeSaver) save(mode string) error {
	if s.err != nil {
		return s.err
	}
	s.saved = append(s.saved, mode)
	return nil
}

// normalizationModel is the library with Settings last, Volume
// Normalization configured as mode and saved by s, open at Settings →
// Playback on its row.
func normalizationModel(t *testing.T, mode string, s *fakeModeSaver) Model {
	t.Helper()
	root := library.Menu("Music",
		library.Entry{Title: "Local", Open: library.Menu("Local")},
		library.Entry{Title: "Settings", Open: library.Settings()},
	)
	m := newLibraryModel(root)
	m.SetNormalizationSetting(mode, s.save)
	m = resized(t, m, 120, 40)
	m = libPress(t, m, "G")
	m = libPress(t, m, "l")
	m = openCategory(t, m, "Playback")
	return selectRow(t, m, "Volume Normalization")
}

// normalizationRow is Volume Normalization's row as the screen shows it.
func normalizationRow(t *testing.T, m Model) string {
	t.Helper()
	for line := range strings.SplitSeq(stripAnsi(m.View().Content), "\n") {
		if row := strings.Join(strings.Fields(strings.Trim(line, "│> ")), " "); strings.HasPrefix(row, "Volume Normalization ") {
			return row
		}
	}
	t.Fatalf("no Volume Normalization row:\n%s", stripAnsi(m.View().Content))
	return ""
}

// Off is the default. Enter steps Off → Track → Album → Off, saving each
// and saying it applies from the next track; Playback's note says what
// it reads and what it leaves alone.
func TestVolumeNormalizationStepsAndSaves(t *testing.T) {
	s := &fakeModeSaver{}
	m := normalizationModel(t, "", s)
	if got := normalizationRow(t, m); got != "Volume Normalization Off" {
		t.Errorf("default row %q", got)
	}
	view := strings.Join(strings.Fields(stripAnsi(m.View().Content)), " ")
	for _, want := range []string{"ReplayGain", "Local files", "Spotify"} {
		if !strings.Contains(view, want) {
			t.Errorf("Playback's note does not mention %q:\n%s", want, view)
		}
	}
	for i, want := range []string{"Track", "Album", "Off"} {
		m = enter(t, m)
		if got := normalizationRow(t, m); got != "Volume Normalization "+want {
			t.Errorf("Enter %d: row %q, want %s", i+1, got, want)
		}
		if status := stripAnsi(m.View().Content); !strings.Contains(status, "Volume Normalization: "+want+" from the next track") {
			t.Errorf("Enter %d: status does not say %s from the next track:\n%s", i+1, want, status)
		}
	}
	if want := []string{"track", "album", "off"}; !slices.Equal(s.saved, want) {
		t.Errorf("saved %q, want %q", s.saved, want)
	}
	if got := libKeyLabel(m, "enter"); got != "Change" {
		t.Errorf("Enter is %q, want Change", got)
	}
}

// A configured mode shows as it is; a save that fails keeps it and says
// why.
func TestVolumeNormalizationFailedSaveKeepsTheMode(t *testing.T) {
	s := &fakeModeSaver{err: errors.New("disk full")}
	m := normalizationModel(t, "album", s)
	if got := normalizationRow(t, m); got != "Volume Normalization Album" {
		t.Errorf("row %q", got)
	}
	m = enter(t, m)
	if got := normalizationRow(t, m); got != "Volume Normalization Album" {
		t.Errorf("after a failed save: row %q, want Album", got)
	}
	if status := stripAnsi(m.View().Content); !strings.Contains(status, "Volume Normalization not changed: disk full") {
		t.Errorf("status does not say why:\n%s", status)
	}
}
