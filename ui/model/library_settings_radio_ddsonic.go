package model

// ddsonic: Settings → Music Sources → Radio (#318). Automatic Refresh is
// [radio] directory_refresh: Enter steps through Daily, Weekly and Off and
// saves the choice, which the next launch's directory schedule reads; it
// sends nothing and leaves this launch's schedule as it was. Refresh Now
// shows the radio directory's refresh status as the library keeps it
// (libSync) and, on Enter only, asks for a refresh through the library's
// own refresh: the same request r makes, on the same runtime, for the
// directory alone. Opening Settings asks for nothing.

import (
	"fmt"
	"slices"
	"time"

	"github.com/bjarneo/cliamp/library"
)

const radioDay = 24 * time.Hour

// radioRefreshChoices are Automatic Refresh's values, in the order Enter
// steps through them: most frequent first, then Off (manual only).
var radioRefreshChoices = []time.Duration{radioDay, 7 * radioDay, 0}

// libRadioRefreshSetting is Automatic Refresh: the saved period, never
// this launch's schedule.
type libRadioRefreshSetting struct {
	// period is [radio] directory_refresh as config.toml holds it, then as
	// last saved; 0 is off.
	period time.Duration
	// save persists a new period; nil persists nothing.
	save func(time.Duration) error
}

// libRefreshNowKey is Enter's row on Refresh Now.
var libRefreshNowKey = libKeyHelp{libOpenKey.keys, libOpenKey.keyLabel, "Refresh"}

// SetRadioRefreshSetting sets up Automatic Refresh: period is [radio]
// directory_refresh as loaded (0 for off), save what persists a change
// made in Settings. It does not touch the running directory's schedule.
func (m *Model) SetRadioRefreshSetting(period time.Duration, save func(time.Duration) error) {
	m.lib.radioRefresh = libRadioRefreshSetting{period: period, save: save}
}

// radioRefreshLabel is a period as Automatic Refresh shows it.
func radioRefreshLabel(d time.Duration) string {
	switch {
	case d == 0:
		return "Off"
	case d == radioDay:
		return "Daily"
	case d == 7*radioDay:
		return "Weekly"
	case d%radioDay == 0:
		return fmt.Sprintf("Every %d days", d/radioDay)
	case d%time.Hour == 0:
		return fmt.Sprintf("Every %d hours", d/time.Hour)
	}
	return "Every " + d.String()
}

// nextRadioRefresh is the choice Enter moves to from d: the next in
// radioRefreshChoices, or, from a period configured by hand, the shortest
// choice longer than it (Off past the longest).
func nextRadioRefresh(d time.Duration) time.Duration {
	if i := slices.Index(radioRefreshChoices, d); i >= 0 {
		return radioRefreshChoices[(i+1)%len(radioRefreshChoices)]
	}
	for _, c := range radioRefreshChoices {
		if c > d {
			return c
		}
	}
	return 0
}

// libToggleRadioRefresh saves Automatic Refresh's next value, for the next
// launch. A failed save keeps the value it had.
func (m *Model) libToggleRadioRefresh() {
	s := &m.lib.radioRefresh
	next := nextRadioRefresh(s.period)
	if s.save != nil {
		if err := s.save(next); err != nil {
			m.status.Errorf(statusTTLDefault, "Automatic Refresh not changed: %s", err)
			return
		}
	}
	s.period = next
	m.libShowSettingValues()
	m.status.Showf(statusTTLMedium, "Automatic Refresh: %s from the next launch", radioRefreshLabel(next))
}

// libRadioDirectoryStatus is Refresh Now's value: the directory's refresh
// as the library knows it.
func (m Model) libRadioDirectoryStatus() string {
	st := m.lib.sync[library.RadioDirectorySource]
	switch {
	case st == nil || m.lib.refresh == nil:
		return "Unavailable"
	case st.running:
		return "Refreshing…"
	case st.lastErr != "" && !st.lastSuccess.IsZero():
		return "Failed · checked " + syncAge(time.Since(st.lastSuccess))
	case st.lastErr != "":
		return "Failed · not downloaded yet"
	case !st.lastSuccess.IsZero():
		return "Checked " + syncAge(time.Since(st.lastSuccess))
	}
	return "Not downloaded yet"
}

// libRefreshRadioDirectory asks for the directory's refresh now, unless
// one is running, which serves it.
func (m *Model) libRefreshRadioDirectory() {
	st := m.lib.sync[library.RadioDirectorySource]
	switch {
	case st == nil || m.lib.refresh == nil:
		m.status.Errorf(statusTTLDefault, "The radio directory is unavailable")
	case st.running:
		m.status.Showf(statusTTLDefault, "The radio directory is already refreshing")
	default:
		m.status.Showf(statusTTLDefault, "Refreshing the radio directory…")
		m.lib.refresh(library.RadioDirectorySource) // starts it in the background
	}
}
