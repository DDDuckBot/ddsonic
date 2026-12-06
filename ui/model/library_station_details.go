package model

// ddsonic: Station Details (#297). i on a station row of a library list
// opens the info view on that station, titled Station Details: the fields
// the directory gave for it, and only those (metadataFields). Nothing is
// asked of the directory and nothing plays. Esc or i closes it, back to the
// list where it was. The queue's i stays Track Info, on the queue's
// selection.

import (
	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/playlist"
)

var libDetailsKey = libKeyHelp{[]string{"i"}, "i", "Details"}

// libSelectedStationRow is the live station on the highlighted row of the
// list in front, or ok false for any other row and on a list that is
// loading or failed.
func (m Model) libSelectedStationRow() (playlist.Track, bool) {
	if !m.libraryEnabled() || !m.lib.visible {
		return playlist.Track{}, false
	}
	f := m.libTop()
	if f.loading() || f.err != nil || f.cursor < 0 || f.cursor >= len(f.entries) {
		return playlist.Track{}, false
	}
	if track := f.entries[f.cursor].Track; track != nil && track.IsLive() {
		return *track, true
	}
	return playlist.Track{}, false
}

// libStationDetailsKeys is i's row for the selection: Details on a station.
func (m Model) libStationDetailsKeys() []libKeyHelp {
	if _, ok := m.libSelectedStationRow(); ok {
		return []libKeyHelp{libDetailsKey}
	}
	return nil
}

// libOpenStationDetails opens Station Details on the selected station.
func (m *Model) libOpenStationDetails() tea.Cmd {
	track, ok := m.libSelectedStationRow()
	if !ok {
		return nil
	}
	m.lib.details = &track
	m.showInfo = true
	m.infoScroll = 0
	return m.libArtworkOpen() // a station has no artwork: the view stays text
}

// infoTitle is the info view's title: Station Details when it was opened
// on a station of a list, else Track Info.
func (m Model) infoTitle() string {
	if m.lib.details != nil {
		return "Station Details"
	}
	return "Track Info"
}
