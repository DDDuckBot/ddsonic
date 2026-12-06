package radio

// ddsonic: Radio Browser requests start on the preferred server and, on a
// transient failure, fall back to a bounded number of mirrors discovered
// through DNS (the directory's documented SRV record) or, when DNS cannot
// name one, through its /json/servers listing. Every test resolves through a
// fake resolver: none makes a real DNS query.

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// mirrorFixture serves every Radio Browser host from one httptest server and
// dispatches on the host the client asked for, so a test can make each mirror
// behave differently and see which hosts were tried, in order.
type mirrorFixture struct {
	mu       sync.Mutex
	hosts    []string
	handlers map[string]http.HandlerFunc
}

func (f *mirrorFixture) requests() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.hosts...)
}

type hostRecorder struct {
	target  *url.URL
	fixture *mirrorFixture
}

func (h hostRecorder) RoundTrip(req *http.Request) (*http.Response, error) {
	h.fixture.mu.Lock()
	h.fixture.hosts = append(h.fixture.hosts, req.URL.Host)
	h.fixture.mu.Unlock()
	clone := req.Clone(req.Context())
	clone.Header.Set("X-Fixture-Host", req.URL.Host)
	clone.URL.Scheme = h.target.Scheme
	clone.URL.Host = h.target.Host
	clone.Host = h.target.Host
	return http.DefaultTransport.RoundTrip(clone)
}

func installMirrorFixture(t *testing.T, handlers map[string]http.HandlerFunc) *mirrorFixture {
	t.Helper()
	f := &mirrorFixture{handlers: handlers}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h, ok := f.handlers[r.Header.Get("X-Fixture-Host")]
		if !ok {
			http.Error(w, "unknown host", http.StatusNotFound)
			return
		}
		h(w, r)
	}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	old := catalogClient
	catalogClient = &http.Client{Timeout: 5 * time.Second, Transport: hostRecorder{target: u, fixture: f}}
	t.Cleanup(func() { catalogClient = old })
	installResolver(t, dnsUnavailable)
	return f
}

// fakeResolver answers the SRV lookup offline.
type fakeResolver func(ctx context.Context, service, proto, name string) (string, []*net.SRV, error)

func (r fakeResolver) LookupSRV(ctx context.Context, service, proto, name string) (string, []*net.SRV, error) {
	return r(ctx, service, proto, name)
}

func installResolver(t *testing.T, r fakeResolver) {
	t.Helper()
	old := catalogResolver
	catalogResolver = r
	t.Cleanup(func() { catalogResolver = old })
}

// No test in this package may query real DNS: tests that serve a transient
// failure through their own client would otherwise start mirror discovery
// against the system resolver.
func init() { catalogResolver = dnsUnavailable }

// dnsUnavailable is a resolver that cannot answer, as on a host without DNS.
var dnsUnavailable fakeResolver = func(context.Context, string, string, string) (string, []*net.SRV, error) {
	return "", nil, &net.DNSError{Err: "no DNS in fixture", Name: "_api._tcp.radio-browser.info", IsTemporary: true}
}

// srvRecords is a resolver that answers the Radio Browser SRV record with
// targets, and fails any other name.
func srvRecords(targets ...string) fakeResolver {
	return func(_ context.Context, service, proto, name string) (string, []*net.SRV, error) {
		if service != "api" || proto != "tcp" || name != "radio-browser.info" {
			return "", nil, &net.DNSError{Err: "unexpected name", Name: name, IsNotFound: true}
		}
		var srvs []*net.SRV
		for _, t := range targets {
			srvs = append(srvs, &net.SRV{Target: t, Port: 443})
		}
		return "_api._tcp.radio-browser.info.", srvs, nil
	}
}

func jsonBody(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}
}

func status(code int) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "fixture", code) }
}

const (
	preferredHost = "de1.api.radio-browser.info"
	discoveryHost = "all.api.radio-browser.info"
	stationsJSON  = `[{"name":"Jazz FM","url_resolved":"https://jazz.example/stream"}]`
)

func TestStationsPreferredServerMakesNoDiscoveryRequest(t *testing.T) {
	f := installMirrorFixture(t, map[string]http.HandlerFunc{
		preferredHost: jsonBody(stationsJSON),
	})
	stations, err := Stations(StationQuery{Name: "jazz"})
	if err != nil || len(stations) != 1 {
		t.Fatalf("Stations = %+v, %v", stations, err)
	}
	if got := f.requests(); len(got) != 1 || got[0] != preferredHost {
		t.Fatalf("hosts = %v, want only %s", got, preferredHost)
	}
}

func TestStationsFallBackToDiscoveredMirrorOnTransientFailure(t *testing.T) {
	for _, code := range []int{http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout} {
		t.Run(http.StatusText(code), func(t *testing.T) {
			f := installMirrorFixture(t, map[string]http.HandlerFunc{
				preferredHost:                status(code),
				discoveryHost:                jsonBody(`[{"ip":"192.0.2.1","name":"de1.api.radio-browser.info"},{"ip":"192.0.2.2","name":"fi1.api.radio-browser.info"}]`),
				"fi1.api.radio-browser.info": jsonBody(stationsJSON),
			})
			stations, err := Stations(StationQuery{Name: "jazz"})
			if err != nil || len(stations) != 1 || stations[0].Name != "Jazz FM" {
				t.Fatalf("Stations = %+v, %v", stations, err)
			}
			want := []string{preferredHost, discoveryHost, "fi1.api.radio-browser.info"}
			if got := f.requests(); strings.Join(got, ",") != strings.Join(want, ",") {
				t.Fatalf("hosts = %v, want %v", got, want)
			}
		})
	}
}

func TestCatalogIndexesFallBackToo(t *testing.T) {
	f := installMirrorFixture(t, map[string]http.HandlerFunc{
		preferredHost:                status(http.StatusServiceUnavailable),
		discoveryHost:                jsonBody(`[{"name":"nl1.api.radio-browser.info"}]`),
		"nl1.api.radio-browser.info": jsonBody(`[{"name":"Norway","iso_3166_1":"NO","stationcount":3}]`),
	})
	countries, err := FetchCountries()
	if err != nil || len(countries) != 1 || countries[0].Code != "NO" {
		t.Fatalf("FetchCountries = %+v, %v", countries, err)
	}
	if got := f.requests(); len(got) != 3 {
		t.Fatalf("hosts = %v, want preferred, discovery, mirror", got)
	}
}

func TestStationsDoNotFallBackOnPermanentFailure(t *testing.T) {
	for name, h := range map[string]http.HandlerFunc{
		"not found":    status(http.StatusNotFound),
		"bad request":  status(http.StatusBadRequest),
		"invalid JSON": jsonBody(`{not valid`),
		"over cap":     jsonBody(paddedJSON(`[]`, maxCatalogBody+1)),
	} {
		t.Run(name, func(t *testing.T) {
			f := installMirrorFixture(t, map[string]http.HandlerFunc{
				preferredHost:                h,
				discoveryHost:                jsonBody(`[{"name":"fi1.api.radio-browser.info"}]`),
				"fi1.api.radio-browser.info": jsonBody(stationsJSON),
			})
			if _, err := Stations(StationQuery{Name: "jazz"}); err == nil {
				t.Fatal("Stations succeeded; a permanent failure must not be retried elsewhere")
			}
			if got := f.requests(); len(got) != 1 {
				t.Fatalf("hosts = %v, want only the preferred server", got)
			}
		})
	}
}

func TestStationsMirrorAttemptsAreBounded(t *testing.T) {
	var list []string
	handlers := map[string]http.HandlerFunc{preferredHost: status(http.StatusServiceUnavailable)}
	for _, m := range []string{"a1", "b1", "c1", "d1", "e1", "f1", "g1"} {
		host := m + ".api.radio-browser.info"
		list = append(list, `{"name":"`+host+`"}`)
		handlers[host] = status(http.StatusServiceUnavailable)
	}
	handlers[discoveryHost] = jsonBody("[" + strings.Join(list, ",") + "]")
	f := installMirrorFixture(t, handlers)

	_, err := Stations(StationQuery{Name: "jazz"})
	if err == nil || !strings.Contains(err.Error(), "HTTP 503") {
		t.Fatalf("err = %v, want the last HTTP 503", err)
	}
	got := f.requests()
	if len(got) != 2+maxMirrorFallbacks {
		t.Fatalf("hosts = %v, want preferred + discovery + %d mirrors", got, maxMirrorFallbacks)
	}
}

// Discovery is trusted only to name Radio Browser API hosts. Anything else in
// the listing is ignored, so a tampered listing cannot send the request (and
// its query) to another host.
func TestStationsIgnoreForeignOrMalformedMirrorNames(t *testing.T) {
	f := installMirrorFixture(t, map[string]http.HandlerFunc{
		preferredHost: status(http.StatusServiceUnavailable),
		discoveryHost: jsonBody(`[{"name":"evil.example"},{"name":"api.radio-browser.info.evil.example"},` +
			`{"name":"x/.api.radio-browser.info"},{"name":"user@a.api.radio-browser.info"},{"name":""},` +
			`{"name":"de1.api.radio-browser.info"},{"name":"DE2.API.RADIO-BROWSER.INFO"}]`),
		"de2.api.radio-browser.info": jsonBody(stationsJSON),
	})
	if _, err := Stations(StationQuery{Name: "jazz"}); err != nil {
		t.Fatalf("Stations: %v", err)
	}
	want := []string{preferredHost, discoveryHost, "de2.api.radio-browser.info"}
	if got := f.requests(); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("hosts = %v, want %v", got, want)
	}
}

func TestStationsDiscoveryFailureReportsOriginalError(t *testing.T) {
	installMirrorFixture(t, map[string]http.HandlerFunc{
		preferredHost: status(http.StatusServiceUnavailable),
		discoveryHost: status(http.StatusInternalServerError),
	})
	_, err := Stations(StationQuery{Name: "jazz"})
	if err == nil || !strings.Contains(err.Error(), "radio-browser: HTTP 503") {
		t.Fatalf("err = %v, want the preferred server's HTTP 503", err)
	}
}

func TestStationsContextCancellationStopsWithoutFallback(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	f := installMirrorFixture(t, map[string]http.HandlerFunc{
		preferredHost: func(w http.ResponseWriter, r *http.Request) {
			cancel()
			<-r.Context().Done()
		},
		discoveryHost:                jsonBody(`[{"name":"fi1.api.radio-browser.info"}]`),
		"fi1.api.radio-browser.info": jsonBody(stationsJSON),
	})
	_, err := StationsContext(ctx, StationQuery{Name: "jazz"})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if got := f.requests(); len(got) != 1 {
		t.Fatalf("hosts = %v, want no request after cancellation", got)
	}
}

func TestStationsRequestTimeoutFallsBack(t *testing.T) {
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	f := installMirrorFixture(t, map[string]http.HandlerFunc{
		preferredHost: func(w http.ResponseWriter, r *http.Request) {
			select {
			case <-release:
			case <-r.Context().Done():
			}
		},
		discoveryHost:                jsonBody(`[{"name":"fi1.api.radio-browser.info"}]`),
		"fi1.api.radio-browser.info": jsonBody(stationsJSON),
	})
	old := catalogRequestTimeout
	catalogRequestTimeout = 100 * time.Millisecond
	t.Cleanup(func() { catalogRequestTimeout = old })

	if _, err := Stations(StationQuery{Name: "jazz"}); err != nil {
		t.Fatalf("Stations: %v", err)
	}
	if got := f.requests(); len(got) != 3 || got[2] != "fi1.api.radio-browser.info" {
		t.Fatalf("hosts = %v, want fallback after the timeout", got)
	}
}

// The listing is served by the same round-robin name as the preferred
// server, so an overloaded directory can fail both. DNS names the mirrors
// without asking any web server, so the healthy mirror is still reached and
// the listing is never requested.
func TestStationsDNSMirrorSurvivesFailingListing(t *testing.T) {
	f := installMirrorFixture(t, map[string]http.HandlerFunc{
		preferredHost:                status(http.StatusServiceUnavailable),
		discoveryHost:                status(http.StatusServiceUnavailable),
		"fi1.api.radio-browser.info": jsonBody(stationsJSON),
	})
	installResolver(t, srvRecords("de1.api.radio-browser.info.", "fi1.api.radio-browser.info."))

	stations, err := Stations(StationQuery{Name: "jazz"})
	if err != nil || len(stations) != 1 {
		t.Fatalf("Stations = %+v, %v", stations, err)
	}
	want := []string{preferredHost, "fi1.api.radio-browser.info"}
	if got := f.requests(); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("hosts = %v, want %v (no listing request)", got, want)
	}
}

func TestStationsDNSMirrorsAreFilteredAndBounded(t *testing.T) {
	handlers := map[string]http.HandlerFunc{
		preferredHost: status(http.StatusServiceUnavailable),
		discoveryHost: jsonBody(`[{"name":"zz1.api.radio-browser.info"}]`),
	}
	targets := []string{"evil.example.", "api.radio-browser.info.evil.example.", "DE1.API.RADIO-BROWSER.INFO."}
	for _, m := range []string{"a1", "b1", "c1", "d1"} {
		host := m + ".api.radio-browser.info"
		targets = append(targets, host+".")
		handlers[host] = status(http.StatusBadGateway)
	}
	f := installMirrorFixture(t, handlers)
	installResolver(t, srvRecords(targets...))

	_, err := Stations(StationQuery{Name: "jazz"})
	if err == nil || !strings.Contains(err.Error(), "HTTP 502") {
		t.Fatalf("err = %v, want the last mirror's HTTP 502", err)
	}
	got := f.requests()
	if len(got) != 1+maxMirrorFallbacks || got[0] != preferredHost {
		t.Fatalf("hosts = %v, want preferred + %d DNS mirrors", got, maxMirrorFallbacks)
	}
	for _, h := range got[1:] {
		if !strings.HasSuffix(h, ".api.radio-browser.info") || h == preferredHost || h == "zz1.api.radio-browser.info" {
			t.Fatalf("hosts = %v, want only DNS-named project mirrors", got)
		}
	}
}

// DNS that answers with nothing usable (only the preferred server, or hosts
// outside the project) falls back to the listing.
func TestStationsListingWhenDNSNamesNoAlternate(t *testing.T) {
	for name, r := range map[string]fakeResolver{
		"unavailable":    dnsUnavailable,
		"preferred only": srvRecords("de1.api.radio-browser.info."),
		"foreign only":   srvRecords("mirror.example."),
		"empty":          srvRecords(),
	} {
		t.Run(name, func(t *testing.T) {
			f := installMirrorFixture(t, map[string]http.HandlerFunc{
				preferredHost:                status(http.StatusServiceUnavailable),
				discoveryHost:                jsonBody(`[{"name":"fi1.api.radio-browser.info"}]`),
				"fi1.api.radio-browser.info": jsonBody(stationsJSON),
			})
			installResolver(t, r)
			if _, err := Stations(StationQuery{Name: "jazz"}); err != nil {
				t.Fatalf("Stations: %v", err)
			}
			want := []string{preferredHost, discoveryHost, "fi1.api.radio-browser.info"}
			if got := f.requests(); strings.Join(got, ",") != strings.Join(want, ",") {
				t.Fatalf("hosts = %v, want %v", got, want)
			}
		})
	}
}

// A resolver that never answers is bounded like any request and leaves the
// listing to name the mirror.
func TestStationsHangingDNSIsBounded(t *testing.T) {
	f := installMirrorFixture(t, map[string]http.HandlerFunc{
		preferredHost:                status(http.StatusServiceUnavailable),
		discoveryHost:                jsonBody(`[{"name":"fi1.api.radio-browser.info"}]`),
		"fi1.api.radio-browser.info": jsonBody(stationsJSON),
	})
	installResolver(t, func(ctx context.Context, _, _, _ string) (string, []*net.SRV, error) {
		<-ctx.Done()
		return "", nil, ctx.Err()
	})
	old := catalogRequestTimeout
	catalogRequestTimeout = 100 * time.Millisecond
	t.Cleanup(func() { catalogRequestTimeout = old })

	if _, err := Stations(StationQuery{Name: "jazz"}); err != nil {
		t.Fatalf("Stations: %v", err)
	}
	if got := f.requests(); len(got) != 3 || got[1] != discoveryHost {
		t.Fatalf("hosts = %v, want the listing after the DNS timeout", got)
	}
}

// A tag listed under several spellings is one listener action: its lookups
// share one call budget instead of each spelling getting its own. The mirror
// answers each spelling in 60ms, so the four spellings (100ms on the hanging
// preferred server first, then 4×60ms) cannot fit in the 250ms budget.
func TestTagSpellingsShareOneBudget(t *testing.T) {
	slowMirror := func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(60 * time.Millisecond):
			jsonBody(stationsJSON)(w, r)
		case <-r.Context().Done():
		}
	}
	f := installMirrorFixture(t, map[string]http.HandlerFunc{
		preferredHost:                func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() },
		discoveryHost:                jsonBody(`[{"name":"fi1.api.radio-browser.info"}]`),
		"fi1.api.radio-browser.info": slowMirror,
	})
	installResolver(t, srvRecords("fi1.api.radio-browser.info."))
	oldReq, oldBudget := catalogRequestTimeout, catalogCallBudget
	catalogRequestTimeout, catalogCallBudget = 100*time.Millisecond, 250*time.Millisecond
	t.Cleanup(func() { catalogRequestTimeout, catalogCallBudget = oldReq, oldBudget })

	b := &tagBrowser{variants: map[string][]string{"jazz": {"jazz", "Jazz ", "JAZZ", "jazz music"}}}
	_, err := b.GenreTracks("jazz", SortVotes)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want the shared budget to run out", err)
	}
	preferred := 0
	for _, h := range f.requests() {
		if h == preferredHost {
			preferred++
		}
	}
	if preferred >= 4 {
		t.Fatalf("preferred server asked %d times; every spelling got its own budget", preferred)
	}
}

// Opening the Countries browser for the first time reads the country index
// and then the home country's regions. That is one listener action, so the
// two lookups share one call budget; the regions, a convenience, are dropped
// when the budget runs out rather than adding a second one.
func TestCountryBrowserLookupsShareOneBudget(t *testing.T) {
	installMirrorFixture(t, map[string]http.HandlerFunc{
		preferredHost: func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() },
		"fi1.api.radio-browser.info": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if strings.Contains(r.URL.Path, "/states/") {
				_, _ = w.Write([]byte(`[{"name":"Oslo","stationcount":11}]`))
				return
			}
			_, _ = w.Write([]byte(`[{"name":"Norway","iso_3166_1":"NO","stationcount":247}]`))
		},
	})
	installResolver(t, srvRecords("fi1.api.radio-browser.info."))
	oldReq, oldBudget := catalogRequestTimeout, catalogCallBudget
	catalogRequestTimeout, catalogCallBudget = 100*time.Millisecond, 180*time.Millisecond
	t.Cleanup(func() { catalogRequestTimeout, catalogCallBudget = oldReq, oldBudget })

	p := newPlaceProvider(t, "NO")
	genres, err := p.Genres()
	if err != nil {
		t.Fatalf("Genres: %v", err)
	}
	if len(genres) != 1 || genres[0].ID != "NO" {
		t.Fatalf("genres = %+v, want just the country: the regions lookup got a second budget", genres)
	}
}
