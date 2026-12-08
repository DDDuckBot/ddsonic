package library

// ddsonic: choosing a sound by name from the command line (#274).

import (
	"slices"
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/internal/ambient"
)

var pickRecordings = []ambient.Recording{
	{ID: "rain", Title: "Rain"},
	{ID: "spaceship-1", Title: "Spaceship 1", Description: "Steady spacecraft cockpit hum"},
}

// A sound is named by its ID or its title, in any case, and plays with the
// rest of its list queued, as Enter on it in the menu does.
func TestPickSoundByIDOrTitle(t *testing.T) {
	for _, tc := range []struct {
		name      string
		wantPaths []string
		wantAt    int
	}{
		{"pink", []string{"ddsonic-noise:white", "ddsonic-noise:pink", "ddsonic-noise:brown", "ddsonic-noise:gray"}, 1},
		{"Gray Noise", []string{"ddsonic-noise:white", "ddsonic-noise:pink", "ddsonic-noise:brown", "ddsonic-noise:gray"}, 3},
		{" spaceship 1 ", []string{"ddsonic-ambient:rain", "ddsonic-ambient:spaceship-1"}, 1},
		{"RAIN", []string{"ddsonic-ambient:rain", "ddsonic-ambient:spaceship-1"}, 0},
		{"spaceship-1", []string{"ddsonic-ambient:rain", "ddsonic-ambient:spaceship-1"}, 1},
	} {
		tracks, at, err := PickSound(tc.name, pickRecordings)
		if err != nil {
			t.Errorf("PickSound(%q): %v", tc.name, err)
			continue
		}
		var paths []string
		for _, tr := range tracks {
			paths = append(paths, tr.Path)
			if !tr.Realtime {
				t.Errorf("PickSound(%q): %s is not Realtime", tc.name, tr.Path)
			}
		}
		if !slices.Equal(paths, tc.wantPaths) || at != tc.wantAt {
			t.Errorf("PickSound(%q) = %v at %d, want %v at %d", tc.name, paths, at, tc.wantPaths, tc.wantAt)
		}
	}
}

// A name that is no sound's, or only part of one, plays nothing and says
// how to list them; so does an ambient recording that is not offered.
func TestPickSoundRefusesUnknownNames(t *testing.T) {
	for _, tc := range []struct {
		name       string
		recordings []ambient.Recording
	}{
		{"", pickRecordings},
		{"spaceship", pickRecordings},
		{"purple", pickRecordings},
		{"ddsonic-noise:pink", pickRecordings},
		{"rain", nil},
	} {
		tracks, _, err := PickSound(tc.name, tc.recordings)
		if err == nil || tracks != nil {
			t.Errorf("PickSound(%q) = %v, %v; want an error and nothing", tc.name, tracks, err)
			continue
		}
		if !strings.Contains(err.Error(), `"ddsonic sound list"`) {
			t.Errorf("PickSound(%q) error %q does not say how to list the sounds", tc.name, err)
		}
	}
}

// The listing names every sound in menu order, under its list.
func TestSoundNamesInMenuOrder(t *testing.T) {
	var got []string
	for _, s := range SoundNames(pickRecordings) {
		got = append(got, s.List+"/"+s.ID+"/"+s.Title)
	}
	want := []string{
		"Ambient Sounds/rain/Rain",
		"Ambient Sounds/spaceship-1/Spaceship 1",
		"Generated Noise/white/White noise",
		"Generated Noise/pink/Pink noise",
		"Generated Noise/brown/Brown noise",
		"Generated Noise/gray/Gray noise",
	}
	if !slices.Equal(got, want) {
		t.Errorf("SoundNames = %v, want %v", got, want)
	}
}
