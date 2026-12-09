package model

// ddsonic (Homeward §17, #274): ddsonic status names the playing track's
// source from the runtime snapshot's track, by the same record and path
// rules as the SRC row, so the two never disagree.

import (
	"testing"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/internal/ambient"
	"github.com/bjarneo/cliamp/internal/noise"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/playlist"
)

func TestPlaybackSourceOfTheSnapshotTrackIsTheSRCRowsSource(t *testing.T) {
	for _, tc := range []struct {
		name  string
		track playlist.Track
		want  string
	}{
		{"recorded spotify", playlist.Track{Path: "/m/a.flac", ProviderMeta: map[string]string{librarySourceMeta: catalog.Spotify}}, "Spotify"},
		{"recorded radio", playlist.Track{Path: "https://s/x", Stream: true, ProviderMeta: map[string]string{librarySourceMeta: catalog.Radio}}, "Radio"},
		{"recorded local", playlist.Track{Path: "/m/b.flac", ProviderMeta: map[string]string{librarySourceMeta: catalog.Local}}, "Local"},
		{"spotify uri", playlist.Track{Path: "spotify:track:x"}, "Spotify"},
		{"live stream", playlist.Track{Path: "https://wbgo/stream", Stream: true, Realtime: true}, "Radio"},
		{"noise", playlist.Track{Path: noise.URI(noise.Pink), Realtime: true}, "Sounds"},
		{"ambient", playlist.Track{Path: ambient.URI(ambient.Recordings[0]), Realtime: true}, "Sounds"},
		{"local file", playlist.Track{Path: "/m/a.flac"}, "Local"},
		{"other url", playlist.Track{Path: "https://example.com/a.mp3", Stream: true}, ""},
		{"url not marked as a stream", playlist.Track{Path: "https://example.com/a.mp3"}, ""},
		{"feed", playlist.Track{Path: "https://example.com/feed.xml", Feed: true}, ""},
		{"empty", playlist.Track{}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := PlaybackSource(ipcTrackInfo(tc.track, 0, 0))
			if got != tc.want {
				t.Errorf("PlaybackSource = %q, want %q", got, tc.want)
			}
			if row := library.SourceLabel(trackSource(tc.track)); got != row {
				t.Errorf("PlaybackSource = %q, but the SRC row names %q", got, row)
			}
		})
	}
}
