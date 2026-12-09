package model

// ddsonic (Homeward §17, #274): ddsonic status names the playing track's
// source from the runtime snapshot's track, by the same record and path
// rules as the SRC row, so the two never disagree.

import (
	"testing"

	"github.com/charmbracelet/x/ansi"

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

// Homeward §17 F1: Local → Recently Played and Local's playlists list any
// track, so the library records local on a Spotify track, a radio stream or
// a Sound played from them. The track's own identity wins over that record;
// a local record counts only on a local file; what is left unknown names no
// source. The snapshot's playing track and the SRC row agree.
func TestPlaybackSourceOfTracksPlayedFromLocal(t *testing.T) {
	tracks := []playlist.Track{
		{Path: "/m/local.flac", Title: "local file"},
		{Path: "spotify:track:synthetic", Title: "spotify uri"},
		{Path: "https://radio.invalid/live", Title: "live station", Stream: true, Realtime: true},
		{Path: "https://radio.invalid/live", Title: "station from history", Stream: true},
		{Path: noise.URI(noise.Pink), Title: "noise", Realtime: true},
		{Path: ambient.URI(ambient.Recordings[0]), Title: "ambient", Realtime: true},
		{Path: "https://example.invalid/feed.xml", Title: "feed", Feed: true},
	}
	want := []string{"Local", "Spotify", "Radio", "", "Sounds", "Sounds", ""}
	for i, tr := range tracks {
		t.Run(tr.Title, func(t *testing.T) {
			engine := &playbackFakeEngine{}
			m := newLibraryModel(library.Menu("Music"))
			m.player = engine
			m.libraryPlayTracks(tracks, i, catalog.Local)
			engine.playing = true
			if got, _ := m.playlist.Track(i); got.Meta(librarySourceMeta) != catalog.Local {
				t.Fatalf("the library recorded %q, want local (the frame)", got.Meta(librarySourceMeta))
			}
			snap := m.runtimeSnapshot()
			if snap.State != "playing" || snap.Track == nil || snap.Track.Title != tr.Title {
				t.Fatalf("snapshot = state %q, track %+v; want %q playing", snap.State, snap.Track, tr.Title)
			}
			if got := PlaybackSource(*snap.Track); got != want[i] {
				t.Errorf("status Source = %q, want %q", got, want[i])
			}
			row := ansi.Strip(m.settingsSource(60))
			if wantRow := "SRC [" + want[i] + "]"; want[i] == "" && row != "" || want[i] != "" && row != wantRow {
				t.Errorf("SRC row = %q, want the same source %q", row, want[i])
			}
		})
	}
}
