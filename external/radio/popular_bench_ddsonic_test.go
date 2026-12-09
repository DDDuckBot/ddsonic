package radio

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

// popularReply is a synthetic directory reply of n stations carrying every
// field a station search returns, so its size is that of a real reply.
func popularReply(n int) string {
	var b strings.Builder
	b.WriteString("[")
	for i := range n {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, `{"changeuuid":"00000000-0000-4000-8000-%012d","stationuuid":"00000000-0000-4000-9000-%012d","serveruuid":null,`+
			`"name":"Example Station %d","url":"https://stream%d.example/live","url_resolved":"https://stream%d.example/live.mp3",`+
			`"homepage":"https://station%d.example/","favicon":"https://station%d.example/favicon.png","tags":"pop,rock,news,talk,example",`+
			`"country":"Example Country","countrycode":"XX","iso_3166_2":null,"state":"Example Region","language":"english","languagecodes":"en",`+
			`"votes":%d,"lastchangetime":"2026-12-01 00:00:00","lastchangetime_iso8601":"2026-12-01T00:00:00Z","codec":"MP3","bitrate":128,"hls":0,`+
			`"lastcheckok":1,"lastchecktime":"2026-12-06 00:00:00","lastchecktime_iso8601":"2026-12-06T00:00:00Z","lastcheckoktime":"2026-12-06 00:00:00",`+
			`"lastcheckoktime_iso8601":"2026-12-06T00:00:00Z","lastlocalchecktime":"2026-12-06 00:00:00","lastlocalchecktime_iso8601":"2026-12-06T00:00:00Z",`+
			`"clicktimestamp":"2026-12-06 00:00:00","clicktimestamp_iso8601":"2026-12-06T00:00:00Z","clickcount":%d,"clicktrend":3,"ssl_error":0,`+
			`"geo_lat":null,"geo_long":null,"geo_distance":null,"has_extended_info":false}`,
			i, i, i, i, i, i, i, 100000-i, 5000-i)
	}
	b.WriteString("]")
	return b.String()
}

// BenchmarkPopularStations measures one Popular Stations load end to end
// against a local server: request, decode, filtering and ranking.
func BenchmarkPopularStations(b *testing.B) {
	for _, n := range []int{500, 1000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			body := popularReply(n)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(body))
			}))
			defer srv.Close()
			u, _ := url.Parse(srv.URL)
			old := catalogClient
			catalogClient = &http.Client{Transport: hostRewriter{target: u, rt: http.DefaultTransport}}
			defer func() { catalogClient = old }()
			p := &Provider{}
			b.SetBytes(int64(len(body)))
			b.ReportAllocs()
			for b.Loop() {
				if _, _, err := p.PopularStationsContext(context.Background()); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

// The benchmark's reply decodes to n playable stations, the limit cutting it.
func TestPopularReplyFixture(t *testing.T) {
	discoverDirectory(t, popularReply(popularLimit))
	ranked, cut, err := newTestProvider(t).PopularStationsContext(context.Background())
	if err != nil || !cut || len(ranked) != popularLimit {
		t.Fatalf("fixture = %d stations, cut %v, %v", len(ranked), cut, err)
	}
	t.Logf("a %d-station reply is %d bytes", popularLimit, len(popularReply(popularLimit)))
}
