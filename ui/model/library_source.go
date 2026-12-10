package model

// ddsonic: the settings pane's SRC row while the library is enabled. It names
// the source of the playing track instead of cliamp's provider pill, which
// the library replaced. The library records the source on each track it
// plays; a track queued by cliamp's own paths (a file or URL argument, the
// file browser, a provider's search) shows what its path tells, or nothing;
// replayed noise or ambient recordings have no record but their paths tell
// Sounds.

import (
	"maps"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/internal/ambient"
	"github.com/bjarneo/cliamp/internal/appdir"
	"github.com/bjarneo/cliamp/internal/noise"
	"github.com/bjarneo/cliamp/ipc"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/ui"
)

// librarySourceMeta is the ProviderMeta key holding a track's catalog
// provider, set when the library plays it.
const librarySourceMeta = appdir.Name + ".source"

// withLibrarySource returns tracks with source recorded on each, leaving the
// caller's tracks (and their shared meta maps) untouched.
func withLibrarySource(tracks []playlist.Track, source string) []playlist.Track {
	if source == "" {
		return tracks
	}
	out := make([]playlist.Track, len(tracks))
	for i, t := range tracks {
		meta := maps.Clone(t.ProviderMeta)
		if meta == nil {
			meta = make(map[string]string, 1)
		}
		meta[librarySourceMeta] = source
		t.ProviderMeta = meta
		out[i] = t
	}
	return out
}

// trackSource is the catalog provider a track comes from. Its own identity
// wins over what the library recorded, because a level may list tracks of
// any source (Local → Recently Played and Local's playlists): a Spotify
// URI is Spotify, a sound is Sounds, a live stream is Radio. Otherwise the
// record counts, local only on a local file; then a local file is Local.
// Anything else is unknown, "".
func trackSource(t playlist.Track) string {
	if t.Path == "" {
		return ""
	}
	switch {
	case strings.HasPrefix(t.Path, "spotify:"):
		return catalog.Spotify
	case isNoise(t.Path) || ambient.IsPath(t.Path): // ddsonic: Sounds (#47), before Realtime
		return library.SoundsSource
	case t.Realtime:
		return catalog.Radio
	}
	localFile := !t.Stream && !t.Feed && !playlist.IsURL(t.Path)
	if s := t.Meta(librarySourceMeta); s != "" && (s != catalog.Local || localFile) {
		return s
	}
	if localFile {
		return catalog.Local
	}
	return ""
}

// PlaybackSource names the source of a track the runtime snapshot reports
// ("Spotify", "Local", "Radio", "Sounds"), by the rules the SRC row reads,
// or "" when the player does not know it.
func PlaybackSource(info ipc.TrackInfo) string {
	return library.SourceLabel(trackSource(ipcTrackFromInfo(info)))
}

// isNoise reports whether path plays generated noise.
func isNoise(path string) bool {
	_, ok := noise.Parse(path)
	return ok
}

// libSourceRow is the SRC row for the playing track's source, fitted to w,
// or "" when the queue is empty or the source is unknown.
func (m Model) libSourceRow(w int) string {
	if m.playlist == nil {
		return ""
	}
	t, idx := m.playlist.Current()
	if idx < 0 {
		return ""
	}
	name := library.SourceLabel(trackSource(t))
	if name == "" {
		return ""
	}
	label := labelStyle.Render("SRC ")
	name = truncate(name, max(1, w-lipgloss.Width(label)-2))
	return label + dimStyle.Render("[") + trackStyle.Render(name) + dimStyle.Render("]")
}

// libSourcePill is libSourceRow across the frame, for the layouts without
// the settings pane.
func (m Model) libSourcePill() string { return m.libSourceRow(ui.PanelWidth) }
