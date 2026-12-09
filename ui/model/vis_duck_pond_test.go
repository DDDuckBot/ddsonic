package model

import (
	"testing"
	"time"

	"github.com/bjarneo/cliamp/config"
	"github.com/bjarneo/cliamp/ipc"
	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/ui"
)

// The mode's name has a space; it must survive the picker's save, the config
// file and the next start's lookup unchanged.
func TestDuckPondPersistsThroughTheConfigFile(t *testing.T) {
	t.Setenv("DDSONIC_CONFIG_DIR", t.TempDir())

	m := visTestModel(config.SaveFunc{})
	jobs, id := newVisJob(t)
	m.handleV2Visualizer(jobs, id, ipc.Request{Cmd: "vis", Name: "duck pond"})
	if got := m.vis.ModeName(); got != "Duck Pond" {
		t.Fatalf("live mode = %q, want Duck Pond", got)
	}

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Visualizer != "Duck Pond" {
		t.Fatalf("saved visualizer = %q, want %q", cfg.Visualizer, "Duck Pond")
	}
	next := visTestModel(nil)
	if !next.SetVisualizer(cfg.Visualizer) || next.vis.Mode != ui.VisDuckPond {
		t.Fatalf("restoring %q gave %q", cfg.Visualizer, next.vis.ModeName())
	}
}

// Saved choices of every other mode still name the same mode: adding Duck
// Pond did not move any of them.
func TestDuckPondLeavesSavedModesAlone(t *testing.T) {
	for _, name := range []string{"Bars", "Mirror", "Omarchy", "RedSector", "None"} {
		m := visTestModel(nil)
		if !m.SetVisualizer(name) || m.vis.ModeName() != name {
			t.Errorf("SetVisualizer(%q) now gives %q", name, m.vis.ModeName())
		}
	}
}

type duckPondVolumeEngine struct {
	*samplingFakeEngine
	volume float64
}

func (e *duckPondVolumeEngine) Volume() float64 { return e.volume }

// duckPondModel plays a steady tone into a full-tier model showing Duck Pond.
func duckPondModel(t *testing.T, volumeDB float64, linked bool) (*Model, *duckPondVolumeEngine) {
	t.Helper()
	p := &duckPondVolumeEngine{
		samplingFakeEngine: &samplingFakeEngine{playbackFakeEngine: &playbackFakeEngine{playing: true}},
		volume:             volumeDB,
	}
	m := &Model{
		player:          p,
		vis:             ui.NewVisualizer(float64(p.SampleRate())),
		playlist:        playlist.New(),
		width:           80,
		height:          24,
		visVolumeLinked: linked,
	}
	m.recomputeLayout()
	if !m.SetVisualizer("Duck Pond") {
		t.Fatal("Duck Pond is not selectable")
	}
	return m, p
}

func runDuckPond(m *Model, start time.Time, n int) time.Time {
	now := start
	for range n {
		now = now.Add(ui.TickFast)
		m.tickVisualizer(now)
	}
	return now
}

// Through the model's own tick context: player audio moves the water, and with
// the visualizer linked to volume, a near-silent volume leaves it still.
func TestDuckPondFollowsPlayerAudioAndVolumeLink(t *testing.T) {
	moving := func(volumeDB float64, linked bool) bool {
		m, _ := duckPondModel(t, volumeDB, linked)
		if !m.visualizerVisible() {
			t.Fatal("Duck Pond not visible at 80x24")
		}
		now := runDuckPond(m, time.Unix(1, 0), 40)
		a := m.renderSpectrum()
		runDuckPond(m, now, 3)
		return a != m.renderSpectrum()
	}
	if !moving(0, true) {
		t.Error("full volume: the water did not move")
	}
	if moving(-60, true) {
		t.Error("linked to -60 dB volume: the water kept moving")
	}
	if !moving(-60, false) {
		t.Error("unlinked: volume quieted the water")
	}
}

func TestDuckPondPauseReturnsTheModelToIdle(t *testing.T) {
	m, p := duckPondModel(t, 0, true)
	now := runDuckPond(m, time.Unix(1, 0), 30)
	p.paused = true
	if !m.visualizerSettlingPaused() {
		t.Fatal("paused pond with moving water reported itself settled")
	}
	for range 400 {
		now = now.Add(ui.TickFast)
		m.tickVisualizer(now)
		if !m.visualizerSettlingPaused() {
			break
		}
	}
	if m.visualizerSettlingPaused() {
		t.Fatal("paused pond never settled")
	}
	if got := m.tickInterval(); got != ui.TickIdle {
		t.Fatalf("tickInterval() = %v after the pond settled, want %v", got, ui.TickIdle)
	}
}
