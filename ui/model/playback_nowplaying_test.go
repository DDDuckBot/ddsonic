package model

import (
	"testing"
	"time"

	"github.com/bjarneo/cliamp/playlist"
)

// nowPlayingProv records ReportNowPlaying calls.
type nowPlayingProv struct {
	plainProv
	reports chan playlist.Track
}

func (p *nowPlayingProv) CanReportPlayback(playlist.Track) bool { return true }

func (p *nowPlayingProv) ReportNowPlaying(t playlist.Track, _ time.Duration, _ bool) error {
	p.reports <- t
	return nil
}

func (p *nowPlayingProv) ReportScrobble(playlist.Track, time.Duration, time.Duration, bool) error {
	return nil
}

// TestPlayTrackFiresNowPlayingForEverySource checks provider reporting after
// both synchronous and asynchronous playback starts.
func TestPlayTrackFiresNowPlayingForEverySource(t *testing.T) {
	for _, path := range []string{
		"/music/local.flac",
		"https://example.com/stream.mp3",
	} {
		t.Run(path, func(t *testing.T) {
			prov := &nowPlayingProv{reports: make(chan playlist.Track, 1)}
			pl := playlist.New()
			track := playlist.Track{Path: path, Title: "T", Stream: playlist.IsURL(path)}
			pl.Add(track)
			m := Model{
				player:    &playbackFakeEngine{},
				playlist:  pl,
				providers: []ProviderEntry{{Key: "p", Name: "P", Provider: prov}},
			}
			cmd := m.playTrack(track)
			if track.Stream {
				if cmd == nil {
					t.Fatal("missing stream playback command")
				}
				m.Update(cmd())
			}
			select {
			case got := <-prov.reports:
				if got.Path != path {
					t.Fatalf("now-playing reported %q, want %q", got.Path, path)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("playTrack did not fire nowPlaying")
			}
		})
	}
}
