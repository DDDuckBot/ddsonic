package model

// ddsonic (#50): the hint bar's three levels. H cycles Full, Minimal, Off
// (#325; it was Ctrl+G). Full is the bar as it always was; Minimal keeps each
// view's essential keys; Off gives the bar's row back to the body. The
// complete key reference stays one key away in every level: ? opens the
// keymap, which never filters. In a text input both keys are text
// (keys_text_ddsonic.go).
//
// Each level is remembered as the root key_hints (Final Feathers §4): H
// applies the level at once and then saves it, saying so if the save
// fails. A file without key_hints keeps the legacy hide_help_bar
// (config.Config.KeyHints).

import (
	"strconv"
	"strings"

	"github.com/bjarneo/cliamp/config"
)

type keyHintMode int

const (
	keyHintsFull keyHintMode = iota
	keyHintsMinimal
	keyHintsOff
)

func (k keyHintMode) String() string {
	switch k {
	case keyHintsMinimal:
		return "Minimal"
	case keyHintsOff:
		return "Off"
	default:
		return "Full"
	}
}

// hintsOff reports whether the hint bar is hidden.
func (m Model) hintsOff() bool { return m.keyHints == keyHintsOff }

// cycleKeyHints steps Full, Minimal, Off, Full and saves the new level as
// key_hints, so the next launch starts with it.
func (m *Model) cycleKeyHints() {
	m.setKeyHints((m.keyHints + 1) % 3)
	m.saveConfigKey("key_hints", m.keyHints.saved())
}

// saved is k as key_hints holds it, quoted.
func (k keyHintMode) saved() string {
	return strconv.Quote(strings.ToLower(k.String()))
}

// SetKeyHints starts the hint bar at level, as config.Config.KeyHints
// resolves it: config.KeyHintsMinimal or config.KeyHintsOff, else Full.
func (m *Model) SetKeyHints(level string) {
	m.setKeyHints(keyHintsFromLevel(level))
}

// keyHintsFromLevel reads a key_hints level; anything else is Full.
func keyHintsFromLevel(level string) keyHintMode {
	switch level {
	case config.KeyHintsMinimal:
		return keyHintsMinimal
	case config.KeyHintsOff:
		return keyHintsOff
	}
	return keyHintsFull
}

// setKeyHints puts k into effect, and into Settings' Keyboard Hints row.
func (m *Model) setKeyHints(k keyHintMode) {
	m.keyHints = k
	m.refreshChrome()
	m.libShowSettingValues() // ddsonic: Omakase V §16 R1
}
