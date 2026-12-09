package model

import (
	"os"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/config"
	"github.com/bjarneo/cliamp/playlist"
)

// startEQFromConfig writes a config file to a temporary HOME, loads it, and
// runs the EQ steps of main.go's TUI startup in order: ApplyPlayer, then
// SetCustomEQBands, then SetEQPreset for a preset other than ""/"Custom".
func startEQFromConfig(t *testing.T, content string) (Model, *playbackFakeEngine) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", home)
	dir := filepath.Join(home, ".config", "ddsonic")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}

	engine := &playbackFakeEngine{}
	cfg.ApplyPlayer(engine)
	m := New(engine, playlist.New(), nil, "", nil, nil, config.SaveFunc{})
	m.layout.tier = layoutFull
	m.focus = focusEQ
	m.SetCustomEQBands(cfg.EQ)
	if cfg.EQPreset != "" && cfg.EQPreset != "Custom" {
		m.SetEQPreset(cfg.EQPreset, nil)
	}
	return m, engine
}

func reloadEQ(t *testing.T) config.Config {
	t.Helper()
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config.Load after save: %v", err)
	}
	return cfg
}

// cycleEQBackToCustomSlot presses e from the Custom slot through every
// built-in preset and back to the Custom slot.
func cycleEQBackToCustomSlot(t *testing.T, m *Model) {
	t.Helper()
	for range len(eqPresets) + 1 {
		m.handleKey(tea.KeyPressMsg{Text: "e"})
	}
	if m.eqPresetIdx != -1 {
		t.Fatalf("after a full cycle preset index = %d, want the Custom slot", m.eqPresetIdx)
	}
}

// D10: an inherited eq_preset that is not built in (a retired Lua plugin's
// label) must not discard the saved non-flat curve.
func TestStartupUnknownEQPresetKeepsSavedCurve(t *testing.T) {
	curve := [eqBandCount]float64{6, 4, 2, 0, -2, 1, 3, 5, 4, 2}
	m, engine := startEQFromConfig(t, `eq_preset = "Lua Warm"
eq = [6, 4, 2, 0, -2, 1, 3, 5, 4, 2]
`)

	if got := engine.EQBands(); got != curve {
		t.Fatalf("startup bands = %v, want saved curve %v", got, curve)
	}
	if got := m.EQPresetName(); got != "Lua Warm" {
		t.Fatalf("preset = %q, want the inherited label", got)
	}

	// A save while the label is shown keeps the curve.
	m.saveEQ()
	if got := reloadEQ(t).EQ; got != curve {
		t.Fatalf("saved eq under the label = %v, want %v", got, curve)
	}

	// Cycling through the presets back to the Custom slot restores the
	// curve, and the next save writes it.
	cycleEQBackToCustomSlot(t, &m)
	if got := engine.EQBands(); got != curve {
		t.Fatalf("cycled Custom bands = %v, want saved curve %v", got, curve)
	}
	m.saveEQ()
	if got := reloadEQ(t).EQ; got != curve {
		t.Fatalf("saved eq after cycling = %v, want %v", got, curve)
	}

	// Choosing Custom by name (IPC eq Custom) from a built-in preset does too.
	m.SetEQPreset("Flat", nil)
	m.SetEQPreset("Custom", nil)
	if got := engine.EQBands(); got != curve {
		t.Fatalf("Custom bands = %v, want saved curve %v", got, curve)
	}
	m.saveEQ()
	cfg := reloadEQ(t)
	if cfg.EQ != curve {
		t.Fatalf("saved eq after Custom = %v, want %v", cfg.EQ, curve)
	}
	if cfg.EQPreset != "Custom" {
		t.Fatalf("saved eq_preset = %q, want Custom", cfg.EQPreset)
	}
}

// A recognized preset still wins at startup, and the saved curve stays in the
// Custom slot.
func TestStartupBuiltInEQPresetUnchanged(t *testing.T) {
	curve := [eqBandCount]float64{6, 4, 2, 0, -2, 1, 3, 5, 4, 2}
	rock, ok := EQPresetByName("Rock")
	if !ok {
		t.Fatal("Rock preset missing")
	}
	m, engine := startEQFromConfig(t, `eq_preset = "rock"
eq = [6, 4, 2, 0, -2, 1, 3, 5, 4, 2]
`)

	if got := engine.EQBands(); got != rock.Bands {
		t.Fatalf("startup bands = %v, want Rock %v", got, rock.Bands)
	}
	if got := m.EQPresetName(); got != "Rock" {
		t.Fatalf("preset = %q, want Rock", got)
	}
	m.saveEQ()
	cfg := reloadEQ(t)
	if cfg.EQ != curve || cfg.EQPreset != "Rock" {
		t.Fatalf("saved = %q %v, want Rock with curve %v", cfg.EQPreset, cfg.EQ, curve)
	}
	m.SetEQPreset("Custom", nil)
	if got := engine.EQBands(); got != curve {
		t.Fatalf("Custom bands = %v, want saved curve %v", got, curve)
	}
}
