package model

// Enter on a live search album opens its tracks. Enter on a track
// replaces the queue; a and q append and queue next.

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/internal/playback"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/playlist"
)

// spotSearchModel is a library model with Q1, Q2 queued and Q1 playing,
// showing the search overlay's results.
func spotSearchModel(results ...playlist.Track) Model {
	m := newLibraryModel(library.Menu("Music"))
	m.replacePlaylist(tracksOf("Q1", "Q2"))
	m.playlist.SetIndex(0)
	m.spotSearch = spotSearchState{visible: true, screen: spotSearchResults, results: results}
	return m
}

func TestSpotSearchEnterOnTrackReplacesQueue(t *testing.T) {
	m := spotSearchModel(playlist.Track{Path: "T", Title: "T"})
	m.handleSpotSearchResultsKey(libKey("enter"))
	if got := queuePaths(m); !slices.Equal(got, []string{"T"}) {
		t.Errorf("queue = %v, want [T]", got)
	}
	if m.playlist.Index() != 0 || m.spotSearch.visible {
		t.Errorf("index %d, overlay visible %v; want 0 and closed", m.playlist.Index(), m.spotSearch.visible)
	}
}

func TestSpotSearchAlbumActions(t *testing.T) {
	tests := []struct {
		action spotAlbumAction
		want   []string
	}{
		{spotAlbumAppend, []string{"Q1", "Q2", "A1", "A2"}},
		{spotAlbumQueueNext, []string{"Q1", "Q2", "A1", "A2"}},
	}
	for _, tt := range tests {
		m := spotSearchModel()
		const gen = 3
		m.requests.spotAlbum = gen
		m.spotSearch.albumLoading = true
		updated, _ := m.Update(spotAlbumTracksMsg{gen: gen, action: tt.action, album: albumResult("A"), tracks: tracksOf("A1", "A2")})
		m = updated.(Model)
		if got := queuePaths(m); !slices.Equal(got, tt.want) {
			t.Errorf("action %d: queue = %v, want %v", tt.action, got, tt.want)
		}
	}
}

func TestSpotSearchTrackKeysStillAppend(t *testing.T) {
	for _, key := range []string{"a", "q"} {
		m := spotSearchModel(playlist.Track{Path: "T", Title: "T"})
		m.handleSpotSearchResultsKey(libKey(key))
		if got := queuePaths(m); !slices.Equal(got, []string{"Q1", "Q2", "T"}) {
			t.Errorf("%s: queue = %v, want [Q1 Q2 T]", key, got)
		}
	}
}

func TestStopDropsSpotSearchAlbumLoad(t *testing.T) {
	for _, action := range []spotAlbumAction{spotAlbumBrowse, spotAlbumAppend, spotAlbumQueueNext} {
		m := spotSearchModel(albumResult("A"))
		canceled := false
		const gen = 5
		m.requests.spotAlbum = gen
		m.spotSearch.albumLoading = true
		m.spotSearch.cancel = func() { canceled = true }

		updated, _ := m.Update(playback.StopMsg{})
		m = updated.(Model)
		if !canceled || m.spotSearch.albumLoading {
			t.Errorf("action %d: Stop left the album load running (canceled %v, loading %v)", action, canceled, m.spotSearch.albumLoading)
		}
		updated, cmd := m.Update(spotAlbumTracksMsg{gen: gen, action: action, album: albumResult("A"), tracks: tracksOf("A1", "A2")})
		m = updated.(Model)
		if got := queuePaths(m); !slices.Equal(got, []string{"Q1", "Q2"}) || cmd != nil || m.spotSearch.album != nil {
			t.Errorf("action %d: the album landed after Stop: queue %v", action, got)
		}
	}
}

// TestStopKeepsSpotSearchRequests: the overlay's other requests (a text
// search, a playlist add) share its cancel slot; Stop must leave them be.
func TestStopKeepsSpotSearchRequests(t *testing.T) {
	m := spotSearchModel()
	prov := commandsTestProvider{name: "Spotify"}
	m.spotSearch.prov, m.spotSearch.screen = prov, spotSearchInput
	m.spotSearch.query, m.spotSearch.loading = "nofx", true
	canceled := false
	m.spotSearch.cancel = func() { canceled = true }
	const gen = 9
	m.requests.spotSearch = gen

	updated, _ := m.Update(playback.StopMsg{})
	m = updated.(Model)
	if canceled {
		t.Fatal("Stop canceled a text search")
	}
	updated, _ = m.Update(spotSearchResultsMsg{gen: gen, providerName: prov.Name(), query: "nofx", tracks: tracksOf("T")})
	m = updated.(Model)
	if m.spotSearch.screen != spotSearchResults || len(m.spotSearch.results) != 1 {
		t.Errorf("the search's results were dropped after Stop (screen %v, %d results)", m.spotSearch.screen, len(m.spotSearch.results))
	}
}

func TestSpotSearchEnterOnAlbumBrowsesTracks(t *testing.T) {
	for _, name := range []string{"Spotify", "Another provider"} {
		t.Run(name, func(t *testing.T) {
			r := sleepPlayRig(t)
			r.update(tea.WindowSizeMsg{Width: 100, Height: 28})
			r.fading()
			r.openSpotSearch(sleepAlbumProv{commandsTestProvider{name: name}},
				albumResult("Other Album"), albumResult("Selected Album"))
			r.update(libKey("down"))
			open := r.update(libKey("enter"))
			if open == nil {
				t.Fatal("Enter did not request the album tracks")
			}
			if play := r.update(open()); play != nil {
				t.Error("opening the album scheduled playback")
			}
			if got := queuePaths(r.m); !slices.Equal(got, []string{"Q1", "Q2", "Q3"}) || r.m.playlist.Index() != 1 {
				t.Errorf("opening the album changed the queue %v or index %d", got, r.m.playlist.Index())
			}
			if !r.armed() || !r.m.sleep.fading || len(r.e.fades) != 1 {
				t.Error("opening the album interrupted the sleep fade")
			}
			wantInView(t, viewText(r.m), []string{"Selected Album", "A1", "A2"}, []string{"Other Album"})
			r.update(libKey("esc"))
			wantInView(t, viewText(r.m), []string{"Other Album", "Selected Album"}, []string{"A1", "A2"})
			if r.m.spotSearch.cursor != 1 {
				t.Errorf("back selected row %d, want 1", r.m.spotSearch.cursor)
			}
		})
	}
}

type albumRowsProvider struct{ commandsTestProvider }

func (albumRowsProvider) AlbumTracks(string) ([]playlist.Track, error) {
	// Arrange the provider's album order differently from title and track number order.
	return []playlist.Track{
		{Path: "z", Title: "Zeta", TrackNumber: 8, DurationSecs: 123},
		{Path: "a", Title: "Alpha", TrackNumber: 1, DurationSecs: 245},
	}, nil
}

func TestLiveSearchAlbumMatchesLibraryTrackRows(t *testing.T) {
	prov := albumRowsProvider{commandsTestProvider{name: "Spotify"}}
	r := sleepPlayRig(t)
	r.update(tea.WindowSizeMsg{Width: 100, Height: 28})
	r.openSpotSearch(prov, albumResult("Album"))
	r.update(r.update(libKey("enter"))())
	live := viewText(r.m)

	tracks, _ := prov.AlbumTracks("Album")
	level := library.Menu("Album",
		library.Entry{Title: tracks[0].Title, Track: &tracks[0]},
		library.Entry{Title: tracks[1].Title, Track: &tracks[1]})
	m := newLibraryModel(level)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 28})
	catalog := viewText(updated.(Model))
	rowWith := func(view, title string) string {
		for _, row := range strings.Split(view, "\n") {
			if strings.Contains(row, title) {
				return strings.TrimRight(row, " ")
			}
		}
		return ""
	}
	for _, want := range []struct{ title, number, time string }{
		{"Zeta", "1.", "2:03"}, {"Alpha", "2.", "4:05"},
	} {
		wantRow := rowWith(catalog, want.title)
		if !strings.Contains(wantRow, want.number) || !strings.Contains(wantRow, want.time) {
			t.Fatalf("library row lacks number or duration: %q", wantRow)
		}
		if got := rowWith(live, want.title); got != wantRow {
			t.Errorf("live row %q, want library row %q", got, wantRow)
		}
	}
	if strings.Index(live, "Zeta") >= strings.Index(live, "Alpha") {
		t.Error("album tracks changed order")
	}
}

func TestSpotSearchAlbumTrackPlaysAlbumFromIt(t *testing.T) {
	r := sleepPlayRig(t)
	r.update(tea.WindowSizeMsg{Width: 100, Height: 28})
	r.openSpotSearch(sleepAlbumProv{commandsTestProvider{name: "Spotify"}}, albumResult("Album"))
	r.update(r.update(libKey("enter"))())
	r.update(libKey("down"))
	r.update(libKey("enter"))
	if got := queuePaths(r.m); !slices.Equal(got, []string{"A1", "A2"}) || r.m.playlist.Index() != 1 {
		t.Errorf("queue = %v at %d, want [A1 A2] at 1", got, r.m.playlist.Index())
	}
	if r.m.spotSearch.visible {
		t.Error("the search stayed open after playing")
	}
}

type singleTrackAlbumProvider struct{ commandsTestProvider }

func (singleTrackAlbumProvider) AlbumTracks(string) ([]playlist.Track, error) {
	return []playlist.Track{{Path: "S", Title: "Only Song"}}, nil // no duration known
}

func TestSpotSearchSingleTrackReleaseOpensAsAlbum(t *testing.T) {
	r := sleepPlayRig(t)
	r.update(tea.WindowSizeMsg{Width: 100, Height: 28})
	r.openSpotSearch(singleTrackAlbumProvider{commandsTestProvider{name: "Spotify"}}, albumResult("Single"))
	r.update(r.update(libKey("enter"))())
	if got := queuePaths(r.m); !slices.Equal(got, []string{"Q1", "Q2", "Q3"}) {
		t.Errorf("opening the single changed the queue to %v", got)
	}
	if r.m.spotSearch.album == nil || len(r.m.spotSearch.results) != 1 {
		t.Fatalf("the single did not open as a one-track album: %d rows", len(r.m.spotSearch.results))
	}
	wantInView(t, viewText(r.m), []string{"Single", "1. Only Song"}, nil)
}
