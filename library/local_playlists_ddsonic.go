// ddsonic: Local → Playlists and Local → Recently Played (#324). Playlists
// holds the local provider's saved playlist files alone: its virtual
// Favorites playlist, which Local → Favorites retires, and its virtual
// Recently Played playlist, which moved to Local's own menu, are left out by
// where they come from, never by name, so a saved playlist named Favorites
// or Recently Played is listed and opened as the file it is. Recently Played
// is the same history the virtual playlist listed, in its order, playing as
// it did. Kept in its own file so upstream merges stay conflict-free.

package library

import (
	"context"

	"github.com/bjarneo/cliamp/playlist"
)

// RecentlyPlayedTitle names Local → Recently Played.
const RecentlyPlayedTitle = "Recently Played"

// localPlaylists is implemented by the local playlist provider
// (external/local/saved_ddsonic.go).
type localPlaylists interface {
	// SavedPlaylists lists the playlist files, with no virtual playlist.
	SavedPlaylists() ([]playlist.PlaylistInfo, error)
	// SavedPlaylistTracks returns the tracks of the playlist file with id.
	SavedPlaylistTracks(id string) ([]playlist.Track, error)
	// RecentlyPlayed returns the play history, most recent first.
	RecentlyPlayed() ([]playlist.Track, error)
}

// savedPlaylistsLevel is Local → Playlists: the saved playlists, each
// opening its own file's tracks.
func savedPlaylistsLevel(prov playlist.Provider, lists localPlaylists) Level {
	return providerLevel("Playlists", prov, func(context.Context) ([]Entry, error) {
		infos, err := lists.SavedPlaylists()
		if err != nil {
			return nil, err
		}
		entries := make([]Entry, len(infos))
		for i, info := range infos {
			e := playlistEntry(prov)(info)
			e.Open = TrackLevel(info.Name, prov, func(context.Context) ([]playlist.Track, error) {
				return lists.SavedPlaylistTracks(info.ID)
			})
			entries[i] = e
		}
		return entries, nil
	})
}

// recentlyPlayedTracks loads Local → Recently Played.
func recentlyPlayedTracks(lists localPlaylists) func(context.Context) ([]playlist.Track, error) {
	return func(context.Context) ([]playlist.Track, error) { return lists.RecentlyPlayed() }
}
