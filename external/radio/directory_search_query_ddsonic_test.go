package radio

// ddsonic (#302): the explicit directory search (SearchDirectoryContext) and
// the Library's capped search (SearchStationsCappedContext) ask the directory
// the same question and keep the same stations. These differential checks
// run both against one offline fixture (httptest on loopback and a fake
// resolver) and compare what they asked, what they kept and how they failed.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"
)

// stationRows is a directory reply of n stations, most voted first, where
// every third one has a stream the player cannot open.
func stationRows(n int) string {
	rows := make([]string, n)
	for i := range n {
		u := fmt.Sprintf("https://s%03d.example/stream", i)
		if i%3 == 2 {
			u = fmt.Sprintf("file:///s%03d", i)
		}
		rows[i] = fmt.Sprintf(`{"name":"Station %03d","url_resolved":%q,"country":"Norway","votes":%d,"bitrate":%d}`, i, u, n-i, 64*(i%3))
	}
	return "[" + strings.Join(rows, ",") + "]"
}

// queryLog records the query of every directory request it serves.
type queryLog struct {
	mu      sync.Mutex
	queries []url.Values
}

func (l *queryLog) serve(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		l.mu.Lock()
		l.queries = append(l.queries, r.URL.Query())
		l.mu.Unlock()
		jsonBody(body)(w, r)
	}
}

func (l *queryLog) take() []url.Values {
	l.mu.Lock()
	defer l.mu.Unlock()
	q := l.queries
	l.queries = nil
	return q
}

func TestDirectorySearchesAskTheSameQuestion(t *testing.T) {
	var log queryLog
	installMirrorFixture(t, map[string]http.HandlerFunc{preferredHost: log.serve(stationRows(4))})
	p := newTestProvider(t)

	if _, err := p.SearchDirectoryContext(context.Background(), "  jazz "); err != nil {
		t.Fatal(err)
	}
	direct := log.take()
	if _, _, err := p.SearchStationsCappedContext(context.Background(), "  jazz "); err != nil {
		t.Fatal(err)
	}
	capped := log.take()

	want := url.Values{"name": {"jazz"}, "order": {"votes"}, "reverse": {"true"}, "limit": {"200"}, "offset": {"0"}, "hidebroken": {"true"}}
	if len(direct) != 1 || !reflect.DeepEqual(direct[0], want) {
		t.Errorf("SearchDirectoryContext asked %v, want one request %v", direct, want)
	}
	if len(capped) != 1 || !reflect.DeepEqual(capped[0], want) {
		t.Errorf("SearchStationsCappedContext asked %v, want one request %v", capped, want)
	}
}

func TestDirectorySearchesKeepTheSameStationsAndCapAtTheLimit(t *testing.T) {
	for _, tc := range []struct {
		rows       int
		wantCapped bool
	}{
		{0, false},
		{1, false},
		{searchLimit - 1, false}, // one short of the cap: the directory had no more
		{searchLimit, true},      // exactly the cap, though unplayable rows are then dropped
		{searchLimit + 1, true},  // a reply past the cap is still capped
	} {
		t.Run(fmt.Sprint(tc.rows), func(t *testing.T) {
			installMirrorFixture(t, map[string]http.HandlerFunc{preferredHost: jsonBody(stationRows(tc.rows))})
			p := newTestProvider(t)

			tracks, err := p.SearchDirectoryContext(context.Background(), "station")
			if err != nil {
				t.Fatal(err)
			}
			ranked, capped, err := p.SearchStationsCappedContext(context.Background(), "station")
			if err != nil {
				t.Fatal(err)
			}
			if capped != tc.wantCapped {
				t.Errorf("capped = %v for %d rows, want %v", capped, tc.rows, tc.wantCapped)
			}
			wantKept := tc.rows - tc.rows/3
			if tracks == nil || ranked == nil || len(tracks) != wantKept || len(ranked) != wantKept {
				t.Fatalf("kept %d tracks (nil %v) and %d ranked (nil %v), want %d non-nil each",
					len(tracks), tracks == nil, len(ranked), ranked == nil, wantKept)
			}
			for i := range tracks {
				row := i + i/2 // the index in the reply, skipping every third row
				if tracks[i].Title != fmt.Sprintf("Station %03d", row) || tracks[i].Path != ranked[i].Track.Path {
					t.Fatalf("station %d: track %q %q, ranked %q %q", i, tracks[i].Title, tracks[i].Path, ranked[i].Track.Title, ranked[i].Track.Path)
				}
				if v := ranked[i].Votes; !v.Known || v.N != tc.rows-row {
					t.Fatalf("station %d votes = %+v, want %d", i, v, tc.rows-row)
				}
			}
		})
	}
}

func TestDirectorySearchesFailAlike(t *testing.T) {
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	for name, tc := range map[string]struct {
		ctx      context.Context
		handlers map[string]http.HandlerFunc
		resolver fakeResolver
		requests int
		want     func(error) bool
	}{
		"preferred server down, no mirror": {
			ctx:      context.Background(),
			handlers: map[string]http.HandlerFunc{preferredHost: status(http.StatusServiceUnavailable)},
			resolver: dnsUnavailable,
			requests: 2, // the preferred server, then the server listing for mirrors
			want:     func(err error) bool { return err != nil && strings.Contains(err.Error(), "503") },
		},
		"every mirror down": {
			ctx: context.Background(),
			handlers: map[string]http.HandlerFunc{
				preferredHost: status(http.StatusServiceUnavailable),
				mirrorA:       status(http.StatusBadGateway),
			},
			resolver: srvRecords(mirrorA + "."),
			requests: 2,
			want:     func(err error) bool { return err != nil && strings.Contains(err.Error(), "502") },
		},
		"ended context": {
			ctx:      ended,
			handlers: map[string]http.HandlerFunc{preferredHost: jsonBody(stationRows(3))},
			resolver: dnsUnavailable,
			requests: 0,
			want:     func(err error) bool { return errors.Is(err, context.Canceled) },
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := installMirrorFixture(t, tc.handlers)
			installResolver(t, tc.resolver)
			p := newTestProvider(t)

			tracks, directErr := p.SearchDirectoryContext(tc.ctx, "jazz")
			directRequests := len(f.requests())
			ranked, capped, cappedErr := p.SearchStationsCappedContext(tc.ctx, "jazz")
			cappedRequests := len(f.requests()) - directRequests

			if !tc.want(directErr) || tracks != nil {
				t.Errorf("SearchDirectoryContext = %v, %v", tracks, directErr)
			}
			if !tc.want(cappedErr) || ranked != nil || capped {
				t.Errorf("SearchStationsCappedContext = %v, %v, %v", ranked, capped, cappedErr)
			}
			if directErr != nil && cappedErr != nil && directErr.Error() != cappedErr.Error() {
				t.Errorf("errors differ: %q and %q", directErr, cappedErr)
			}
			if directRequests != tc.requests || cappedRequests != tc.requests {
				t.Errorf("requests = %d and %d, want %d each", directRequests, cappedRequests, tc.requests)
			}
		})
	}
}
