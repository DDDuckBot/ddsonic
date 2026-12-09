package model

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/external/radio"
	"github.com/bjarneo/cliamp/history"
	"github.com/bjarneo/cliamp/ipc"
	"github.com/bjarneo/cliamp/playlist"
)

// ddsonic (#302): the start and track-start work a supported start provider
// does behind the Library. Every request goes to an in-process transport, so
// nothing here reaches the network.

// startRecorder stands in for http.DefaultTransport, which the Radio Browser
// and cliamp radio clients use. It answers directory pages with full pages, so
// implicit paging would keep going, and the channel list with one channel.
type startRecorder struct {
	mu   sync.Mutex
	urls []string
}

func (r *startRecorder) RoundTrip(req *http.Request) (*http.Response, error) {
	r.mu.Lock()
	r.urls = append(r.urls, req.URL.Host+req.URL.Path+"?"+req.URL.RawQuery)
	r.mu.Unlock()
	body, status := "", http.StatusNotFound
	switch {
	case strings.HasSuffix(req.URL.Path, "/json/stations/search"):
		limit := 0
		fmt.Sscan(req.URL.Query().Get("limit"), &limit)
		offset := 0
		fmt.Sscan(req.URL.Query().Get("offset"), &offset)
		stations := make([]map[string]any, limit)
		for i := range stations {
			n := offset + i
			stations[i] = map[string]any{"name": fmt.Sprintf("Station %d", n), "url_resolved": fmt.Sprintf("http://127.0.0.1:9/s%d", n)}
		}
		b, _ := json.Marshal(stations)
		body, status = string(b), http.StatusOK
	case req.URL.Host == "radio.cliamp.stream" && req.URL.Path == "/stations":
		body, status = `{"stations":[{"id":"synthetic","name":"Synthetic","stream":"http://127.0.0.1:9/live"}]}`, http.StatusOK
	}
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}, Request: req}, nil
}

func (r *startRecorder) matching(part string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for _, u := range r.urls {
		if strings.Contains(u, part) {
			out = append(out, u)
		}
	}
	return out
}

func recordStartRequests(t *testing.T) *startRecorder {
	t.Helper()
	rec := &startRecorder{}
	orig := http.DefaultTransport
	http.DefaultTransport = rec
	t.Cleanup(func() { http.DefaultTransport = orig })
	return rec
}

// startModel builds the model the way main does for an interactive start:
// New with the start provider, then the Library, which always owns the screen.
func startModel(t *testing.T, entry ProviderEntry, queued ...playlist.Track) Model {
	t.Helper()
	pl := playlist.New()
	pl.Add(queued...)
	m := New(&playbackFakeEngine{}, pl, []ProviderEntry{entry}, entry.Key, nil, nil, nil)
	m.historyStore = history.NewAt(filepath.Join(t.TempDir(), "history.toml"))
	m.SetLibrary(testLibraryRoot())
	return m
}

// runProviderWork runs cmd and feeds the provider-list and catalog messages it
// produces back through Update, as the program would. Timers and other
// messages are dropped. It returns the provider messages it delivered.
func runProviderWork(t *testing.T, m Model, cmd tea.Cmd) (Model, []tea.Msg) {
	t.Helper()
	var seen []tea.Msg
	var run func(cmd tea.Cmd, depth int)
	run = func(cmd tea.Cmd, depth int) {
		if cmd == nil {
			return
		}
		if depth > 20 {
			t.Fatal("provider work did not settle")
		}
		switch msg := cmd().(type) {
		case tea.BatchMsg:
			for _, c := range msg {
				run(c, depth+1)
			}
		case radioListsRefreshMsg, playlistsLoadedMsg, catalogBatchMsg:
			seen = append(seen, msg)
			updated, next := m.Update(msg)
			m = updated.(Model)
			run(next, depth+1)
		}
	}
	run(cmd, 0)
	return m, seen
}

func radioStartEntry(t *testing.T) (ProviderEntry, *radio.Provider) {
	t.Helper()
	t.Setenv("DDSONIC_CONFIG_DIR", t.TempDir())
	p := radio.New(radio.Options{Favorites: radio.LoadFavorites()})
	return ProviderEntry{Key: "radio", Name: "Radio", Provider: p}, p
}

func listIDs(lists []playlist.PlaylistInfo) []string {
	ids := make([]string, len(lists))
	for i, l := range lists {
		ids[i] = l.ID
	}
	return ids
}

// A radio start (--provider radio or provider = "radio") pages nothing from
// the directory behind the Library: not at start and not when a track starts.
// The local rows and history are unchanged.
func TestRadioStartPagesNoDirectoryBehindTheLibrary(t *testing.T) {
	for _, tc := range []struct {
		name   string
		queued []playlist.Track
	}{
		{name: "empty start"},
		{name: "positional start", queued: []playlist.Track{{Path: "/music/one.flac", Title: "One"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := recordStartRequests(t)
			entry, p := radioStartEntry(t)
			m := startModel(t, entry, tc.queued...)

			m, seen := runProviderWork(t, m, m.Init())
			if len(seen) == 0 {
				t.Fatal("start did not refresh the Radio rows")
			}
			track := playlist.Track{Path: "/music/now.flac", Title: "Now"}
			_, cmd := m.beginPlaybackTrack(track)
			m, _ = runProviderWork(t, m, cmd)

			if got := rec.matching("radio-browser"); len(got) != 0 {
				t.Errorf("directory requests behind the Library = %q, want none", got)
			}
			lists, err := p.Playlists()
			if err != nil {
				t.Fatal(err)
			}
			want := []string{"l:0"} // no location question (Omakase V §17)
			if got := listIDs(lists); strings.Join(got, " ") != strings.Join(want, " ") {
				t.Errorf("Radio rows = %v, want %v", got, want)
			}
			wantProjected := append([]string{"browse:countries", "browse:tags"}, want...)
			if got := listIDs(m.providerLists); strings.Join(got, " ") != strings.Join(wantProjected, " ") {
				t.Errorf("projected Radio rows = %v, want %v", got, wantProjected)
			}
			entries, err := m.historyStore.Recent(10)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 1 || entries[0].Track.Path != track.Path {
				t.Errorf("history = %+v, want the started track", entries)
			}
		})
	}
}

// Explicit control-socket paging stays: provider.catalog loads a page, and
// its c:N rows are listed, resolved and loaded.
func TestIPCRadioCatalogPagingRoundTrip(t *testing.T) {
	rec := recordStartRequests(t)
	entry, _ := radioStartEntry(t)
	m := startModel(t, entry)

	call := func(req ipc.LibraryRequestMsg) (ipc.Response, tea.Msg) {
		t.Helper()
		reply := make(chan ipc.Response, 1)
		req.Provider, req.Reply = "radio", reply
		cmd := m.handleIPCLibrary(req)
		if cmd == nil {
			t.Fatalf("%s returned no command", req.Op)
		}
		msg := cmd()
		select {
		case resp := <-reply:
			return resp, msg
		default:
			return ipc.Response{}, msg
		}
	}

	resp, _ := call(ipc.LibraryRequestMsg{Op: "provider.catalog", Offset: 0, Limit: 3})
	if !resp.OK || resp.Total != 3 {
		t.Fatalf("provider.catalog = %+v, want 3 added", resp)
	}
	if got := rec.matching("/json/stations/search"); len(got) != 1 || !strings.Contains(got[0], "limit=3") || !strings.Contains(got[0], "offset=0") {
		t.Fatalf("directory requests = %q, want one page at offset 0, limit 3", got)
	}

	resp, _ = call(ipc.LibraryRequestMsg{Op: "provider.playlists"})
	var ids []string
	for _, item := range resp.Playlists {
		ids = append(ids, item.ID)
	}
	if want := "l:0 c:0 c:1 c:2"; strings.Join(ids, " ") != want {
		t.Fatalf("provider.playlists = %v, want %s", ids, want)
	}

	resp, _ = call(ipc.LibraryRequestMsg{Op: "provider.tracks", Playlist: "c:1"})
	if !resp.OK || len(resp.Tracks) != 1 || resp.Tracks[0].Path != "http://127.0.0.1:9/s1" {
		t.Fatalf("provider.tracks c:1 = %+v", resp)
	}

	_, msg := call(ipc.LibraryRequestMsg{Op: "provider.load", Playlist: "c:2"})
	load, ok := msg.(ipcProviderLoadResult)
	if !ok || load.err != nil || len(load.tracks) != 1 || load.tracks[0].Path != "http://127.0.0.1:9/s2" {
		t.Fatalf("provider.load c:2 = %#v", msg)
	}
}

// signInListsProvider asks for sign-in on every list request, as Spotify does
// before the listener has signed in.
type signInListsProvider struct{ calls *int }

func (signInListsProvider) Name() string { return "Spotify" }
func (p signInListsProvider) Playlists() ([]playlist.PlaylistInfo, error) {
	*p.calls++
	return nil, playlist.ErrNeedsAuth
}
func (signInListsProvider) Tracks(string) ([]playlist.Track, error) { return nil, nil }

// The Spotify and cliamp starts keep their list prefetch at start and on a
// track start: Spotify's opens its session and asks for sign-in, cliamp's
// warms the channel list the Library reads.
func TestOtherStartsKeepTheirListPrefetch(t *testing.T) {
	t.Run("spotify", func(t *testing.T) {
		calls := 0
		m := startModel(t, ProviderEntry{Key: "spotify", Name: "Spotify", Provider: signInListsProvider{calls: &calls}})
		m, _ = runProviderWork(t, m, m.Init())
		if calls != 1 || !m.provSignIn {
			t.Fatalf("start: lists=%d signIn=%v, want 1 and true", calls, m.provSignIn)
		}
		_, cmd := m.beginPlaybackTrack(playlist.Track{Path: "/music/now.flac"})
		runProviderWork(t, m, cmd)
		if calls != 2 {
			t.Fatalf("track start: lists=%d, want 2", calls)
		}
	})
	t.Run("cliamp", func(t *testing.T) {
		rec := recordStartRequests(t)
		m := startModel(t, ProviderEntry{Key: "cliamp", Name: "cliamp radio", Provider: radio.NewChannels()})
		m, seen := runProviderWork(t, m, m.Init())
		if got := rec.matching("radio.cliamp.stream/stations"); len(got) != 1 {
			t.Fatalf("channel list requests = %q, want one at start", got)
		}
		if len(seen) != 1 || strings.Join(listIDs(m.providerLists), " ") != "synthetic" {
			t.Fatalf("start: messages=%d rows=%v", len(seen), listIDs(m.providerLists))
		}
		_, cmd := m.beginPlaybackTrack(playlist.Track{Path: "/music/now.flac"})
		_, seen = runProviderWork(t, m, cmd)
		if len(seen) != 1 {
			t.Fatalf("track start delivered %d list refreshes, want 1", len(seen))
		}
	})
}
