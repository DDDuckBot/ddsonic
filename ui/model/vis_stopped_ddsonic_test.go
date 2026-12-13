package model

import (
	"errors"
	"slices"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/ui"
)

// #180: the audio tap keeps the last frames it was given after playback
// stops, whether by Stop, clearing the queue, the queue's last track ending
// or failing (player/vis_tap_lifecycle_ddsonic_test.go). The visualizer must
// not keep drawing them once nothing plays. Natural decay to rest, the
// decorative modes' own animation and a playing track's animation stay.

// tapEngine reads as the real tap does: what was last written stays
// readable whatever the playback state. empty is a tap that holds nothing,
// the control for what a stopped visualizer should draw.
type tapEngine struct {
	*samplingFakeEngine
	empty bool
}

func (f *tapEngine) SamplesInto(dst []float64) int {
	if f.empty {
		return 0
	}
	return f.samplingFakeEngine.SamplesInto(dst)
}

func (f *tapEngine) WaveformSamplesInto(dst []float64) int {
	if f.empty {
		return 0
	}
	return f.samplingFakeEngine.WaveformSamplesInto(dst)
}

func (f *tapEngine) StereoSamplesInto(dst [][2]float64) int {
	if f.empty {
		return 0
	}
	return f.samplingFakeEngine.StereoSamplesInto(dst)
}

// visTapModel is a model playing the first of tracks in mode.
func visTapModel(mode ui.VisMode, tracks ...playlist.Track) (*Model, *tapEngine) {
	p := &tapEngine{samplingFakeEngine: &samplingFakeEngine{playbackFakeEngine: &playbackFakeEngine{playing: true}}}
	pl := playlist.New()
	if len(tracks) > 0 {
		pl.Replace(tracks)
		pl.SetIndex(0)
	}
	m := &Model{player: p, vis: ui.NewVisualizer(float64(p.SampleRate())), playlist: pl, width: 80, height: 24}
	m.recomputeLayout()
	m.vis.SetMode(mode)
	return m, p
}

// runVisTicks ticks the model's visualizer at the model's own cadence for d.
func runVisTicks(m *Model, now time.Time, d time.Duration) time.Time {
	for end := now.Add(d); now.Before(end); {
		now = now.Add(m.tickInterval())
		m.tickVisualizer(now)
	}
	return now
}

func visibleVisModes() []ui.VisMode {
	var modes []ui.VisMode
	for mode := range ui.VisCount {
		v := ui.NewVisualizer(44100)
		v.SetMode(mode)
		if mode != ui.VisNone && v.Mode == mode {
			modes = append(modes, mode)
		}
	}
	return modes
}

func TestStoppedVisualizerDrawsNoStaleTapAudio(t *testing.T) {
	tracks := []playlist.Track{{Title: "Last", Path: "last.flac", DurationSecs: 1}}
	ends := []struct {
		name string
		end  func(m *Model, p *tapEngine, now time.Time)
	}{
		{"stop", func(m *Model, _ *tapEngine, _ time.Time) {
			m.handleKey(tea.KeyPressMsg{Text: "s"})
		}},
		{"clear queue", func(m *Model, _ *tapEngine, _ time.Time) {
			m.libClearQueue()
		}},
		{"natural completion", func(m *Model, p *tapEngine, now time.Time) {
			p.drained = true
			updated, _ := m.Update(tickMsg(now))
			*m = updated.(Model)
		}},
		{"decoder failure", func(m *Model, p *tapEngine, now time.Time) {
			p.drained = true
			p.streamErr = errors.New("synthetic decode error")
			updated, _ := m.Update(tickMsg(now))
			*m = updated.(Model)
		}},
		{"pause", func(m *Model, _ *tapEngine, _ time.Time) {
			m.handleKey(tea.KeyPressMsg{Text: "space"})
		}},
	}
	for _, end := range ends {
		t.Run(end.name, func(t *testing.T) {
			for _, mode := range visibleVisModes() {
				stale, sp := visTapModel(mode, tracks...)
				ctrl, cp := visTapModel(mode, tracks...)
				base := time.Unix(100, 0)
				now := runVisTicks(stale, base, 2*time.Second)
				runVisTicks(ctrl, base, 2*time.Second)

				end.end(stale, sp, now)
				end.end(ctrl, cp, now)
				cp.empty = true
				if sp.IsPlaying() && !sp.IsPaused() {
					t.Fatalf("%s: still playing after %s", stale.vis.ModeName(), end.name)
				}

				runVisTicks(stale, now, 5*time.Second)
				runVisTicks(ctrl, now, 5*time.Second)
				if got, want := stale.vis.Render(), ctrl.vis.Render(); got != want {
					t.Errorf("%s after %s draws the stopped track's samples:\n%s\nwant, as with an empty tap:\n%s",
						stale.vis.ModeName(), end.name, got, want)
				}
			}
		})
	}
}

// Stopping eases the bars down; it does not blank them at once.
func TestStoppedVisualizerKeepsNaturalDecay(t *testing.T) {
	m, p := visTapModel(ui.VisBars, playlist.Track{Title: "Last", Path: "last.flac"})
	now := runVisTicks(m, time.Unix(100, 0), 2*time.Second)
	playing := slices.Max(m.vis.SmoothedBands())

	m.handleKey(tea.KeyPressMsg{Text: "s"})
	if p.IsPlaying() {
		t.Fatal("still playing after stop")
	}
	now = now.Add(m.tickInterval())
	m.tickVisualizer(now)
	if got := slices.Max(m.vis.SmoothedBands()); got <= 0 || got >= playing {
		t.Fatalf("bars right after stop = %v, want easing down from %v", got, playing)
	}
}

// An empty queue alone does not stop the visualizer: the current track plays
// on, and its samples still drive every mode.
func TestEmptyQueueVisualizerFollowsThePlayingTrack(t *testing.T) {
	for _, mode := range visibleVisModes() {
		live, _ := visTapModel(mode)
		silent, sp := visTapModel(mode)
		sp.empty = true
		if live.playlist.Len() != 0 {
			t.Fatal("queue not empty")
		}
		base := time.Unix(100, 0)
		runVisTicks(live, base, 3*time.Second)
		runVisTicks(silent, base, 3*time.Second)
		if live.vis.Render() == silent.vis.Render() {
			t.Errorf("%s with an empty queue and a playing track draws as if silent", live.vis.ModeName())
		}
		if live.tickInterval() >= ui.TickSlow {
			t.Errorf("%s with an empty queue and a playing track ticks at %v", live.vis.ModeName(), live.tickInterval())
		}
	}
}

// settleTime ticks the model at its own cadence until the visualizer has
// nothing left to ease down, and reports how long that took in model time.
func settleTime(t *testing.T, m *Model, now time.Time) time.Duration {
	t.Helper()
	start := now
	for now.Sub(start) < 10*time.Minute {
		if !m.vis.PausedDecayPending(m.visualizerTickContext(now)) {
			return now.Sub(start)
		}
		now = now.Add(m.tickInterval())
		m.tickVisualizer(now)
	}
	t.Fatalf("%s never settled", m.vis.ModeName())
	return 0
}

// #180 review: once stopped, content eases to rest at the cadence a pause
// uses, not at the idle tick, then the model returns to the idle tick. The
// time it takes does not depend on a status message happening to be up.
func TestStoppedVisualizerSettlesLikePause(t *testing.T) {
	tracks := []playlist.Track{{Title: "Last", Path: "last.flac", DurationSecs: 1}}
	ends := []struct {
		name string
		end  func(m *Model, p *tapEngine, now time.Time)
	}{
		{"stop", func(m *Model, _ *tapEngine, _ time.Time) { m.handleKey(tea.KeyPressMsg{Text: "s"}) }},
		{"clear queue", func(m *Model, _ *tapEngine, _ time.Time) { m.libClearQueue() }},
		{"natural completion", func(m *Model, p *tapEngine, now time.Time) {
			p.drained = true
			updated, _ := m.Update(tickMsg(now))
			*m = updated.(Model)
		}},
	}
	for _, mode := range visibleVisModes() {
		paused, _ := visTapModel(mode, tracks...)
		now := runVisTicks(paused, time.Unix(100, 0), 2*time.Second)
		paused.handleKey(tea.KeyPressMsg{Text: "space"})
		pauseTook := settleTime(t, paused, now)

		for _, end := range ends {
			m, p := visTapModel(mode, tracks...)
			now := runVisTicks(m, time.Unix(100, 0), 2*time.Second)
			end.end(m, p, now)
			m.status = statusMsg{} // no transient status to speed the ticks up
			if p.IsPlaying() {
				t.Fatalf("%s: still playing after %s", m.vis.ModeName(), end.name)
			}
			took := settleTime(t, m, now)
			t.Logf("%-12s %-18s at rest after %v (pause %v)", m.vis.ModeName(), end.name, took, pauseTook)
			if took > pauseTook+time.Second {
				t.Errorf("%s after %s takes %v to come to rest; a pause takes %v", m.vis.ModeName(), end.name, took, pauseTook)
			}
			if mode == ui.VisBars && took > 3*time.Second {
				t.Errorf("Bars after %s take %v to come to rest, want within 3s", end.name, took)
			}
			if got := m.tickInterval(); got != ui.TickIdle {
				t.Errorf("%s after %s at rest ticks at %v, want %v", m.vis.ModeName(), end.name, got, ui.TickIdle)
			}
		}
	}
}
