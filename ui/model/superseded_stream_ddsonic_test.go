package model

// ddsonic: #107. A stream start still connecting when the user starts a local
// file must not leave the player showing "Buffering" for the local file.

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/ui"
)

const supersededLocalPath = "/nonexistent/issue107/local.mp3"

func supersededStreamModel() (Model, *playbackFakeEngine) {
	player := &playbackFakeEngine{}
	pl := playlist.New()
	pl.Replace([]playlist.Track{
		{Title: "Radio", Path: "https://example.invalid/live.mp3", Stream: true},
		{Title: "Local", Path: supersededLocalPath, DurationSecs: 100},
		{Title: "Next", Path: "/nonexistent/issue107/next.mp3", DurationSecs: 100},
	})
	m := Model{player: player, playlist: pl, focus: focusPlaylist, vis: ui.NewVisualizer(float64(player.SampleRate()))}
	m.SetVisualizer("none")
	return m, player
}

func pressEnterAt(m Model, cursor int) (Model, tea.Cmd) {
	m.plCursor = cursor
	updated, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	return updated.(Model), cmd
}

func TestLocalStartSupersedingStreamStartIsNotBuffering(t *testing.T) {
	m, p := supersededStreamModel()
	m, streamCmd := pressEnterAt(m, 0)
	if !m.buffering {
		t.Fatal("setup: stream start did not begin buffering")
	}
	m, _ = pressEnterAt(m, 1)
	if len(p.playCalls) != 1 || p.playCalls[0] != supersededLocalPath {
		t.Fatalf("setup: local start did not play synchronously, playCalls=%v", p.playCalls)
	}

	// The superseded stream start reports back late and is dropped as stale.
	updated, _ := m.Update(streamPlayedFrom(t, streamCmd))
	m = updated.(Model)

	if m.buffering {
		t.Error("buffering is set while the local track plays")
	}
	if status := m.renderTimeStatus(); strings.Contains(status, "Buffering") {
		t.Errorf("status line = %q while the local track plays", status)
	}

	// Enter on the playing local track restarts it instead of being
	// swallowed as "still buffering".
	before := len(p.playCalls)
	m, _ = pressEnterAt(m, 1)
	if len(p.playCalls) == before {
		t.Errorf("Enter on the playing local track was ignored, playCalls=%v", p.playCalls)
	}
}

func TestLocalTrackSupersedingStreamStartAdvancesWhenDrained(t *testing.T) {
	m, p := supersededStreamModel()
	m, _ = pressEnterAt(m, 0)
	m, _ = pressEnterAt(m, 1)

	p.drained = true
	updated, _ := m.Update(tickMsg(time.Now()))
	m = updated.(Model)

	if got := m.playlist.Index(); got != 2 {
		t.Errorf("playlist index = %d after the local track drained, want 2", got)
	}
}
