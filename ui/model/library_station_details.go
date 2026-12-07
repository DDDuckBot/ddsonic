package model

// ddsonic: Station Details (#297). i on a station row of a library list
// opens the info view on that station, titled Station Details: the fields
// the directory gave for it, and only those (metadataFields). Nothing is
// asked of the directory and nothing plays. Esc or i closes it, back to the
// list where it was. The queue's i stays Track Info, on the queue's
// selection.
//
// z, Surprise Me in context, selects one of the list's own stations at
// random, another than the one selected, as loaded now: a country's or a
// tag's stations, Favorites, Trending, search results. It moves the
// selection only; Enter plays, as on any row.

import (
	"math/rand/v2"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/playlist"
)

var (
	libDetailsKey  = libKeyHelp{[]string{"i"}, "i", "Details"}
	libSurpriseKey = libKeyHelp{[]string{"z"}, "z", "Surprise me"}
)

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
	if e := f.entries[f.cursor]; libIsStation(e) {
		return *e.Track, true
	}
	return playlist.Track{}, false
}

// libIsStation reports whether e is a radio station row: a live stream, as
// directory stations, radios.toml's, cliamp radio channels and searched
// stations all are. Sounds are Realtime too but no stream, so no station.
func libIsStation(e library.Entry) bool {
	return e.Track != nil && e.Track.Stream && e.Track.Realtime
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
	return nil // text only: no artwork is asked for, even one a station carries
}

// infoTitle is the info view's title: Station Details when it was opened
// on a station of a list, else Track Info.
func (m Model) infoTitle() string {
	if m.lib.details != nil {
		return "Station Details"
	}
	return "Track Info"
}

// libSurpriseRows are the rows of the list in front that z can pick: its
// stations other than the selected row. None on a list that is loading or
// failed.
func (m Model) libSurpriseRows() []int {
	if !m.libraryEnabled() || !m.lib.visible {
		return nil
	}
	f := m.libTop()
	if f.loading() || f.err != nil {
		return nil
	}
	var rows []int
	for i, e := range f.entries {
		if i != f.cursor && libIsStation(e) {
			rows = append(rows, i)
		}
	}
	return rows
}

// libSurpriseKeys is z's row: Surprise Me while the list has another
// station to pick.
func (m Model) libSurpriseKeys() []libKeyHelp {
	if len(m.libSurpriseRows()) > 0 {
		return []libKeyHelp{libSurpriseKey}
	}
	return nil
}

// libSurprise selects one of the list's other stations at random.
func (m *Model) libSurprise() {
	rows := m.libSurpriseRows()
	if len(rows) == 0 {
		return
	}
	f := m.libTop()
	f.cursor = rows[rand.IntN(len(rows))]
	m.status.Showf(statusTTLDefault, "Surprise Me: %s", f.entries[f.cursor].Title)
}
