package radio

// ddsonic: Radio Browser requests start on the preferred server and, on a
// transient failure, fall back to a bounded number of mirrors discovered
// through the directory's documented /json/servers listing.

import (
	"context"
	"errors"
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
	return f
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
