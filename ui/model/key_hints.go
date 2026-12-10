package model

// ddsonic (#50): the hint bar's three levels. H cycles Full, Minimal, Off
// (#325; it was Ctrl+G). Full is the bar as it always was; Minimal keeps each
// view's essential keys; Off gives the bar's row back to the body. The
// complete key reference stays one key away in every level: ? opens the
// keymap, which never filters. In a text input both keys are text
// (keys_text_ddsonic.go).
//
// Only Off is remembered, through the existing hide_help_bar key: the cycle
// writes it when it enters or leaves Off. Minimal lasts for the session and
// starts as Full next time.

import "fmt"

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

// cycleKeyHints steps Full, Minimal, Off, Full and persists hide_help_bar when
// Off is entered or left, so the bar comes back on the next launch the way
// the legacy toggle left it.
func (m *Model) cycleKeyHints() {
	wasOff := m.hintsOff()
	m.setKeyHints((m.keyHints + 1) % 3)
	if m.hintsOff() != wasOff {
		m.saveConfigKey("hide_help_bar", fmt.Sprintf("%v", m.hintsOff()))
	}
}

// setKeyHints puts k into effect, and into Settings' Keyboard Hints row.
func (m *Model) setKeyHints(k keyHintMode) {
	m.keyHints = k
	m.refreshChrome()
	m.libShowSettingValues() // ddsonic: Omakase V §16 R1
}
