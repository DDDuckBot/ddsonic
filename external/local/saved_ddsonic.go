// ddsonic: what the library's Local menu reads of this provider (#324).
// Local → Playlists holds the saved playlist files alone, and Local →
// Recently Played is the play history. Each is read by what it is, not by a
// name a saved playlist may share: a playlist file named Favorites or
// Recently Played is an ordinary playlist there, listed and opened as its
// file, and never renamed. The virtual Favorites and Recently Played
// playlists of Playlists and Tracks are unchanged for their other callers.
// Kept in its own file so upstream merges stay conflict-free.

package local

import "github.com/bjarneo/cliamp/playlist"

// SavedPlaylists lists the playlist files as they are on disk, by file
// name, with neither virtual playlist.
func (p *Provider) SavedPlaylists() ([]playlist.PlaylistInfo, error) {
	return p.filePlaylists(false)
}

// SavedPlaylistTracks returns the tracks of the playlist file whose ID
// SavedPlaylists gave, whatever its name.
func (p *Provider) SavedPlaylistTracks(id string) ([]playlist.Track, error) {
	return p.expandedTracks(id)
}

// RecentlyPlayed returns the play history, most recently played first, as
// the virtual Recently Played playlist lists it.
func (p *Provider) RecentlyPlayed() ([]playlist.Track, error) {
	if p.history == nil {
		return nil, nil
	}
	return p.history.Tracks(0)
}
