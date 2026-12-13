package model

import (
	"context"
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/external/radio"
	"github.com/bjarneo/cliamp/external/spotify"
	"github.com/bjarneo/cliamp/history"
	"github.com/bjarneo/cliamp/internal/playback"
	"github.com/bjarneo/cliamp/lyrics"
	"github.com/bjarneo/cliamp/player"
	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/provider"
	"github.com/bjarneo/cliamp/resolve"
)

// — Message types used by tea.Cmd constructors —

// devicesListedMsg carries the result of listing audio output devices.
type devicesListedMsg struct {
	devices []player.AudioDevice
	err     error
}

// deviceSwitchedMsg signals that an audio device switch attempt completed.
type deviceSwitchedMsg struct {
	name string
	err  error
}

type playlistsLoadedMsg struct {
	playlists    []playlist.PlaylistInfo
	providerName string
	gen          uint64
	err          error
}

// feedsLoadedMsg carries tracks resolved from remote feed/M3U URLs.
type feedsLoadedMsg struct {
	tracks   []playlist.Track
	autoPlay bool // whether to start playback automatically
}

// feedTrackResolvedMsg carries episodes resolved from a feed track in the playlist.
type feedTrackResolvedMsg struct {
	tracks []playlist.Track
}

// lyricsLoadedMsg carries parsed LRC output.
type lyricsLoadedMsg struct {
	lines []lyrics.Line
	err   error
	query string
	gen   uint64
}

// streamPlayedMsg signals that async stream Play() completed.
type streamPlayedMsg struct {
	path string
	gen  uint64
	err  error
}

// streamPreloadedMsg signals that async stream Preload() completed.
type streamPreloadedMsg struct {
	path string
	gen  uint64
	err  error
}

type attachNotifierMsg struct{ notifier playback.Notifier }

// — Navidrome browser message types —

// provAuthDoneMsg signals that interactive provider authentication completed.
type provAuthDoneMsg struct {
	providerName string
	gen          uint64
	err          error
}

// ProvAuthURLMsg carries the OAuth URL produced by a provider's interactive
// auth flow so the TUI can display it. Used as a fallback when the launched
// browser doesn't reach the user (e.g. inside containers or headless envs).
type ProvAuthURLMsg struct {
	ProviderName string
	URL          string
}

// — Command constructors —

func AttachNotifier(notifier playback.Notifier) tea.Msg {
	return attachNotifierMsg{notifier: notifier}
}

func listDevicesCmd() tea.Cmd {
	return func() tea.Msg {
		devices, err := player.ListAudioDevices()
		return devicesListedMsg{devices: devices, err: err}
	}
}

func switchDeviceCmd(name string) tea.Cmd {
	return func() tea.Msg {
		err := player.SwitchAudioDevice(name)
		return deviceSwitchedMsg{name: name, err: err}
	}
}

// radioListsRefreshMsg requests a projection of current in-memory Radio state.
// Unlike remote provider results it never carries a potentially stale row snapshot.
type radioListsRefreshMsg struct{ gen uint64 }

func fetchPlaylistsCmd(prov playlist.Provider, gen uint64) tea.Cmd {
	if _, ok := prov.(*radio.Provider); ok {
		return func() tea.Msg { return radioListsRefreshMsg{gen: gen} }
	}
	return func() tea.Msg {
		pls, err := prov.Playlists()
		return playlistsLoadedMsg{playlists: pls, providerName: prov.Name(), gen: gen, err: err}
	}
}

func resolveFeedTrackCmd(feedURL string) tea.Cmd {
	return func() tea.Msg {
		tracks, err := resolve.Remote([]string{feedURL})
		if err != nil {
			return err
		}
		return feedTrackResolvedMsg{tracks: tracks}
	}
}

func resolveRemoteCmd(urls []string, autoPlay bool) tea.Cmd {
	return func() tea.Msg {
		tracks, err := resolve.Remote(urls)
		if err != nil {
			return remoteFailure(urls, err)
		}
		return feedsLoadedMsg{tracks: tracks, autoPlay: autoPlay}
	}
}

// resolveURLCmd resolves a single URL typed by the user. It classifies the
// input the same way command-line arguments are classified, so raw stream and
// audio-file addresses load as tracks instead of being parsed as feeds.
func resolveURLCmd(rawURL string, autoPlay bool) tea.Cmd {
	return func() tea.Msg {
		tracks, err := resolve.URL(rawURL)
		if err != nil {
			return fmt.Errorf("resolving URL: %w", err)
		}
		return feedsLoadedMsg{tracks: tracks, autoPlay: autoPlay}
	}
}

func fetchLyricsCmd(artist, title, query string, gen uint64) tea.Cmd {
	return func() tea.Msg {
		lines, err := lyrics.Fetch(artist, title)
		return lyricsLoadedMsg{lines: lines, err: err, query: query, gen: gen}
	}
}

func fetchTrackLyricsCmd(track playlist.Track, artist, title, query string, gen uint64, sp spotifyLyricFetcher) tea.Cmd {
	return func() tea.Msg {
		if lines := lyrics.ParseEmbedded(track.EmbeddedLyrics); len(lines) > 0 {
			return lyricsLoadedMsg{lines: lines, query: query, gen: gen}
		}
		// Spotify tracks: synced lyrics straight from Spotify before the
		// generic artist/title lookup. Failures fall through silently.
		if id := spotify.TrackIDFromPath(track.Path); sp != nil && id != "" {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			lines, err := sp.TrackLyrics(ctx, id)
			cancel()
			if err == nil && len(lines) > 0 {
				return lyricsLoadedMsg{lines: lines, query: query, gen: gen}
			}
		}
		lines, err := lyrics.Fetch(artist, title)
		return lyricsLoadedMsg{lines: lines, err: err, query: query, gen: gen}
	}
}

func playStreamCmd(p player.Engine, path string, knownDuration time.Duration, startAt func() time.Duration, gen uint64) tea.Cmd {
	return func() tea.Msg {
		return streamPlayedMsg{path: path, gen: gen, err: p.PlayAtForGeneration(path, knownDuration, startAt(), gen)}
	}
}

func preloadStreamCmd(p player.Engine, path string, knownDuration time.Duration, gen, preloadGen uint64) tea.Cmd {
	return func() tea.Msg {
		err := p.PreloadForGeneration(path, knownDuration, preloadGen)
		return streamPreloadedMsg{path: path, gen: gen, err: err}
	}
}

func preloadLocalCmd(p player.Engine, path string, knownDuration time.Duration, gen, preloadGen uint64) tea.Cmd {
	return func() tea.Msg {
		err := p.PreloadForGeneration(path, knownDuration, preloadGen)
		return streamPreloadedMsg{path: path, gen: gen, err: err}
	}
}

// — Catalog batch loading for providers with lazy catalogs —

// — Spotify search + add-to-playlist messages —

type spotSearchResultsMsg struct {
	tracks       []playlist.Track
	err          error
	providerName string
	query        string
	gen          uint64
}

// spotAlbumAction is what to do with an album's tracks once they arrive.
type spotAlbumAction int

const (
	spotAlbumBrowse    spotAlbumAction = iota // show the album tracks
	spotAlbumAppend                           // add to the end of the queue
	spotAlbumQueueNext                        // play right after the current track
)

type spotAlbumTracksMsg struct {
	tracks []playlist.Track
	album  playlist.Track
	action spotAlbumAction
	err    error
	gen    uint64
}

// fetchSpotAlbumTracksCmd expands an album placeholder from the search results
// into its tracks. Album entries carry no streamable path of their own, so this
// runs before the album can reach the player.
func fetchSpotAlbumTracksCmd(ctx context.Context, loader provider.AlbumTrackLoader, album playlist.Track, action spotAlbumAction, gen uint64) tea.Cmd {
	return func() tea.Msg {
		var tracks []playlist.Track
		var err error
		if contextual, ok := loader.(interface {
			AlbumTracksContext(context.Context, string) ([]playlist.Track, error)
		}); ok {
			tracks, err = contextual.AlbumTracksContext(ctx, album.AlbumID())
		} else {
			tracks, err = loader.AlbumTracks(album.AlbumID())
		}
		return spotAlbumTracksMsg{tracks: tracks, album: album, action: action, err: err, gen: gen}
	}
}

type spotPlaylistsMsg struct {
	playlists    []playlist.PlaylistInfo
	err          error
	providerName string
	gen          uint64
}

type spotAddedMsg struct {
	name         string
	err          error
	providerName string
	gen          uint64
}

type spotCreatedMsg struct {
	name string
	err  error
	// created: the playlist exists; err, if any, is the add's (ddsonic).
	created      bool
	providerName string
	gen          uint64
}

func fetchSpotSearchCmd(ctx context.Context, s provider.Searcher, providerName, query string, gen uint64) tea.Cmd {
	return func() tea.Msg {
		tracks, err := s.SearchTracks(ctx, query, 20)
		return spotSearchResultsMsg{tracks: tracks, err: err, providerName: providerName, query: query, gen: gen}
	}
}

func fetchSpotPlaylistsCmd(prov playlist.Provider, gen uint64) tea.Cmd {
	return func() tea.Msg {
		playlists, err := prov.Playlists()
		if err == nil && prov.Name() == "Local" {
			filtered := playlists[:0]
			for _, pl := range playlists {
				if pl.Name != history.PlaylistName {
					filtered = append(filtered, pl)
				}
			}
			playlists = filtered
		}
		return spotPlaylistsMsg{playlists: playlists, err: err, providerName: prov.Name(), gen: gen}
	}
}

func addToSpotPlaylistCmd(ctx context.Context, w provider.PlaylistWriter, playlistID string, track playlist.Track, providerName, name string, gen uint64) tea.Cmd {
	ctx = provider.ActionContext(ctx, w) // ddsonic: an action from the key press, before the command runs
	return func() tea.Msg {
		err := w.AddTrackToPlaylist(ctx, playlistID, track)
		return spotAddedMsg{name: name, err: err, providerName: providerName, gen: gen}
	}
}

// spotAlbumSavedMsg ends a save of an album to the provider's library. ddsonic
type spotAlbumSavedMsg struct {
	title        string
	err          error
	providerName string
	gen          uint64
}

// saveSpotAlbumCmd owns its request's context: leaving the search or starting
// another one does not cancel a save the user asked for. ddsonic
func saveSpotAlbumCmd(s provider.AlbumSaver, album playlist.Track, providerName string, timeout time.Duration, gen uint64) tea.Cmd {
	action := provider.ActionContext(context.Background(), s) // an action from the key press, before the command runs
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(action, timeout)
		defer cancel()
		err := s.SaveAlbum(ctx, album.AlbumID())
		return spotAlbumSavedMsg{title: album.Title, err: err, providerName: providerName, gen: gen}
	}
}

func createSpotPlaylistCmd(ctx context.Context, c provider.PlaylistCreator, w provider.PlaylistWriter, providerName, name string, track playlist.Track, gen uint64) tea.Cmd {
	// ddsonic: creating and adding are one action, from the key press, before
	// the command runs; neither request is sent under a sign-in that replaced
	// the one that stood then.
	ctx = provider.ActionContext(ctx, c)
	return func() tea.Msg {
		id, err := c.CreatePlaylist(ctx, name)
		if err != nil {
			return spotCreatedMsg{name: name, err: err, providerName: providerName, gen: gen}
		}
		err = w.AddTrackToPlaylist(ctx, id, track)
		return spotCreatedMsg{name: name, err: err, created: true, providerName: providerName, gen: gen}
	}
}
