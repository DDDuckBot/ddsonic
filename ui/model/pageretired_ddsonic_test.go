package model

// ddsonic: the web pages yt-dlp played (SoundCloud, Mixcloud, Bandcamp,
// Bilibili, NetEase) and SoundCloud searches were retired with it. Every way
// the TUI and the control socket take one in says so, and nothing is
// played, queued or saved in its place.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/internal/pageretired"
	"github.com/bjarneo/cliamp/ipc"
	"github.com/bjarneo/cliamp/playlist"
)

var retiredPages = []string{
	"https://soundcloud.com/artist/track",
	"https://artist.bandcamp.com/album/name",
	"https://www.mixcloud.com/creator/show/",
	"https://music.163.com/#/song?id=1973665667",
	"https://www.bilibili.com/video/BV1xxxxxxxxx",
	"scsearch1:lofi beats",
}

func TestURLInputRefusesRetiredPages(t *testing.T) {
	for _, ref := range retiredPages {
		m := Model{urlInputting: true, urlInput: ref}
		cmd := m.handleURLInputKey(tea.KeyPressMsg{Code: tea.KeyEnter})
		if cmd == nil {
			t.Fatalf("%s: Enter returned no command", ref)
		}
		if err, ok := cmd().(error); !ok || !errors.Is(err, pageretired.ErrRetired) {
			t.Errorf("%s: the input produced %v, want the retirement", ref, err)
		}
	}
}

func TestIPCURLRefusesRetiredPages(t *testing.T) {
	for _, ref := range retiredPages {
		player := &playbackFakeEngine{}
		m := Model{player: player, playlist: playlist.New()}
		reply := make(chan ipc.Response, 1)
		msg := m.handleIPCURL(ipc.URLRequestMsg{URL: ref, Play: true, Reply: reply})()
		m.handleIPCURLResult(msg.(ipcURLLoadResult))
		resp := <-reply
		if resp.OK || !strings.Contains(resp.Error, pageretired.ErrRetired.Error()) {
			t.Errorf("%s: reply %+v, want the retirement", ref, resp)
		}
		if m.playlist.Len() != 0 || len(player.playCalls) != 0 {
			t.Errorf("%s: queued %d, played %q; want nothing", ref, m.playlist.Len(), player.playCalls)
		}
	}
}

// A page that reaches playback from a playlist file or a saved queue fails
// saying the pages were retired, not that the track is gated.
func TestStreamPlayedRetiredPageSaysSo(t *testing.T) {
	player := &playbackFakeEngine{}
	p := playlist.New()
	p.Add(playlist.Track{Title: "Track", Path: retiredPages[0], Stream: true})
	p.SetIndex(0)
	m := Model{player: player, playlist: p}
	track, _ := m.playlist.Current()
	m.playTrack(track)

	updated, _ := m.Update(streamPlayedMsg{path: track.Path, gen: m.requests.stream, err: pageretired.Refuse(track.Path)})
	m = updated.(Model)

	if !strings.Contains(m.status.text, pageretired.ErrRetired.Error()) || strings.Contains(m.status.text, "gated") {
		t.Errorf("status = %q, want the retirement", m.status.text)
	}
}

// Save of a page track, from the keyboard or the control socket, downloads
// nothing and makes no downloads folder.
func TestSaveRefusesRetiredPages(t *testing.T) {
	for _, ref := range retiredPages {
		downloads := filepath.Join(t.TempDir(), "downloads")
		p := playlist.New()
		p.Add(playlist.Track{Title: "Track", Path: ref, Stream: true})
		p.SetIndex(0)
		m := Model{playlist: p}
		m.SetDownloadsDirectory(downloads)

		if cmd := m.saveTrack(); cmd != nil {
			t.Errorf("%s: Save returned a command", ref)
		}
		if !strings.Contains(m.status.text, pageretired.ErrRetired.Error()) {
			t.Errorf("%s: status = %q, want the retirement", ref, m.status.text)
		}

		reply := make(chan ipc.Response, 1)
		if cmd := m.handleIPCSave(ipc.SaveRequestMsg{Reply: reply}); cmd != nil {
			cmd()
		}
		if resp := <-reply; resp.OK || !strings.Contains(resp.Error, pageretired.ErrRetired.Error()) {
			t.Errorf("%s: IPC save replied %+v, want the retirement", ref, resp)
		}
		if _, err := os.Stat(downloads); !os.IsNotExist(err) {
			t.Errorf("%s: a refused Save made the downloads folder: %v", ref, err)
		}
	}
}
