package radio

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/provider"
)

// discoverDirectory serves body to every station search and records each
// request's query.
func discoverDirectory(t *testing.T, body string) func() []url.Values {
	t.Helper()
	var mu sync.Mutex
	var asked []url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/json/stations/search" {
			t.Errorf("asked %q, want a station search", r.URL.Path)
		}
		mu.Lock()
		asked = append(asked, r.URL.Query())
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	installCatalogClient(t, srv.URL)
	return func() []url.Values {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(asked)
	}
}

func trackTitles(tracks []playlist.Track) []string {
	out := make([]string, len(tracks))
	for i, tr := range tracks {
		out[i] = tr.Title + " <" + tr.Path + ">"
	}
	return out
}

// Trending is one bounded request for the directory's trending stations.
// The rows keep its order and are station tracks as other directory lists
// build them; streams that are not http(s) are dropped.
func TestTrendingStations(t *testing.T) {
	asked := discoverDirectory(t, `[
		{"name":"Zulu FM","url_resolved":"https://z.example/live","country":"Norway","bitrate":128,"codec":"MP3","tags":"pop","clicktrend":90,"votes":12},
		{"name":"Local File","url_resolved":"/etc/passwd","clicktrend":80,"votes":99},
		{"name":"Alpha","url_resolved":"http://a.example/live","clicktrend":70,"votes":0}
	]`)
	p := newTestProvider(t)
	ranked, err := p.TrendingStations()
	if err != nil {
		t.Fatalf("TrendingStations: %v", err)
	}
	// Each station's votes come beside it (#297), a real 0 included, and
	// never in the track's ProviderMeta, which favorites save.
	var tracks []playlist.Track
	for i, want := range []provider.Count{provider.Counted(12), provider.Counted(0)} {
		if i < len(ranked) && ranked[i].Votes != want {
			t.Errorf("station %d votes = %+v, want %+v", i, ranked[i].Votes, want)
		}
	}
	for _, r := range ranked {
		for k := range r.Track.ProviderMeta {
			if strings.Contains(k, "vote") {
				t.Errorf("%s carries %s in ProviderMeta", r.Track.Title, k)
			}
		}
		tracks = append(tracks, r.Track)
	}
	want := []string{"Zulu FM [128k] · Norway <https://z.example/live>", "Alpha <http://a.example/live>"}
	if got := trackTitles(tracks); !slices.Equal(got, want) {
		t.Errorf("trending = %q, want %q", got, want)
	}
	if s, ok := StationFromTrack(tracks[0]); !ok || s.Name != "Zulu FM" || s.Codec != "MP3" || s.Country != "Norway" {
		t.Errorf("trending row is not a directory station: %+v, %v", s, ok)
	}
	q := asked()
	if len(q) != 1 {
		t.Fatalf("asked %d times, want once", len(q))
	}
	if q[0].Get("order") != SortTrend || q[0].Get("reverse") != "true" || q[0].Get("limit") != "50" || q[0].Get("hidebroken") != "true" {
		t.Errorf("asked %v, want the 50 most trending working stations", q[0])
	}
}

// Surprise Me is one bounded random draw that shows one station: the first
// playable one with a name.
func TestSurpriseStation(t *testing.T) {
	asked := discoverDirectory(t, `[
		{"name":"Bad Scheme","url_resolved":"ssh://x.example/"},
		{"name":"  ","url_resolved":"https://blank.example/"},
		{"name":"Lucky Radio","url_resolved":"https://lucky.example/live","country":"Chile"},
		{"name":"Second","url_resolved":"https://second.example/live"}
	]`)
	p := newTestProvider(t)
	tracks, err := p.SurpriseStation()
	if err != nil {
		t.Fatalf("SurpriseStation: %v", err)
	}
	if got, want := trackTitles(tracks), []string{"Lucky Radio · Chile <https://lucky.example/live>"}; !slices.Equal(got, want) {
		t.Errorf("draw = %q, want %q", got, want)
	}
	q := asked()
	if len(q) != 1 {
		t.Fatalf("asked %d times, want once", len(q))
	}
	if q[0].Get("order") != SortRandom || q[0].Get("limit") != "10" || q[0].Get("hidebroken") != "true" {
		t.Errorf("asked %v, want a random draw of 10 working stations", q[0])
	}
}

// A draw with nothing playable shows no station rather than failing.
func TestSurpriseStationNothingPlayable(t *testing.T) {
	discoverDirectory(t, `[{"name":"Bad","url_resolved":"file:///x"}]`)
	tracks, err := newTestProvider(t).SurpriseStation()
	if err != nil || len(tracks) != 0 {
		t.Errorf("draw = %q, %v; want no station and no error", trackTitles(tracks), err)
	}
}

// A failed request is the list's error.
func TestDiscoverDirectoryFails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(srv.Close)
	installCatalogClient(t, srv.URL)
	p := newTestProvider(t)
	if _, err := p.TrendingStations(); err == nil {
		t.Error("trending: no error from a failed directory")
	}
	if _, err := p.SurpriseStation(); err == nil {
		t.Error("surprise: no error from a failed directory")
	}
}
