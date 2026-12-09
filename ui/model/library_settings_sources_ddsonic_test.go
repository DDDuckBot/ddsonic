package model

// ddsonic: Settings → Music Sources → Local, Radio and Spotify → Enabled
// (#318): saved for the next launch, shown as in effect until then, and
// never starting or stopping playback.

import (
	"errors"
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/config"
)

// sourceSaver records the sources and values Settings saves.
type sourceSaver struct {
	saved []string
	err   error
}

func (s *sourceSaver) save(source string, on bool) error {
	if s.err != nil {
		return s.err
	}
	s.saved = append(s.saved, source+"="+onOff(on))
	return nil
}

// sourcesModel is categoriesModel playing its queue, with source
// enablement as given and Music Sources → name open.
func sourcesModel(t *testing.T, name string, enabled map[string]bool, setUp map[string]bool, s *sourceSaver) (Model, *playbackFakeEngine) {
	t.Helper()
	m, engine := categoriesModel(t, &fakeArtworkSaver{}, &fakeArtworkSaver{}, false)
	engine.playing = true
	for _, src := range config.Sources {
		up, ok := setUp[src]
		m.SetSourceEnabledSetting(src, enabled[src], !ok || up, s.save)
	}
	m = openCategory(t, m, "Music Sources")
	m = selectRow(t, m, name)
	m = libPress(t, m, "enter")
	if want := "Music / Settings / Music Sources / " + name; libCrumb(m) != want {
		t.Fatalf("at %q, want %q", libCrumb(m), want)
	}
	return selectRow(t, m, "Enabled"), engine
}

func TestSourceEnabledSavesForTheNextLaunch(t *testing.T) {
	s := &sourceSaver{}
	m, engine := sourcesModel(t, "Radio", map[string]bool{config.SourceRadio: true}, nil, s)
	if got := screenRow(t, m, "Enabled"); got != "Enabled On" {
		t.Fatalf("setup: row %q, want On", got)
	}
	for i, want := range []string{"Off at next launch", "On", "Off at next launch"} {
		m = libPress(t, m, "enter")
		if got := screenRow(t, m, "Enabled"); got != "Enabled "+want {
			t.Errorf("Enter %d: row %q, want %s", i+1, got, want)
		}
	}
	if got := strings.Join(s.saved, " "); got != "radio=Off radio=On radio=Off" {
		t.Errorf("saved %s", got)
	}
	if !engine.playing || engine.stopCalls != 0 || len(engine.playCalls) != 0 {
		t.Errorf("playback changed: playing %v, stops %d, plays %v", engine.playing, engine.stopCalls, engine.playCalls)
	}
	if view := stripAnsi(m.View().Content); !strings.Contains(view, "Radio: Off at next launch") {
		t.Errorf("the status does not say when it applies:\n%s", view)
	}
}

// A source off now shows Off, and turning it on is pending.
func TestSourceEnabledFromOff(t *testing.T) {
	s := &sourceSaver{}
	m, _ := sourcesModel(t, "Local", map[string]bool{}, nil, s)
	if got := screenRow(t, m, "Enabled"); got != "Enabled Off" {
		t.Fatalf("setup: row %q, want Off", got)
	}
	m = libPress(t, m, "enter")
	if got := screenRow(t, m, "Enabled"); got != "Enabled On at next launch" {
		t.Errorf("row %q, want On at next launch", got)
	}
}

// A failed save changes nothing and says why.
func TestSourceEnabledFailedSave(t *testing.T) {
	m, _ := sourcesModel(t, "Radio", map[string]bool{config.SourceRadio: true}, nil, &sourceSaver{err: errors.New("disk full")})
	m = libPress(t, m, "enter")
	if got := screenRow(t, m, "Enabled"); got != "Enabled On" {
		t.Errorf("row %q, want On", got)
	}
	if view := stripAnsi(m.View().Content); !strings.Contains(view, "Radio not changed: disk full") {
		t.Errorf("the failure is not shown:\n%s", view)
	}
}

// Spotify without its [spotify] section is not set up; Settings does not
// set it up, and says where that is done.
func TestSourceEnabledSpotifyNotSetUp(t *testing.T) {
	s := &sourceSaver{}
	m, _ := sourcesModel(t, "Spotify", map[string]bool{}, map[string]bool{config.SourceSpotify: false}, s)
	if got := screenRow(t, m, "Enabled"); got != "Enabled Not set up" {
		t.Fatalf("row %q, want Not set up", got)
	}
	m = libPress(t, m, "enter")
	if len(s.saved) != 0 {
		t.Errorf("saved %v", s.saved)
	}
	if view := stripAnsi(m.View().Content); !strings.Contains(view, "Spotify is not set up: run ddsonic setup") {
		t.Errorf("no hint:\n%s", view)
	}
}
