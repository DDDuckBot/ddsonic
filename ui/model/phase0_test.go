package model

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/lyrics"
	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/ui"
)

func TestFullVisualizerBlocksHiddenPlaylistMutations(t *testing.T) {
	player := &playbackFakeEngine{}
	p := playlist.New()
	p.Add(playlist.Track{Path: "one.mp3", Title: "One"})
	m := Model{
		player:   player,
		playlist: p,
		vis:      ui.NewVisualizer(float64(player.SampleRate())),
		fullVis:  true,
	}

	m.handleKey(tea.KeyPressMsg{Text: "x"})
	if got := m.playlist.Len(); got != 1 {
		t.Fatalf("playlist length after hidden remove = %d, want 1", got)
	}

	m.handleKey(tea.KeyPressMsg{Code: '?', Text: "?"})
	if m.fullVis {
		t.Fatal("fullVis = true after ?, want false")
	}
	if !m.keymap.visible {
		t.Fatal("keymap.visible = false after ?, want true")
	}
}

func TestClosingProviderSearchCancelsItsRequest(t *testing.T) {
	canceled := false
	m := Model{spotSearch: spotSearchState{
		visible: true,
		cancel:  func() { canceled = true },
	}}

	m.closeSpotSearch()
	if !canceled {
		t.Fatal("provider search request was not canceled")
	}
}

func TestStaleAsyncResponsesDoNotChangeCurrentState(t *testing.T) {
	current := commandsTestProvider{name: "Current"}
	m := Model{
		player:        &playbackFakeEngine{},
		playlist:      playlist.New(),
		provider:      current,
		providerLists: []playlist.PlaylistInfo{{ID: "current", Name: "Current"}},
		provLoading:   true,
		lyrics: lyricsState{
			visible: true,
			loading: true,
			query:   "Artist\nCurrent",
		},
		buffering: true,
	}
	m.playlist.Add(playlist.Track{Path: "current.mp3", Title: "Current"})
	m.requests.lyrics = 2
	m.requests.stream = 2

	updates := []tea.Msg{
		lyricsLoadedMsg{
			lines: []lyrics.Line{{Text: "stale"}},
			query: "Artist\nStale",
			gen:   1,
		},
		streamPlayedMsg{
			path: "current.mp3",
			gen:  1,
			err:  errors.New("stale failure"),
		},
	}
	for _, msg := range updates {
		updated, _ := m.Update(msg)
		m = updated.(Model)
	}

	if got := m.playlist.Tracks()[0].Path; got != "current.mp3" {
		t.Fatalf("playlist track = %q, want current.mp3", got)
	}
	if len(m.lyrics.lines) != 0 || !m.lyrics.loading {
		t.Fatalf("lyrics state = %+v, want stale result ignored", m.lyrics)
	}
	if !m.buffering || m.err != nil {
		t.Fatalf("stream state = buffering:%t err:%v, want unchanged", m.buffering, m.err)
	}
}

func TestProviderRefreshFailureKeepsExistingLists(t *testing.T) {
	current := commandsTestProvider{name: "Current"}
	m := Model{
		provider: current,
		providerLists: []playlist.PlaylistInfo{
			{ID: "mix", Name: "Mix"},
		},
		provLoading: true,
	}
	m.requests.provider = 1

	updated, _ := m.Update(playlistsLoadedMsg{
		providerName: "Current",
		gen:          1,
		err:          errors.New("offline"),
	})
	m = updated.(Model)

	if len(m.providerLists) != 1 || m.providerLists[0].Name != "Mix" {
		t.Fatalf("provider lists after refresh failure = %+v, want prior Mix list", m.providerLists)
	}
	if m.provLoading {
		t.Fatal("provLoading = true after failed refresh, want false")
	}
}

func TestProviderPartialRefreshShowsPublicListsAndWarning(t *testing.T) {
	current := commandsTestProvider{name: "Mixcloud"}
	m := Model{provider: current, provLoading: true}
	m.requests.provider = 1

	updated, _ := m.Update(playlistsLoadedMsg{
		providerName: "Mixcloud",
		gen:          1,
		playlists:    []playlist.PlaylistInfo{{ID: "recent", Name: "Recent Releases", Section: "Discover"}},
		err:          errors.New("mixcloud: account views unavailable: User does not exist"),
	})
	m = updated.(Model)

	if len(m.providerLists) != 1 || m.providerLists[0].Name != "Recent Releases" {
		t.Fatalf("provider lists = %+v, want the public discovery list", m.providerLists)
	}
	if m.err != nil || m.status.kind != feedbackWarning || !strings.Contains(m.status.text, "account views unavailable") {
		t.Fatalf("partial refresh state = err:%v status:%+v", m.err, m.status)
	}
}
