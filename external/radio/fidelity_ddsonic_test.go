package radio

// ddsonic: Radio → Discover's Lossless and High Quality (#297, Omakase
// fidelity). Every test runs against offline fixtures: a local httptest
// server, and a fake resolver for mirror discovery. None reaches Radio
// Browser. Each logs the requests it saw, so the run's -v output is the
// cap, mirror and cancellation evidence.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/provider"
)

// fidelityFixture is one reported station listing as the directory might
// answer an advanced search: each codec as Radio Browser reports it, and
// every row a filter must keep or drop for a stated reason.
const fidelityFixture = `[
	{"stationuuid":"u-flac","name":"Flac One","url_resolved":"https://flac.example/live","codec":"FLAC","bitrate":0,"votes":40},
	{"stationuuid":"u-flac-lc","name":"Flac Lower","url_resolved":"https://flac2.example/live","codec":"flac","bitrate":1411,"votes":5},
	{"stationuuid":"u-flac-tag","name":"Tagged Lossless","url_resolved":"https://tag.example/live","codec":"MP3","bitrate":128,"tags":"flac,lossless","votes":90},
	{"stationuuid":"u-ext","name":"Extension Only","url_resolved":"https://ext.example/live.flac","codec":"UNKNOWN","bitrate":0,"votes":80},
	{"stationuuid":"u-opus","name":"Opus Good","url_resolved":"https://opus.example/live","codec":"OPUS","bitrate":128,"votes":30},
	{"stationuuid":"u-opus-low","name":"Opus Low","url_resolved":"https://opus2.example/live","codec":"OPUS","bitrate":96,"votes":70},
	{"stationuuid":"u-ogg","name":"Ogg Container","url_resolved":"https://ogg.example/live","codec":"OGG","bitrate":192,"votes":60},
	{"stationuuid":"u-mp3","name":"Mp3 Good","url_resolved":"https://mp3.example/live","codec":"MP3","bitrate":320,"votes":20},
	{"stationuuid":"u-mp3-low","name":"Mp3 Low","url_resolved":"https://mp32.example/live","codec":"MP3","bitrate":192,"votes":75},
	{"stationuuid":"u-aac","name":"Bare AAC","url_resolved":"https://aac.example/live","codec":"AAC","bitrate":256,"votes":85},
	{"stationuuid":"u-aacp","name":"AAC Plus","url_resolved":"https://aacp.example/live","codec":"AAC+","bitrate":256,"votes":65},
	{"stationuuid":"u-bad","name":"Not A Stream","url_resolved":"file:///etc/passwd","codec":"FLAC","votes":99}
]`

func rankedNames(ranked []provider.RankedTrack) []string {
	out := make([]string, len(ranked))
	for i, r := range ranked {
		out[i] = r.Track.Meta("radio.name")
	}
	return out
}

// Lossless is one bounded request for the stations the directory reports
// as FLAC, by votes, and keeps exactly those: a tag, a file extension or
// any other codec is not a reported FLAC stream.
func TestLosslessStationsAskOnceForReportedFLAC(t *testing.T) {
	asked := discoverDirectory(t, fidelityFixture)
	p := newTestProvider(t)
	ranked, cut, err := p.LosslessStations(context.Background())
	if err != nil {
		t.Fatalf("LosslessStations: %v", err)
	}
	if got, want := rankedNames(ranked), []string{"Flac One", "Flac Lower"}; !slices.Equal(got, want) {
		t.Errorf("lossless = %q, want %q", got, want)
	}
	if cut {
		t.Error("a 12-row reply reported as cut by the limit")
	}
	q := asked()
	t.Logf("requests: %v", q)
	if len(q) != 1 {
		t.Fatalf("asked %d times, want once", len(q))
	}
	want := url.Values{"codec": {"FLAC"}, "order": {"votes"}, "reverse": {"true"},
		"limit": {"100"}, "offset": {"0"}, "hidebroken": {"true"}}
	if q[0].Encode() != want.Encode() {
		t.Errorf("asked %v, want %v", q[0], want)
	}
}

// High Quality is two bounded requests, reported Opus at 128 kbps or more
// and reported MP3 at 256 or more, since one search takes one codec. A bare
// AAC or AAC+ is not evidence of AAC-LC, and OGG names a container, not
// Opus: none of them is asked for or kept.
func TestHighQualityStationsAskOncePerReportedCodec(t *testing.T) {
	asked := discoverDirectory(t, fidelityFixture)
	p := newTestProvider(t)
	ranked, cut, err := p.HighQualityStations(context.Background())
	if err != nil {
		t.Fatalf("HighQualityStations: %v", err)
	}
	if got, want := rankedNames(ranked), []string{"Opus Good", "Mp3 Good"}; !slices.Equal(got, want) {
		t.Errorf("high quality = %q, want %q", got, want)
	}
	if cut {
		t.Error("12-row replies reported as cut by the limit")
	}
	q := asked()
	t.Logf("requests: %v", q)
	if len(q) != 2 {
		t.Fatalf("asked %d times, want twice", len(q))
	}
	for i, want := range []url.Values{
		{"codec": {"OPUS"}, "bitrateMin": {"128"}},
		{"codec": {"MP3"}, "bitrateMin": {"256"}},
	} {
		for k, v := range map[string]string{"order": "votes", "reverse": "true", "limit": "100", "offset": "0", "hidebroken": "true"} {
			want.Set(k, v)
		}
		if q[i].Encode() != want.Encode() {
			t.Errorf("request %d = %v, want %v", i, q[i], want)
		}
	}
}

// flacRows is n playable stations the directory reports as FLAC.
func flacRows(n int) string {
	rows := make([]string, n)
	for i := range rows {
		rows[i] = fmt.Sprintf(`{"stationuuid":"u%d","name":"Flac %03d","url_resolved":"https://f%d.example/live","codec":"FLAC","votes":%d}`, i, i, i, n-i)
	}
	return "[" + strings.Join(rows, ",") + "]"
}

// A list holds at most fidelityLimit stations per request and says when a
// reply reached it, even from a server that ignores the limit it was asked.
func TestFidelityStationsAreCapped(t *testing.T) {
	for _, tc := range []struct {
		rows     int
		wantRows int
		wantCut  bool
	}{{99, 99, false}, {100, 100, true}, {150, 100, true}} {
		t.Run(fmt.Sprint(tc.rows), func(t *testing.T) {
			asked := discoverDirectory(t, flacRows(tc.rows))
			ranked, cut, err := newTestProvider(t).LosslessStations(context.Background())
			if err != nil {
				t.Fatalf("LosslessStations: %v", err)
			}
			t.Logf("reply rows=%d requests=%d kept=%d cut=%v", tc.rows, len(asked()), len(ranked), cut)
			if len(ranked) != tc.wantRows || cut != tc.wantCut {
				t.Errorf("kept %d, cut %v; want %d, %v", len(ranked), cut, tc.wantRows, tc.wantCut)
			}
			if len(asked()) != 1 {
				t.Errorf("asked %d times, want once", len(asked()))
			}
		})
	}
}

// fidelityServer serves handle for each station search and records each
// request's codec, in order.
func fidelityServer(t *testing.T, handle func(w http.ResponseWriter, r *http.Request)) func() []string {
	t.Helper()
	var mu sync.Mutex
	var codecs []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		codecs = append(codecs, r.URL.Query().Get("codec"))
		mu.Unlock()
		handle(w, r)
	}))
	t.Cleanup(srv.Close)
	installCatalogClient(t, srv.URL)
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(codecs)
	}
}

// Leaving a list stops its lookup: a context already ended sends nothing;
// one ended while High Quality's first request is in flight stops that
// request and sends no second one. Either way the error is the context's.
func TestFidelityStationsStopWithTheirContext(t *testing.T) {
	t.Run("ended before", func(t *testing.T) {
		asked := fidelityServer(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(fidelityFixture)) })
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, _, err := newTestProvider(t).HighQualityStations(ctx)
		t.Logf("err=%v requests=%q", err, asked())
		if !errors.Is(err, context.Canceled) || len(asked()) != 0 {
			t.Errorf("err %v after %q, want context.Canceled and no request", err, asked())
		}
	})
	t.Run("ended in flight", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		asked := fidelityServer(t, func(w http.ResponseWriter, r *http.Request) {
			cancel() // the listener leaves while the directory answers
			<-r.Context().Done()
		})
		start := time.Now()
		_, _, err := newTestProvider(t).HighQualityStations(ctx)
		t.Logf("err=%v requests=%q after %v", err, asked(), time.Since(start))
		if !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v, want context.Canceled", err)
		}
		if got := asked(); !slices.Equal(got, []string{"OPUS"}) {
			t.Errorf("requests %q, want only the first (OPUS)", got)
		}
		if time.Since(start) > 2*time.Second {
			t.Error("the in-flight request was not stopped")
		}
	})
}

// When the preferred server fails transiently, a list falls back to a
// discovered mirror through the existing client, and High Quality's second
// request goes straight to the mirror that answered its first: one
// discovery for the whole list, never more than maxMirrorFallbacks mirrors.
func TestFidelityStationsFallBackToOneMirror(t *testing.T) {
	f := installMirrorFixture(t, map[string]http.HandlerFunc{
		preferredHost:                status(http.StatusServiceUnavailable),
		discoveryHost:                jsonBody(`[{"name":"fi1.api.radio-browser.info"}]`),
		"fi1.api.radio-browser.info": jsonBody(fidelityFixture),
	})
	ranked, _, err := newTestProvider(t).HighQualityStations(context.Background())
	t.Logf("hosts=%v", f.requests())
	if err != nil {
		t.Fatalf("HighQualityStations: %v", err)
	}
	if got, want := rankedNames(ranked), []string{"Opus Good", "Mp3 Good"}; !slices.Equal(got, want) {
		t.Errorf("high quality = %q, want %q", got, want)
	}
	want := []string{preferredHost, discoveryHost, "fi1.api.radio-browser.info", "fi1.api.radio-browser.info"}
	if got := f.requests(); !slices.Equal(got, want) {
		t.Errorf("hosts = %v, want %v", got, want)
	}
}

// A list's stations are kept for fidelityCacheTTL by the provider, each
// list on its own: reopening it within that time asks nothing, and sorting
// it never asks (the library sorts the rows it has). A failed or stopped
// load keeps nothing, so the next open asks again; so does a Refresh.
func TestFidelityStationsAreCachedPerList(t *testing.T) {
	fail := false
	asked := fidelityServer(t, func(w http.ResponseWriter, _ *http.Request) {
		if fail {
			http.Error(w, "fixture", http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(fidelityFixture))
	})
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	old := fidelityNow
	fidelityNow = func() time.Time { return now }
	t.Cleanup(func() { fidelityNow = old })
	p := newTestProvider(t)
	open := func(name string, load func(context.Context) ([]provider.RankedTrack, bool, error), want []string) {
		t.Helper()
		ranked, _, err := load(context.Background())
		t.Logf("%s: err=%v kept=%d requests so far=%q", name, err, len(ranked), asked())
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(want) != 0 && !slices.Equal(rankedNames(ranked), want) {
			t.Errorf("%s = %q, want %q", name, rankedNames(ranked), want)
		}
	}
	lossless := []string{"Flac One", "Flac Lower"}
	open("lossless", p.LosslessStations, lossless)
	open("lossless again", p.LosslessStations, lossless)
	open("high quality", p.HighQualityStations, []string{"Opus Good", "Mp3 Good"})
	open("high quality again", p.HighQualityStations, nil)
	if got, want := asked(), []string{"FLAC", "OPUS", "MP3"}; !slices.Equal(got, want) {
		t.Fatalf("requests %q, want %q: each list asked once", got, want)
	}

	now = now.Add(fidelityCacheTTL)
	fail = true
	if _, _, err := p.LosslessStations(context.Background()); err == nil {
		t.Fatal("an expired list was not asked for again")
	}
	fail = false
	open("lossless after a failure", p.LosslessStations, lossless)
	if got := asked(); len(got) != 5 {
		t.Fatalf("requests %q: a failed load was kept", got)
	}

	p.Refresh()
	open("lossless after refresh", p.LosslessStations, lossless)
	if got := asked(); len(got) != 6 {
		t.Fatalf("requests %q: Refresh kept the list", got)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	now = now.Add(fidelityCacheTTL)
	if _, _, err := p.HighQualityStations(ctx); err == nil {
		t.Fatal("a stopped load succeeded")
	}
	open("high quality after a stopped load", p.HighQualityStations, nil)
	if got := asked(); len(got) != 8 {
		t.Fatalf("requests %q: want two more for High Quality", got)
	}
}

// codecRows is n stations the directory reports in codec at bitrate kbps,
// most voted first.
func codecRows(codec string, bitrate, n int) string {
	rows := make([]string, n)
	for i := range rows {
		rows[i] = fmt.Sprintf(`{"stationuuid":"%s%d","name":"%s %03d","url_resolved":"https://%s%d.example/live","codec":%q,"bitrate":%d,"votes":%d}`,
			codec, i, codec, i, strings.ToLower(codec), i, codec, bitrate, n-i)
	}
	return "[" + strings.Join(rows, ",") + "]"
}

// High Quality's cap is per codec: each of its two requests keeps at most
// fidelityLimit stations, so the list holds at most twice that, and says it
// was cut when either reply reached the limit. ddsonic, Omakase III: the
// note's wording rests on this.
func TestHighQualityStationsAreCappedPerCodec(t *testing.T) {
	for _, tc := range []struct {
		opus, mp3         int
		wantOpus, wantMP3 int
		wantCut           bool
	}{{150, 150, 100, 100, true}, {150, 20, 100, 20, true}, {20, 99, 20, 99, false}} {
		t.Run(fmt.Sprint(tc.opus, "+", tc.mp3), func(t *testing.T) {
			asked := fidelityServer(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Query().Get("codec") {
				case "OPUS":
					_, _ = w.Write([]byte(codecRows("OPUS", 160, tc.opus)))
				case "MP3":
					_, _ = w.Write([]byte(codecRows("MP3", 320, tc.mp3)))
				default:
					t.Errorf("asked for codec %q", r.URL.Query().Get("codec"))
				}
			})
			ranked, cut, err := newTestProvider(t).HighQualityStations(context.Background())
			if err != nil {
				t.Fatalf("HighQualityStations: %v", err)
			}
			var opus, mp3 int
			for _, n := range rankedNames(ranked) {
				switch {
				case strings.HasPrefix(n, "OPUS "):
					opus++
				case strings.HasPrefix(n, "MP3 "):
					mp3++
				}
			}
			if opus != tc.wantOpus || mp3 != tc.wantMP3 || cut != tc.wantCut {
				t.Errorf("kept %d Opus and %d MP3, cut %v; want %d, %d, %v", opus, mp3, cut, tc.wantOpus, tc.wantMP3, tc.wantCut)
			}
			if got := asked(); !slices.Equal(got, []string{"OPUS", "MP3"}) {
				t.Errorf("asked for %q, want Opus then MP3, once each", got)
			}
		})
	}
}
