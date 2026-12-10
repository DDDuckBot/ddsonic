package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/artwork"
	"github.com/bjarneo/cliamp/internal/appmeta"
	"github.com/bjarneo/cliamp/internal/musicbrainz"
	"github.com/bjarneo/cliamp/ui/model"
)

// fakeServices answers MusicBrainz and Cover Art Archive requests in
// process, records them, and never reaches a network.
type fakeServices struct {
	mu   sync.Mutex
	reqs []recordedReq
}

type recordedReq struct {
	url, ua string
	at      time.Time
}

const fakeReleaseID = "11111111-2222-4333-8444-555555555555"

func (f *fakeServices) RoundTrip(req *http.Request) (*http.Response, error) {
	f.mu.Lock()
	f.reqs = append(f.reqs, recordedReq{url: req.URL.String(), ua: req.Header.Get("User-Agent"), at: time.Now()})
	f.mu.Unlock()
	resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Request: req}
	switch {
	case strings.HasPrefix(req.URL.Path, "/ws/2/release/"):
		resp.Header.Set("Content-Type", "application/json")
		resp.Body = io.NopCloser(strings.NewReader(`{"id":"` + fakeReleaseID + `","title":"Synthetic Album"}`))
	case strings.HasPrefix(req.URL.Path, "/release/"):
		resp.Header.Set("Content-Type", "image/png")
		resp.Body = io.NopCloser(strings.NewReader("not decoded here"))
	default:
		resp.StatusCode = http.StatusNotFound
		resp.Body = io.NopCloser(strings.NewReader(""))
	}
	return resp, nil
}

func (f *fakeServices) recorded() []recordedReq {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]recordedReq(nil), f.reqs...)
}

// noNetwork fails the test on any request.
type noNetwork struct{ t *testing.T }

func (n noNetwork) RoundTrip(req *http.Request) (*http.Response, error) {
	n.t.Errorf("request sent before opting in: %s", req.URL)
	return nil, http.ErrHandlerTimeout
}

// Built while metadata_enrichment is off, as main builds it so Settings can
// turn it on, the lookup sends nothing: not as it is built, wired, or
// closed, and hands the program nothing.
func TestMetadataLookupWiredOffSendsNothing(t *testing.T) {
	var m model.Model
	m.SetMetadataEnrichment(false)
	sent := make(chan tea.Msg, 1)
	if err := wireMetadataLookup(&m, func(msg tea.Msg) { sent <- msg }, noNetwork{t}); err != nil {
		t.Fatal(err)
	}
	m.CloseMetadataLookup()
	select {
	case msg := <-sent:
		t.Errorf("handed the program %T while off", msg)
	default:
	}
}

// On, the service names the documented HTTPS hosts and the project's
// User-Agent: a known release ID goes to MusicBrainz, and its verified
// release's front cover to the Cover Art Archive.
func TestMetadataServiceUsesDocumentedHTTPSEndpoints(t *testing.T) {
	fake := &fakeServices{}
	svc, err := metadataService(fake)
	if err != nil || svc == nil {
		t.Fatalf("metadataService = %v, %v", svc, err)
	}
	res, err := svc.Resolve(context.Background(), musicbrainz.Query{Source: "local", ReleaseID: fakeReleaseID})
	if err != nil || res.Release == nil {
		t.Fatalf("Resolve = %+v, %v; want a verified release", res, err)
	}
	if _, err := svc.FrontCover(context.Background(), res.Release); err != nil {
		t.Fatalf("FrontCover: %v", err)
	}
	got := fake.recorded()
	want := []string{
		"https://musicbrainz.org/ws/2/release/" + fakeReleaseID + "?fmt=json&inc=artist-credits+release-groups",
		"https://coverartarchive.org/release/" + fakeReleaseID + "/front-500",
	}
	if len(got) != len(want) {
		t.Fatalf("requests = %+v, want %d", got, len(want))
	}
	for i := range want {
		if got[i].url != want[i] {
			t.Errorf("request %d = %s, want %s", i, got[i].url, want[i])
		}
		if got[i].ua != appmeta.UserAgent() || !strings.Contains(got[i].ua, "https://github.com/DaphnisDuck/ddsonic") {
			t.Errorf("request %d User-Agent = %q, want the project's %q", i, got[i].ua, appmeta.UserAgent())
		}
	}
}

// Every service the app builds shares one gate per service: two of them
// asking MusicBrainz start at least a second apart, and the Cover Art
// Archive has a gate of its own.
func TestMetadataServicesShareOneGatePerService(t *testing.T) {
	fake := &fakeServices{}
	a, errA := metadataService(fake)
	b, errB := metadataService(fake)
	if errA != nil || errB != nil {
		t.Fatal(errA, errB)
	}
	ctx := context.Background()
	q := musicbrainz.Query{Source: "local", ReleaseID: fakeReleaseID}
	resA, err := a.Resolve(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.Resolve(ctx, q); err != nil {
		t.Fatal(err)
	}
	if _, err := b.FrontCover(ctx, resA.Release); err != nil {
		t.Fatal(err)
	}
	got := fake.recorded()
	if len(got) < 3 {
		t.Fatalf("requests = %d, want 3", len(got))
	}
	// The gates are the process's: an earlier test may have used a slot, so
	// only the spacing between this test's own requests is checked.
	if gap := got[1].at.Sub(got[0].at); gap < musicbrainz.DefaultRateInterval-50*time.Millisecond {
		t.Errorf("second MusicBrainz request %v after the first, want at least %v", gap, musicbrainz.DefaultRateInterval)
	}
	if !strings.HasPrefix(got[2].url, "https://coverartarchive.org/") {
		t.Fatalf("third request = %s, want the Cover Art Archive", got[2].url)
	}
}

// hangingTransport holds every request until its context ends, as a
// stalled connection would.
type hangingTransport struct{ started chan struct{} }

func (h hangingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	h.started <- struct{}{}
	<-req.Context().Done()
	return nil, req.Context().Err()
}

// Quitting with a lookup stalled on the network does not wait for the
// network: Close cancels it, returns promptly and delivers nothing.
func TestMetadataLookupTeardownIsBounded(t *testing.T) {
	h := hangingTransport{started: make(chan struct{}, 1)}
	svc, err := metadataService(h)
	if err != nil {
		t.Fatal(err)
	}
	delivered := make(chan musicbrainz.Result, 1)
	s, err := musicbrainz.NewSession(musicbrainz.SessionConfig{
		Resolver: svc,
		Deliver:  func(r musicbrainz.Result) { delivered <- r },
		Enabled:  func() bool { return true },
	})
	if err != nil {
		t.Fatal(err)
	}
	s.Request(musicbrainz.Query{Source: "local", Artist: "Synthetic Artist", Title: "Synthetic Title"})
	select {
	case <-h.started:
	case <-time.After(5 * time.Second): // at most a gate slot away
		t.Fatal("the lookup never reached the transport")
	}
	closed := make(chan struct{})
	go func() { s.Close(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("Close waited on the stalled request")
	}
	select {
	case r := <-delivered:
		t.Fatalf("delivered %+v after Close", r)
	default:
	}
}

// releaseWithGroup answers a release lookup with its release group, so a
// test can have ResolveAlbum confirm a group without a network.
type releaseWithGroup struct{}

const fakeGroupID = "66666666-7777-4888-8999-aaaaaaaaaaaa"

func (releaseWithGroup) RoundTrip(req *http.Request) (*http.Response, error) {
	body := `{"id":"` + fakeReleaseID + `","title":"Synthetic Album","release-group":{"id":"` + fakeGroupID + `","title":"Synthetic Album"}}`
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
}

// guardNet resolves every name to addr and records the addresses dialed,
// failing every dial: nothing leaves the process.
type guardNet struct {
	addr   string
	mu     sync.Mutex
	dialed []string
}

func (g *guardNet) LookupIPAddr(context.Context, string) ([]net.IPAddr, error) {
	return []net.IPAddr{{IP: net.ParseIP(g.addr)}}, nil
}

func (g *guardNet) Dial(_ context.Context, _, addr string) (net.Conn, error) {
	g.mu.Lock()
	g.dialed = append(g.dialed, addr)
	g.mu.Unlock()
	return nil, errors.New("guardNet: no network")
}

// The station album cover's image client asks the documented Cover Art
// Archive host over HTTPS, through the guard: a name resolving to a
// loopback address is refused without a dial, and a public one is dialed
// only at the validated address and port 443. The production guard
// approves only the documented image hosts and takes the environment's
// proxy, refusing through it.
func TestAlbumCoverServiceIsGuarded(t *testing.T) {
	svc, err := musicbrainz.New(musicbrainz.Config{BaseURL: musicBrainzBaseURL, Transport: releaseWithGroup{}, Gate: musicbrainz.NewGate(0)})
	if err != nil {
		t.Fatal(err)
	}
	res, err := svc.ResolveAlbum(context.Background(), musicbrainz.Query{Source: "radio", ReleaseID: fakeReleaseID})
	if err != nil || res.ReleaseGroup == nil {
		t.Fatalf("setup: ResolveAlbum = %+v, %v", res, err)
	}
	for _, tc := range []struct {
		addr, dial string
	}{{"127.0.0.1", ""}, {"11.22.33.44", "11.22.33.44:443"}} {
		n := &guardNet{addr: tc.addr}
		g := coverArtGuard()
		g.Resolver, g.Dial = n, n.Dial
		g.Proxy = func(*url.URL) (*url.URL, error) { return nil, nil }
		caa, err := albumCoverService(g)
		if err != nil {
			t.Fatal(err)
		}
		_, err = caa.ReleaseGroupFrontCover(context.Background(), res.ReleaseGroup)
		if err == nil {
			t.Fatalf("%s: a cover arrived with no network", tc.addr)
		}
		if tc.dial == "" && !errors.Is(err, artwork.ErrRefused) {
			t.Errorf("%s: err = %v, want refused", tc.addr, err)
		}
		if got := strings.Join(n.dialed, ","); got != tc.dial {
			t.Errorf("%s: dialed %q, want %q", tc.addr, got, tc.dial)
		}
	}

	g := coverArtGuard()
	if g.Resolver != nil || g.Dial != nil || g.Proxy != nil {
		t.Error("the production guard carries an injected resolver, dialer or proxy")
	}
	for host, want := range map[string]bool{"coverartarchive.org": true, "archive.org": true, "ia800000.us.archive.org": true, "images.example": true, "": false} {
		if g.Allow(host) != want {
			t.Errorf("production guard Allow(%q) = %v, want %v", host, !want, want)
		}
	}
}

// A station's album is sent to MusicBrainz only when the guard would send
// the Cover Art Archive request its cover needs: with a proxy applying to
// https://coverartarchive.org (the guard refuses through any proxy), album
// resolution answers "no album" at once and sends nothing, so the
// station's artwork shows. NO_PROXY naming the archive lets it through, as
// it lets the guard. The proxy is read from the environment at each
// resolution, with the guard's own logic.
func TestAlbumResolverSendsNothingWhenCoverArtIsProxied(t *testing.T) {
	q := musicbrainz.Query{Source: "radio", Artist: "Synthetic Artist", Title: "Synthetic Title", Album: "Synthetic Album"}
	for _, tc := range []struct {
		name, httpsProxy, noProxy string
		sent                      int
	}{
		{"no proxy", "", "", 1},
		{"proxy applies", "http://proxy.invalid:3128", "", 0},
		{"proxy, archive excluded", "http://proxy.invalid:3128", "coverartarchive.org,archive.org", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, k := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy", "NO_PROXY", "no_proxy"} {
				t.Setenv(k, "")
			}
			t.Setenv("HTTPS_PROXY", tc.httpsProxy)
			t.Setenv("NO_PROXY", tc.noProxy)
			fake := &fakeServices{} // in process: answers 404, sends nothing anywhere
			svc, err := musicbrainz.New(musicbrainz.Config{BaseURL: musicBrainzBaseURL, Transport: fake, Gate: musicbrainz.NewGate(0)})
			if err != nil {
				t.Fatal(err)
			}
			res, err := stationAlbumResolver(svc, coverArtGuard()).Resolve(context.Background(), q)
			if err != nil || res.ReleaseGroup != nil {
				t.Fatalf("Resolve = %+v, %v; want no album and no error", res, err)
			}
			if n := len(fake.recorded()); n != tc.sent {
				t.Errorf("MusicBrainz requests: %d, want %d", n, tc.sent)
			}
			if tc.sent == 0 && res.Reason != reasonCoverArtRefused {
				t.Errorf("reason %q, want %q", res.Reason, reasonCoverArtRefused)
			}
		})
	}
}

// albumWiring takes what wireMetadataLookup hands Track Info, as
// *model.Model would, and keeps the station album resolver.
type albumWiring struct{ resolve musicbrainz.Resolver }

func (w *albumWiring) SetMetadataLookup(model.MetadataService, func(tea.Msg)) error { return nil }

func (w *albumWiring) SetRadioAlbumCover(r musicbrainz.Resolver, _ func(context.Context, *musicbrainz.VerifiedReleaseGroup) (musicbrainz.CoverImage, error), _ func(tea.Msg)) error {
	w.resolve = r
	return nil
}

// The production wiring gives Track Info the gated station album resolver,
// not the service's own: with a proxy applying to the Cover Art Archive,
// the album wireMetadataLookup wires sends nothing to MusicBrainz; with the
// archive excluded, it goes out on the transport the lookup was wired with.
func TestWiredStationAlbumResolverIsGated(t *testing.T) {
	q := musicbrainz.Query{Source: "radio", Artist: "Synthetic Artist", Title: "Synthetic Title", Album: "Synthetic Album"}
	for _, tc := range []struct {
		name, noProxy string
		sent          int
	}{
		{"proxy applies", "", 0},
		{"archive excluded", "coverartarchive.org,archive.org", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clearProxyEnv(t)
			t.Setenv("HTTPS_PROXY", "http://proxy.invalid:3128")
			t.Setenv("NO_PROXY", tc.noProxy)
			fake := &fakeServices{} // in process: answers 404, sends nothing anywhere
			var w albumWiring
			if err := wireMetadataLookup(&w, func(tea.Msg) {}, fake); err != nil || w.resolve == nil {
				t.Fatalf("wireMetadataLookup: %v, resolver %v", err, w.resolve)
			}
			res, err := w.resolve.Resolve(context.Background(), q)
			if err != nil || res.ReleaseGroup != nil {
				t.Fatalf("Resolve = %+v, %v; want no album and no error", res, err)
			}
			if n := len(fake.recorded()); n != tc.sent {
				t.Errorf("MusicBrainz requests: %d, want %d", n, tc.sent)
			}
			if tc.sent == 0 && res.Reason != reasonCoverArtRefused {
				t.Errorf("reason %q, want %q", res.Reason, reasonCoverArtRefused)
			}
		})
	}
}

// clearProxyEnv empties every proxy variable for the test.
func clearProxyEnv(t *testing.T) {
	t.Helper()
	for _, k := range []string{"HTTP_PROXY", "http_proxy", "HTTPS_PROXY", "https_proxy", "ALL_PROXY", "all_proxy", "NO_PROXY", "no_proxy", "REQUEST_METHOD"} {
		t.Setenv(k, "")
	}
}

// dialRecorder fails every dial and records its address: whether a request
// went to a proxy or directly, with no network.
type dialRecorder struct {
	mu     sync.Mutex
	dialed []string
}

func (d *dialRecorder) dial(_ context.Context, _, addr string) (net.Conn, error) {
	d.mu.Lock()
	d.dialed = append(d.dialed, addr)
	d.mu.Unlock()
	return nil, errors.New("dialRecorder: no network")
}

// The lookup's own transport resolves the proxy as the rest of ddsonic's
// environment handling does (httpclient.EnvProxy): ALL_PROXY when the
// scheme's own variable is unset, the scheme's ahead of it, NO_PROXY's
// bypass, and a setting it cannot read or SOCKS5 credentials refused
// before any connection rather than going direct.
func TestMetadataTransportHonoursTheProxyEnvironment(t *testing.T) {
	const target = "https://musicbrainz.org/ws/2/release/" + fakeReleaseID
	for _, tc := range []struct {
		name string
		env  map[string]string
		dial string // "": no connection at all
	}{
		{"no proxy", nil, "musicbrainz.org:443"},
		{"ALL_PROXY socks5h", map[string]string{"ALL_PROXY": "socks5h://all.example:1080"}, "all.example:1080"},
		{"all_proxy http", map[string]string{"all_proxy": "http://all.example:3128"}, "all.example:3128"},
		{"HTTPS_PROXY ahead of ALL_PROXY", map[string]string{"HTTPS_PROXY": "http://https.example:3128", "ALL_PROXY": "socks5h://all.example:1080"}, "https.example:3128"},
		{"HTTP_PROXY does not apply to https", map[string]string{"HTTP_PROXY": "http://http.example:3128"}, "musicbrainz.org:443"},
		{"ALL_PROXY, host in NO_PROXY", map[string]string{"ALL_PROXY": "socks5h://all.example:1080", "NO_PROXY": "musicbrainz.org"}, "musicbrainz.org:443"},
		{"malformed ALL_PROXY", map[string]string{"ALL_PROXY": "http://%zz"}, ""},
		{"malformed HTTPS_PROXY, valid ALL_PROXY", map[string]string{"HTTPS_PROXY": "http://%zz", "ALL_PROXY": "socks5h://all.example:1080"}, ""},
		{"SOCKS5 credentials", map[string]string{"ALL_PROXY": "socks5h://user:secret@all.example:1080"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clearProxyEnv(t)
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			rec := &dialRecorder{}
			tr := metadataTransport()
			tr.DialContext = rec.dial
			req, _ := http.NewRequest(http.MethodGet, target, nil)
			if resp, err := tr.RoundTrip(req); err == nil {
				resp.Body.Close()
				t.Fatal("a reply arrived with no network")
			} else if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "%zz") {
				t.Errorf("error %q repeats the proxy setting", err)
			}
			if got := strings.Join(rec.dialed, ","); got != tc.dial {
				t.Errorf("dialed %q, want %q", got, tc.dial)
			}
		})
	}
}

// connectRecorder is a loopback HTTP proxy that records each CONNECT and
// refuses it: nothing goes further.
func connectRecorder(t *testing.T) (addr string, connects func() []string) {
	t.Helper()
	var mu sync.Mutex
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got = append(got, r.Method+" "+r.Host)
		mu.Unlock()
		http.Error(w, "refused", http.StatusForbidden)
	}))
	t.Cleanup(srv.Close)
	return srv.Listener.Addr().String(), func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), got...)
	}
}

// Built as main builds it (no transport given), the service sends both the
// text lookup and a verified release's Cover Art Archive front through the
// proxy ALL_PROXY names; neither goes directly.
func TestMetadataServiceDefaultHonoursAllProxy(t *testing.T) {
	setup, err := musicbrainz.New(musicbrainz.Config{BaseURL: musicBrainzBaseURL, Transport: &fakeServices{}, Gate: musicbrainz.NewGate(0)})
	if err != nil {
		t.Fatal(err)
	}
	res, err := setup.Resolve(context.Background(), musicbrainz.Query{Source: "local", ReleaseID: fakeReleaseID})
	if err != nil || res.Release == nil {
		t.Fatalf("setup: Resolve = %+v, %v", res, err)
	}

	addr, connects := connectRecorder(t)
	clearProxyEnv(t)
	t.Setenv("ALL_PROXY", "http://"+addr)
	svc, err := metadataService(nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Resolve(context.Background(), musicbrainz.Query{Source: "local", ReleaseID: fakeReleaseID}); err == nil {
		t.Error("the text lookup succeeded through a proxy refusing it")
	}
	if _, err := svc.FrontCover(context.Background(), res.Release); err == nil {
		t.Error("the cover arrived through a proxy refusing it")
	}
	want := "CONNECT musicbrainz.org:443,CONNECT coverartarchive.org:443"
	if got := strings.Join(connects(), ","); got != want {
		t.Errorf("proxy saw %q, want %q", got, want)
	}
}
