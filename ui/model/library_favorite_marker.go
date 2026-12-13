package model

// ddsonic (#330): a library row shows the favorite state the UI already
// holds in memory, the state f toggles: Local favorites (#324), Radio
// directory station favorites and cliamp radio channel favorites (#135).
// The marker takes the row's two trailing cells, which every library row
// leaves free (libCursorPrefix counts four cells, the cursor draws two), so
// marking a row adds no column and moves no text. Rendering only reads the
// stores; nothing is loaded, requested or written to draw it. Spotify's rows
// carry no favorite state and stay unmarked.

import (
	"github.com/bjarneo/cliamp/external/radio"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/ui"
)

// libFavoriteMarker ends a favorite's row: the library's star (★, as a
// pinned place and a starred station show), after a space.
const libFavoriteMarker = " ★"

// libRowFavorite reports whether e is a favorite in the store f toggles for
// it, as this instance holds the store now.
func (m Model) libRowFavorite(e library.Entry) bool {
	switch {
	case e.LocalFavorite != nil:
		return m.localFavs != nil && m.localFavs.Contains(e.LocalFavorite.Kind, e.LocalFavorite.ID)
	case e.Channel != nil:
		return m.channelFavs != nil && m.channelFavs.Contains(e.Channel.ID)
	case e.Track != nil && m.radioFavorites != nil:
		station, ok := radio.StationFromTrack(*e.Track)
		return ok && m.radioFavorites.Contains(station.URL)
	}
	return false
}

// libMarkFavorite pads a row's label to its width in the panel (the panel
// less libCursorPrefix) and adds libFavoriteMarker in the cells after it.
func libMarkFavorite(label string) string {
	return padCells(label, ui.PanelWidth-libCursorPrefix) + libFavoriteMarker
}
