package model

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/provider"
)

// handleSpotSearchKey dispatches key presses to the active provider search screen.
func (m *Model) handleSpotSearchKey(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "ctrl+c":
		m.closeSpotSearch()
		return m.quit()
	}
	if cmd, ok := m.spotSearchSignInKey(msg); ok { // ddsonic: library_signin.go
		return cmd
	}

	switch m.spotSearch.screen {
	case spotSearchInput:
		return m.handleSpotSearchInputKey(msg)
	case spotSearchResults:
		return m.handleSpotSearchResultsKey(msg)
	case spotSearchPlaylist:
		return m.handleSpotSearchPlaylistKey(msg)
	case spotSearchNewName:
		return m.handleSpotSearchNewNameKey(msg)
	}
	return nil
}

// handleSpotSearchInputKey handles text input for the search query.
func (m *Model) handleSpotSearchInputKey(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.Code {
	case tea.KeyEscape:
		m.closeSpotSearch()
	case tea.KeyEnter:
		if m.spotSearch.query == "" {
			m.setSpotSearchError("Enter a search query.")
			return nil
		}
		if !m.spotSearch.loading {
			s, ok := m.spotSearch.prov.(provider.Searcher)
			if !ok {
				return nil
			}
			m.spotSearch.loading = true
			m.spotSearch.err = ""
			return fetchSpotSearchCmd(m.newSpotRequestContext(30*time.Second), s, m.spotSearch.prov.Name(), m.spotSearch.query, nextRequest(&m.requests.spotSearch))
		}
	default:
		before := m.spotSearch.query // ddsonic: an edit ends the search in flight
		if m.editText("spot-search", &m.spotSearch.query, msg) {
			m.spotSearch.err = ""
		}
		m.spotSearchQueryEdited(before)
	}
	return nil
}

func (m *Model) spotSearchResultsMaybeAdjustScroll(visible int) {
	clampScroll(&m.spotSearch.cursor, &m.spotSearch.scroll, len(m.spotSearch.results), visible)
	if m.spotSearch.album != nil {
		return
	}
	// Section separators take rows of their own, so a window sized purely by
	// result count can push the cursor off the bottom.
	for m.spotSearch.scroll < m.spotSearch.cursor &&
		spotSearchRowsToCursor(m.spotSearch.results, m.spotSearch.scroll, m.spotSearch.cursor) > visible {
		m.spotSearch.scroll++
	}
}

// handleSpotSearchResultsKey handles navigation through search results.
func (m *Model) handleSpotSearchResultsKey(msg tea.KeyPressMsg) tea.Cmd {
	count := len(m.spotSearch.results)

	switch msg.String() {
	case "ctrl+x":
		m.toggleExpandedView()
		m.spotSearchResultsMaybeAdjustScroll(m.spotSearchResultsVisible())
	case "up", "k", "ctrl+p":
		if m.spotSearch.cursor > 0 {
			m.spotSearch.cursor--
		} else if count > 0 {
			m.spotSearch.cursor = count - 1
		}
		m.spotSearchResultsMaybeAdjustScroll(m.spotSearchResultsVisible())
	case "down", "j", "ctrl+n":
		if m.spotSearch.cursor < count-1 {
			m.spotSearch.cursor++
		} else if count > 0 {
			m.spotSearch.cursor = 0
		}
		m.spotSearchResultsMaybeAdjustScroll(m.spotSearchResultsVisible())
	case "enter":
		if count > 0 && !m.spotSearchBusy() {
			track := m.spotSearch.results[m.spotSearch.cursor]
			if track.IsAlbum() {
				return m.expandSpotAlbum(track, spotAlbumBrowse)
			}
			if m.spotSearch.album != nil {
				// As in the library, a track in an album plays the album from it.
				tracks, at := m.spotSearch.results, m.spotSearch.cursor
				m.closeSpotSearch()
				return m.libraryPlayTracks(tracks, at, "")
			}
			m.closeSpotSearch()
			return m.spotSearchPlay([]playlist.Track{track}) // ddsonic: Enter replaces the queue
		}
	case "a":
		if count > 0 && !m.spotSearchBusy() {
			track := m.spotSearch.results[m.spotSearch.cursor]
			if track.IsAlbum() {
				return m.expandSpotAlbum(track, spotAlbumAppend)
			}
			m.closeSpotSearch()
			return m.appendTrack(track)
		}
	case "q":
		if count > 0 && !m.spotSearchBusy() {
			track := m.spotSearch.results[m.spotSearch.cursor]
			if track.IsAlbum() {
				return m.expandSpotAlbum(track, spotAlbumQueueNext)
			}
			m.closeSpotSearch()
			return m.queueTrackNext(track)
		}
	case "p":
		if count > 0 && !m.spotSearchBusy() {
			track := m.spotSearch.results[m.spotSearch.cursor]
			// The playlist picker adds one track; an album is many, and Spotify
			// has no single call to add a whole record.
			if track.IsAlbum() {
				m.setSpotSearchError("Open the album with Enter, then press p on a track.")
				return nil
			}
			m.spotSearch.selTrack = track
			m.spotSearch.loading = true
			m.spotSearch.err = ""
			return fetchSpotPlaylistsCmd(m.spotSearch.prov, nextRequest(&m.requests.spotLists))
		}
	case "S":
		// ddsonic: save the album to the service's own library (#163). An
		// album row only; distinct from p (a playlist) and Ctrl+S (a file).
		if !m.spotSearchBusy() && !m.spotSaving {
			return m.saveSpotAlbum()
		}
	case "f":
		if !m.spotSearchBusy() && m.spotSearch.cursor >= 0 && m.spotSearch.cursor < count {
			track := m.spotSearch.results[m.spotSearch.cursor]
			if track.IsAlbum() && m.toggleFavorite(m.spotSearch.prov, track.AlbumID()) && m.isActiveProvider(m.spotSearch.prov.Name()) {
				return m.fetchProviderPlaylists()
			}
		}
	case "esc", "backspace":
		m.invalidateSpotAlbumRequest()
		nextRequest(&m.requests.spotLists)
		m.spotSearch.loading = false
		m.spotSearch.err = ""
		if album := m.spotSearch.album; album != nil {
			m.spotSearch.results = album.searchResults
			m.spotSearch.cursor = album.searchCursor
			m.spotSearch.scroll = album.searchScroll
			m.spotSearch.album = nil
			m.applyHeightMode()
			m.clampActiveScrollState()
		} else {
			m.spotSearch.screen = spotSearchInput
		}
	case "ctrl+u":
		step := m.spotSearchResultsVisible()
		if step < 1 {
			step = 1
		}
		if m.spotSearch.cursor >= step {
			m.spotSearch.cursor -= step
		} else {
			m.spotSearch.cursor = 0
		}
		m.spotSearchResultsMaybeAdjustScroll(m.spotSearchResultsVisible())
	case "ctrl+d":
		step := m.spotSearchResultsVisible()
		if step < 1 {
			step = 1
		}
		m.spotSearch.cursor += step
		if m.spotSearch.cursor >= count {
			m.spotSearch.cursor = max(0, count-1)
		}
		m.spotSearchResultsMaybeAdjustScroll(m.spotSearchResultsVisible())
	}
	return nil
}

// spotSearchAlbumSaver returns the provider's album saver and the selected
// album, when the selection is an album row the provider can save. ddsonic
func (m Model) spotSearchAlbumSaver() (provider.AlbumSaver, playlist.Track, bool) {
	s, ok := m.spotSearch.prov.(provider.AlbumSaver)
	if !ok || m.spotSearch.screen != spotSearchResults || m.spotSearch.album != nil ||
		m.spotSearch.cursor < 0 || m.spotSearch.cursor >= len(m.spotSearch.results) {
		return nil, playlist.Track{}, false
	}
	album := m.spotSearch.results[m.spotSearch.cursor]
	if !album.IsAlbum() || album.AlbumID() == "" {
		return nil, playlist.Track{}, false
	}
	return s, album, true
}

// saveSpotAlbum saves the selected album to the provider's library, once,
// on the user's key press. The search stays open and usable: the save is not
// one of its requests, so Esc, a new search or closing the search neither
// cancels it nor is cancelled by it, and its outcome is still reported. ddsonic
func (m *Model) saveSpotAlbum() tea.Cmd {
	s, album, ok := m.spotSearchAlbumSaver()
	if !ok {
		return nil
	}
	m.spotSaving = true
	m.spotSearch.err = ""
	m.status.Showf(statusTTLMedium, "Saving %q to your %s library…", album.Title, m.spotSearch.prov.Name())
	return saveSpotAlbumCmd(s, album, m.spotSearch.prov.Name(), 15*time.Second, nextRequest(&m.requests.spotSave))
}

// spotSearchBusy reports whether a request for the results screen is in flight,
// covering both the playlist fetch and an album expansion.
func (m *Model) spotSearchBusy() bool {
	return m.spotSearch.loading || m.spotSearch.albumLoading
}

func (m *Model) setSpotSearchError(message string) {
	m.spotSearch.err = message
	m.spotSearch.notice = "" // ddsonic: a new message stands alone
	if m.spotSearch.screen == spotSearchResults {
		m.spotSearchResultsMaybeAdjustScroll(m.spotSearchResultsVisible())
	}
}

// expandSpotAlbum fetches the tracks of the selected album placeholder. The
// overlay stays open while it runs: closing it would bump the request
// generation and drop the response.
func (m *Model) expandSpotAlbum(album playlist.Track, action spotAlbumAction) tea.Cmd {
	loader, ok := m.spotSearch.prov.(provider.AlbumTrackLoader)
	if !ok {
		m.setSpotSearchError("This provider cannot open albums.")
		return nil
	}
	if action != spotAlbumBrowse {
		m.sleepLaterPlay(false) // Queueing starts playback if the player is stopped.
	}
	m.spotSearch.albumLoading = true
	m.spotSearch.err = ""
	ctx := m.newSpotRequestContext(30 * time.Second)
	return fetchSpotAlbumTracksCmd(ctx, loader, album, action, nextRequest(&m.requests.spotAlbum))
}

func (m *Model) spotSearchPlaylistMaybeAdjustScroll(visible int) {
	count := len(m.spotSearch.playlists) + 1
	clampScroll(&m.spotSearch.cursor, &m.spotSearch.scroll, count, max(1, visible-1))
}

// handleSpotSearchPlaylistKey handles picking a playlist to add to.
func (m *Model) handleSpotSearchPlaylistKey(msg tea.KeyPressMsg) tea.Cmd {
	count := len(m.spotSearch.playlists) + 1 // +1 for "+ New Playlist..."

	switch msg.String() {
	case "ctrl+x":
		m.toggleExpandedView()
		m.spotSearchPlaylistMaybeAdjustScroll(m.spotSearchPlaylistVisible())
	case "up", "k":
		if m.spotSearch.cursor > 0 {
			m.spotSearch.cursor--
		} else if count > 0 {
			m.spotSearch.cursor = count - 1
		}
		m.spotSearchPlaylistMaybeAdjustScroll(m.spotSearchPlaylistVisible())
	case "down", "j":
		if m.spotSearch.cursor < count-1 {
			m.spotSearch.cursor++
		} else if count > 0 {
			m.spotSearch.cursor = 0
		}
		m.spotSearchPlaylistMaybeAdjustScroll(m.spotSearchPlaylistVisible())
	case "enter":
		if m.spotSearch.loading {
			return nil
		}
		w, ok := m.spotSearch.prov.(provider.PlaylistWriter)
		if !ok {
			return nil
		}
		if m.spotSearch.cursor < len(m.spotSearch.playlists) {
			// Add to existing playlist.
			pl := m.spotSearch.playlists[m.spotSearch.cursor]
			// Skip "Your Music" — uses a different endpoint.
			if pl.ID == "YOUR MUSIC" {
				return nil
			}
			m.spotSearch.loading = true
			m.spotSearch.err = ""
			return addToSpotPlaylistCmd(m.newSpotRequestContext(15*time.Second), w, pl.ID, m.spotSearch.selTrack, m.spotSearch.prov.Name(), pl.Name, nextRequest(&m.requests.spotMutation))
		}
		// "+ New Playlist..." selected.
		m.spotSearch.screen = spotSearchNewName
		m.spotSearch.newName = ""
		m.spotSearch.cursor = 0
		m.spotSearch.scroll = 0
	case "esc", "backspace":
		m.spotSearch.screen = spotSearchResults
		m.spotSearch.cursor = 0
		m.spotSearch.scroll = 0
		m.spotSearch.err = ""
	}
	return nil
}

// handleSpotSearchNewNameKey handles text input for new playlist name.
func (m *Model) handleSpotSearchNewNameKey(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.Code {
	case tea.KeyEscape:
		m.spotSearch.screen = spotSearchPlaylist
		m.spotSearch.cursor = len(m.spotSearch.playlists)
		m.spotSearchPlaylistMaybeAdjustScroll(m.spotSearchPlaylistVisible())
	case tea.KeyEnter:
		if strings.TrimSpace(m.spotSearch.newName) == "" {
			m.setSpotSearchError("Playlist name is required.")
			return nil
		}
		if !m.spotSearch.loading {
			c, cOk := m.spotSearch.prov.(provider.PlaylistCreator)
			w, wOk := m.spotSearch.prov.(provider.PlaylistWriter)
			if !cOk || !wOk {
				return nil
			}
			m.spotSearch.loading = true
			m.spotSearch.err = ""
			return createSpotPlaylistCmd(m.newSpotRequestContext(15*time.Second), c, w, m.spotSearch.prov.Name(), m.spotSearch.newName, m.spotSearch.selTrack, nextRequest(&m.requests.spotMutation))
		}
	default:
		if m.editText("spot-playlist-name", &m.spotSearch.newName, msg) {
			m.spotSearch.err = ""
		}
	}
	return nil
}
