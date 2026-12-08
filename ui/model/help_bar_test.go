package model

import (
	"regexp"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	tea "charm.land/bubbletea/v2"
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
			hidden.SetHideHelpBar(true)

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
	hidden.SetHideHelpBar(true)

	if got, want := hidden.layout.fixedRows, shown.layout.fixedRows; got != want {
		t.Fatalf("simplified fixed rows = %d, want %d", got, want)
	}
}

// TestHideHelpBarOmitsHelpSection checks that the hint bar is absent from the
// rendered sections, rather than rendered as a blank row.
func TestHideHelpBarOmitsHelpSection(t *testing.T) {
	shown := newLayoutTestModel(80, 24)
	hidden := newLayoutTestModel(80, 24)
	hidden.SetHideHelpBar(true)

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

// TestCtrlGCyclesKeyHints checks that Ctrl+G, through the main key path,
// steps the hint bar Full, Minimal, Off and back to Full, and that only Off
// returns the bar's row to the body.
func TestCtrlGCyclesKeyHints(t *testing.T) {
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
		m.handleKey(tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
		if m.keyHints != step.want {
			t.Fatalf("ctrl+g gave %v, want %v", m.keyHints, step.want)
		}
		if m.layout.bodyRows != step.bodyRows {
			t.Fatalf("%v: body rows = %d, want %d", step.want, m.layout.bodyRows, step.bodyRows)
		}
	}
}

// TestCtrlGRestoresLegacyHiddenBar checks that a bar hidden by hide_help_bar
// or --no-help-bar comes back whole with one press, as before.
func TestCtrlGRestoresLegacyHiddenBar(t *testing.T) {
	m := newLayoutTestModel(80, 24)
	m.SetHideHelpBar(true)
	if m.keyHints != keyHintsOff {
		t.Fatalf("hide_help_bar gave %v, want Off", m.keyHints)
	}
	m.handleKey(tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl})
	if m.keyHints != keyHintsFull {
		t.Fatalf("ctrl+g from a hidden bar gave %v, want Full", m.keyHints)
	}
}

// TestKeyHintsPersistOnlyOff checks that the cycle writes the existing
// hide_help_bar key only when it enters or leaves Off: Minimal is a choice for
// the session and never reaches the config.
func TestKeyHintsPersistOnlyOff(t *testing.T) {
	saver := &recordingConfigSaver{}
	m := newColumnTestModel(80, 24)
	m.configSaver = saver

	m.cycleKeyHints() // Full -> Minimal
	if len(saver.values) != 0 {
		t.Fatalf("Minimal saved %v, want nothing", saver.values)
	}
	m.cycleKeyHints() // Minimal -> Off
	if got := saver.values["hide_help_bar"]; got != "true" {
		t.Fatalf("saved hide_help_bar = %q, want %q", got, "true")
	}
	m.cycleKeyHints() // Off -> Full
	if got := saver.values["hide_help_bar"]; got != "false" {
		t.Fatalf("saved hide_help_bar = %q, want %q", got, "false")
	}
	if len(saver.values) != 1 {
		t.Fatalf("saved keys %v, want only hide_help_bar", saver.values)
	}
}

// TestMinimalHintsKeepTaggedCommands checks that Minimal on a cliamp screen
// keeps the hints the registry tags Cancel, Primary, Help and Prominent, and
// drops the rest, which the keymap (Ctrl+K) still lists.
func TestMinimalHintsKeepTaggedCommands(t *testing.T) {
	space := regexp.MustCompile(`\s+`)
	tests := []struct {
		name       string
		focus      focusArea
		full, want string
	}{
		{"player", focusPlaylist,
			"Esc Back to provider Space Play / Pause Ctrl+K Help a Toggle queue (play next) i Track info / metadata Ctrl+I Metadata / Filter/search list",
			"Esc Back to provider Space Play / Pause Ctrl+K Help"},
		{"provider", focusProvider,
			"Esc Back Enter Load Ctrl+K Help Tab/Shift+Tab Focus Ctrl+R Refresh provider",
			"Esc Back Enter Load Ctrl+K Help"},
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
