package model

import (
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/config"
)

// TestHideHelpBarReleasesFixedRow checks that hiding the hint bar hands its row
// back to the body on every tier that draws it. bodyRows is asserted in
// TestToggleHelpBar, where the terminal is large enough that the row is not
// clamped by the one-row floor.
func TestHideHelpBarReleasesFixedRow(t *testing.T) {
	tests := []struct {
		name   string
		width  int
		height int
	}{
		{name: "minimal", width: 40, height: 10},
		{name: "compact", width: 56, height: 16},
		{name: "full", width: 80, height: 24},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			shown := newLayoutTestModel(tt.width, tt.height)
			hidden := newLayoutTestModel(tt.width, tt.height)
			hidden.SetKeyHints(config.KeyHintsOff)

			if got, want := hidden.layout.fixedRows, shown.layout.fixedRows-1; got != want {
				t.Fatalf("fixed rows with hidden hint bar = %d, want %d", got, want)
			}
			if hidden.layout.bodyRows < shown.layout.bodyRows {
				t.Fatalf("body rows shrank from %d to %d", shown.layout.bodyRows, hidden.layout.bodyRows)
			}
		})
	}
}

// TestHideHelpBarLeavesSimplifiedLayoutAlone checks that the simplified view,
// which never draws the hint bar, keeps its row budget when the option is set.
func TestHideHelpBarLeavesSimplifiedLayoutAlone(t *testing.T) {
	shown := newLayoutTestModel(80, 24)
	shown.simplified = true
	shown.recomputeLayout()

	hidden := newLayoutTestModel(80, 24)
	hidden.simplified = true
	hidden.SetKeyHints(config.KeyHintsOff)

	if got, want := hidden.layout.fixedRows, shown.layout.fixedRows; got != want {
		t.Fatalf("simplified fixed rows = %d, want %d", got, want)
	}
}

// TestHideHelpBarOmitsHelpSection checks that the hint bar is absent from the
// rendered sections, rather than rendered as a blank row.
func TestHideHelpBarOmitsHelpSection(t *testing.T) {
	shown := newLayoutTestModel(80, 24)
	hidden := newLayoutTestModel(80, 24)
	hidden.SetKeyHints(config.KeyHintsOff)

	help := shown.renderTierHelp()
	if help == "" {
		t.Fatal("expected the test model to render a hint bar")
	}

	for _, section := range hidden.mainSections("", false, false) {
		if section == help {
			t.Fatal("hint bar rendered while hide_help_bar is set")
		}
	}

	shownSections := shown.mainSections("", false, false)
	hiddenSections := hidden.mainSections("", false, false)
	if got, want := len(hiddenSections), len(shownSections)-1; got != want {
		t.Fatalf("sections with hidden hint bar = %d, want %d", got, want)
	}
}

// TestHCyclesKeyHints checks that H (#325; it was Ctrl+G), through the main key path,
// steps the hint bar Full, Minimal, Off and back to Full, and that only Off
// returns the bar's row to the body.
func TestHCyclesKeyHints(t *testing.T) {
	m := newLayoutTestModel(80, 24)
	rows := m.layout.bodyRows
	steps := []struct {
		want     keyHintMode
		bodyRows int
	}{
		{keyHintsMinimal, rows},
		{keyHintsOff, rows + 1},
		{keyHintsFull, rows},
	}
	if m.keyHints != keyHintsFull {
		t.Fatalf("default key hints = %v, want Full", m.keyHints)
	}
	for _, step := range steps {
		m.handleKey(tea.KeyPressMsg{Code: 'H', Text: "H"})
		if m.keyHints != step.want {
			t.Fatalf("H gave %v, want %v", m.keyHints, step.want)
		}
		if m.layout.bodyRows != step.bodyRows {
			t.Fatalf("%v: body rows = %d, want %d", step.want, m.layout.bodyRows, step.bodyRows)
		}
	}
}

// TestHRestoresLegacyHiddenBar checks that a bar hidden by hide_help_bar
// or --no-help-bar comes back whole with one press, as before.
func TestHRestoresLegacyHiddenBar(t *testing.T) {
	m := newLayoutTestModel(80, 24)
	m.SetKeyHints(config.KeyHintsOff)
	if m.keyHints != keyHintsOff {
		t.Fatalf("hide_help_bar gave %v, want Off", m.keyHints)
	}
	m.handleKey(tea.KeyPressMsg{Code: 'H', Text: "H"})
	if m.keyHints != keyHintsFull {
		t.Fatalf("H from a hidden bar gave %v, want Full", m.keyHints)
	}
}

// TestKeyHintsPersistEachLevel checks that H saves every level it steps to
// as key_hints, Minimal included (#50), and nothing else.
func TestKeyHintsPersistEachLevel(t *testing.T) {
	saver := &recordingConfigSaver{}
	m := newColumnTestModel(80, 24)
	m.configSaver = saver

	for _, want := range []string{`"minimal"`, `"off"`, `"full"`} {
		m.handleKey(tea.KeyPressMsg{Code: 'H', Text: "H"})
		if got := saver.values["key_hints"]; got != want {
			t.Fatalf("H saved key_hints = %q, want %q", got, want)
		}
		if len(saver.values) != 1 {
			t.Fatalf("saved keys %v, want only key_hints", saver.values)
		}
	}
}

// TestHKeepsItsSaveFailureBehavior checks that H still applies the level at
// once when the save fails, and says the save failed, as H always has.
func TestHKeepsItsSaveFailureBehavior(t *testing.T) {
	m := newColumnTestModel(80, 24)
	m.configSaver = &recordingSaves{err: errors.New("disk full")}
	m.handleKey(tea.KeyPressMsg{Code: 'H', Text: "H"})
	if m.keyHints != keyHintsMinimal {
		t.Fatalf("H with a failed save gave %v, want Minimal", m.keyHints)
	}
	if view := ansi.Strip(m.View().Content); !strings.Contains(view, "Config save failed: disk full") {
		t.Errorf("the failed save is not shown:\n%s", view)
	}
}

// TestStartupAppliesEachSavedLevel checks that each level config.toml
// resolves to (config.Config.KeyHints) starts in effect, and that an
// unknown one starts Full.
func TestStartupAppliesEachSavedLevel(t *testing.T) {
	for level, want := range map[string]keyHintMode{
		config.KeyHintsFull: keyHintsFull, config.KeyHintsMinimal: keyHintsMinimal,
		config.KeyHintsOff: keyHintsOff, "": keyHintsFull,
	} {
		m := newLayoutTestModel(80, 24)
		m.SetKeyHints(level)
		if m.keyHints != want {
			t.Errorf("SetKeyHints(%q) gave %v, want %v", level, m.keyHints, want)
		}
	}
	m := newLayoutTestModel(80, 24)
	full := m.layout.bodyRows
	m.SetKeyHints(config.KeyHintsOff)
	if m.layout.bodyRows != full+1 {
		t.Errorf("Off at startup: body rows %d, want %d", m.layout.bodyRows, full+1)
	}
}

// TestMinimalHintsKeepTaggedCommands checks that Minimal on a cliamp screen
// keeps the hints the registry tags Cancel, Primary, Help and Prominent, and
// drops the rest, which the keymap (?) still lists.
func TestMinimalHintsKeepTaggedCommands(t *testing.T) {
	space := regexp.MustCompile(`\s+`)
	tests := []struct {
		name       string
		focus      focusArea
		full, want string
	}{
		{"player", focusPlaylist,
			"Esc Back to provider Space Play / Pause ? Help a Toggle queue (play next) i Track info / metadata Ctrl+I Metadata / Filter/search list",
			"Esc Back to provider Space Play / Pause ? Help"},
		{"provider", focusProvider,
			"Esc Back Enter Load ? Help Tab/Shift+Tab Focus Ctrl+R Refresh provider",
			"Esc Back Enter Load ? Help"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newLayoutTestModel(160, 30)
			m.focus = tt.focus
			line := func() string { return space.ReplaceAllString(strings.TrimSpace(ansi.Strip(m.renderTierHelp())), " ") }
			if got := line(); got != tt.full {
				t.Fatalf("full hints\n got %q\nwant %q", got, tt.full)
			}
			m.keyHints = keyHintsMinimal
			if got := line(); got != tt.want {
				t.Errorf("minimal hints\n got %q\nwant %q", got, tt.want)
			}
		})
	}
}
