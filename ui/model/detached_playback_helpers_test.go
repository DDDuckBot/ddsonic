package model

import "github.com/bjarneo/cliamp/playlist"

// ddsonic (#302): the retired provider-pane and navigator loads replaced the
// queue while the engine kept playing, detaching the playing track. Nothing in
// the Library detaches playback; the playback, resume and IPC readers of the
// detached state stay, and these reproduce the retired writer for their tests.

// detachPlaybackTrack keeps the engine's track playing outside the queue.
func (m *Model) detachPlaybackTrack() {
	track, idx := m.currentPlaybackTrack()
	if idx < 0 {
		return
	}
	m.playingTrack = track
	m.playingTrackActive = true
	m.playbackDetached = true
}

// replacePlayerPlaylist installs tracks as the queue the way the retired
// provider-pane load did: a playing or buffering track is detached and keeps
// playing; otherwise playback stops.
func (m *Model) replacePlayerPlaylist(tracks []playlist.Track) {
	if m.player.IsPlaying() || m.buffering {
		m.detachPlaybackTrack()
		m.player.ClearPreload()
		m.preloading = false
	} else {
		m.player.Stop()
		m.player.ClearPreload()
		m.clearPlaybackTrack()
	}
	m.replacePlaylist(tracks)
	m.setHeaderStateFromTracks(tracks)
	m.loadedPlaylist = ""
	m.plCursor = 0
	m.plScroll = 0
	m.focus = focusPlaylist
	m.applyHeightMode()
	m.adjustScroll()
}
