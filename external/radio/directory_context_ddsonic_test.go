package radio

// ddsonic (#297): directory lookups stop when their caller does, a newer
// search stops the one it replaces, and one genre action keeps using the
// mirror that answered for it. All fixtures are offline (httptest on
// loopback and a fake resolver).

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/provider"
)

const (
	mirrorA = "fi1.api.radio-browser.info"
	mirrorB = "nl1.api.radio-browser.info"
)

// hanging answers only when the request's context ends, and reports each
// request it holds on started.
func hanging(started chan<- string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if started != nil {
			started <- r.URL.Query().Get("name")
		}
		<-r.Context().Done()
	}
}

func awaitStart(t *testing.T, started <-chan string) string {
	t.Helper()
	select {
	case name := <-started:
		return name
	case <-time.After(5 * time.Second):
		t.Fatal("the directory request did not start")
		return ""
	}
}

func TestGenreSpellingsReuseTheMirrorThatAnswered(t *testing.T) {
	f := installMirrorFixture(t, map[string]http.HandlerFunc{
		preferredHost: status(http.StatusServiceUnavailable),
		mirrorA:       jsonBody(stationsJSON),
		mirrorB:       jsonBody(stationsJSON),
	})
	installResolver(t, srvRecords(mirrorA+".", mirrorB+"."))

	b := &tagBrowser{variants: map[string][]string{"jazz": {"jazz", "Jazz ", "jazz music"}}}
	if _, err := b.GenreTracks("jazz", SortVotes); err != nil {
		t.Fatalf("GenreTracks: %v", err)
	}
	got := f.requests()
	if len(got) != 4 || got[0] != preferredHost || got[1] == preferredHost || got[2] != got[1] || got[3] != got[1] {
		t.Fatalf("hosts = %v, want the preferred server once, then the mirror that answered for every spelling", got)
	}

	// The next action starts on the preferred server again.
	if _, err := b.GenreTracks("jazz", SortVotes); err != nil {
		t.Fatalf("second GenreTracks: %v", err)
	}
	if again := f.requests()[len(got)]; again != preferredHost {
		t.Fatalf("next action began on %s, want %s", again, preferredHost)
	}
}

func TestGenreSpellingsLeaveAReusedMirrorThatFails(t *testing.T) {
	var mu sync.Mutex
	first := ""
	answerOnce := func(host string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			if first == "" {
				first = host
			}
			ok := first != host || r.URL.Query().Get("tag") == "jazz"
			mu.Unlock()
			if !ok {
				status(http.StatusServiceUnavailable)(w, r)
				return
			}
			jsonBody(stationsJSON)(w, r)
		}
	}
	f := installMirrorFixture(t, map[string]http.HandlerFunc{
		preferredHost: status(http.StatusServiceUnavailable),
		mirrorA:       answerOnce(mirrorA),
		mirrorB:       answerOnce(mirrorB),
	})
	installResolver(t, srvRecords(mirrorA+".", mirrorB+"."))

	b := &tagBrowser{variants: map[string][]string{"jazz": {"jazz", "Jazz "}}}
	if _, err := b.GenreTracks("jazz", SortVotes); err != nil {
		t.Fatalf("GenreTracks: %v", err)
	}
	got := f.requests()
	if len(got) != 4 || got[0] != preferredHost || got[2] != got[1] || got[3] == got[1] || got[3] == preferredHost {
		t.Fatalf("hosts = %v, want preferred, mirror, the same mirror, then the other mirror", got)
	}
}

func TestPlaceTracksStopWhenTheirContextIsCancelled(t *testing.T) {
	started := make(chan string, 1)
	f := installMirrorFixture(t, map[string]http.HandlerFunc{
		preferredHost: hanging(started),
		mirrorA:       jsonBody(stationsJSON),
	})
	installResolver(t, srvRecords(mirrorA+"."))
	p := newPlaceProvider(t, "NO")

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := p.TracksContext(ctx, "p:0")
		done <- err
	}()
	awaitStart(t, started)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancelling did not stop the place lookup")
	}
	if got := f.requests(); len(got) != 1 {
		t.Fatalf("hosts = %v, want no mirror after cancellation", got)
	}
}

func TestDirectoryLookupsHonourAnEndedContext(t *testing.T) {
	f := installMirrorFixture(t, map[string]http.HandlerFunc{
		preferredHost: jsonBody(`[]`),
	})
	p := newPlaceProvider(t, "NO")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if _, err := p.GenresContext(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("countries GenresContext err = %v", err)
	}
	if _, err := p.GenreTracksContext(ctx, "NO", SortVotes); !errors.Is(err, context.Canceled) {
		t.Errorf("place GenreTracksContext err = %v", err)
	}
	tags := p.GenreBrowserFor(browseTagsID).(*tagBrowser)
	if _, err := tags.GenresContext(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("tags GenresContext err = %v", err)
	}
	if _, err := tags.GenreTracksContext(ctx, "jazz", SortVotes); !errors.Is(err, context.Canceled) {
		t.Errorf("tag GenreTracksContext err = %v", err)
	}
	if added, err := p.LoadCatalogPageContext(ctx, 0, 10); added != 0 || !errors.Is(err, context.Canceled) {
		t.Errorf("LoadCatalogPageContext = (%d, %v)", added, err)
	}
	if _, err := p.SearchDirectoryContext(ctx, "jazz"); !errors.Is(err, context.Canceled) {
		t.Errorf("SearchDirectoryContext err = %v", err)
	}
	// ddsonic (#297): the library's ranked, capped station lists and its
	// raw tag index (Genres & Tags).
	if _, _, err := p.GenreStationsCappedContext(ctx, "NO", SortVotes); !errors.Is(err, context.Canceled) {
		t.Errorf("place GenreStationsCappedContext err = %v", err)
	}
	if _, _, err := tags.GenreStationsCappedContext(ctx, "jazz", SortVotes); !errors.Is(err, context.Canceled) {
		t.Errorf("tag GenreStationsCappedContext err = %v", err)
	}
	if _, _, err := p.SearchStationsCappedContext(ctx, "jazz"); !errors.Is(err, context.Canceled) {
		t.Errorf("SearchStationsCappedContext err = %v", err)
	}
	raw := p.LibraryGenreBrowserFor(browseTagsID)
	if _, err := raw.(provider.DirectoryGenreBrowser).GenresContext(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("raw tags GenresContext err = %v", err)
	}
	if _, err := raw.(provider.DirectoryGenreBrowser).GenreTracksContext(ctx, "jazz", SortVotes); !errors.Is(err, context.Canceled) {
		t.Errorf("raw tag GenreTracksContext err = %v", err)
	}
	if _, _, err := raw.(provider.DirectoryCappedGenreBrowser).GenreStationsCappedContext(ctx, "jazz", SortVotes); !errors.Is(err, context.Canceled) {
		t.Errorf("raw tag GenreStationsCappedContext err = %v", err)
	}
	if got := f.requests(); len(got) != 0 {
		t.Fatalf("hosts = %v, want no request with an ended context", got)
	}
}

func TestSupersededSearchStopsAndOnlyTheLatestCommits(t *testing.T) {
	started := make(chan string, 2)
	installMirrorFixture(t, map[string]http.HandlerFunc{
		preferredHost: func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("name") == "old" {
				hanging(started)(w, r)
				return
			}
			jsonBody(`[{"name":"New FM","url_resolved":"https://new.example/stream"}]`)(w, r)
		},
	})
	for _, replace := range []struct {
		name          string
		update        func(*Provider)
		wantSearching bool
	}{
		{"newer search", func(p *Provider) { _, _ = p.SearchCatalog("new") }, true},
		{"cleared search", func(p *Provider) { p.ClearSearch() }, false},
	} {
		t.Run(replace.name, func(t *testing.T) {
			p := newTestProvider(t)
			type result struct {
				n   int
				err error
			}
			done := make(chan result, 1)
			go func() {
				n, err := p.SearchCatalog("old")
				done <- result{n, err}
			}()
			awaitStart(t, started)
			replace.update(p)
			select {
			case r := <-done:
				if r.n != 0 || r.err != nil {
					t.Fatalf("superseded SearchCatalog = (%d, %v), want (0, nil)", r.n, r.err)
				}
			case <-time.After(2 * time.Second):
				t.Fatal("the superseded search kept running")
			}
			if p.IsSearching() != replace.wantSearching {
				t.Fatalf("IsSearching = %v", p.IsSearching())
			}
			if replace.wantSearching {
				lists, _ := p.Playlists()
				if len(lists) != 1 || !strings.HasPrefix(lists[0].Name, "New FM") {
					t.Fatalf("Playlists = %+v, want only the newer search's result", lists)
				}
			}
		})
	}
}

func TestSearchDirectoryMatchesSearchRowsAndLeavesPaneSearchAlone(t *testing.T) {
	installMirrorFixture(t, map[string]http.HandlerFunc{
		preferredHost: jsonBody(`[
			{"name":"Jazz FM","url_resolved":"https://jazz.example/stream","country":"Norway","bitrate":128},
			{"name":"Bad","url_resolved":"file:///etc/passwd"},
			{"name":"Blues","url_resolved":"http://blues.example/stream"}]`),
	})
	p := newTestProvider(t)
	p.SetSearchResults([]CatalogStation{{Name: "Kept", URL: "https://kept.example/stream"}})

	tracks, err := p.SearchDirectoryContext(context.Background(), "jazz")
	if err != nil {
		t.Fatal(err)
	}
	if len(tracks) != 2 || tracks[0].Title != "Jazz FM" || tracks[1].Title != "Blues" {
		t.Fatalf("tracks = %+v", tracks)
	}
	// Each is the track Tracks returns for that search row.
	fresh := newTestProvider(t)
	if _, err := fresh.SearchCatalog("jazz"); err != nil {
		t.Fatal(err)
	}
	row, err := fresh.Tracks("s:0")
	if err != nil || len(row) != 1 || row[0].Title != tracks[0].Title || row[0].Path != tracks[0].Path || row[0].Meta("radio.bitrate") != tracks[0].Meta("radio.bitrate") {
		t.Fatalf("search row track = %+v, directory search track = %+v", row, tracks[0])
	}

	lists, _ := p.Playlists()
	if len(lists) != 1 || !strings.HasPrefix(lists[0].Name, "Kept") {
		t.Fatalf("pane search results changed: %+v", lists)
	}
}
