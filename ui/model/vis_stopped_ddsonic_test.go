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
