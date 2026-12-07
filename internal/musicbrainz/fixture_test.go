package musicbrainz

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// fakeService stands in for the MusicBrainz web service and the Cover Art
// Archive: every test talks to a local httptest server, never a public host.
type fakeService struct {
	t      *testing.T
	srv    *httptest.Server
	mu     sync.Mutex
	routes map[string]route // keyed by URL path
	hits   []hit
}

type route struct {
	status  int
	file    string // testdata fixture served as the body
	body    []byte // used when file is empty
	ctype   string
	headers map[string]string
	delay   time.Duration
}

type hit struct {
	path      string
	query     string
	userAgent string
	at        time.Time
}

func newFakeService(t *testing.T) *fakeService {
	t.Helper()
	f := &fakeService{t: t, routes: map[string]route{}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeService) route(path string, r route) { f.mu.Lock(); f.routes[path] = r; f.mu.Unlock() }

func (f *fakeService) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	f.hits = append(f.hits, hit{r.URL.Path, r.URL.RawQuery, r.UserAgent(), time.Now()})
	rt, ok := f.routes[r.URL.Path]
	f.mu.Unlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	if rt.delay > 0 {
		select {
		case <-time.After(rt.delay):
		case <-r.Context().Done():
			return
		}
	}
	body := rt.body
	if rt.file != "" {
		b, err := os.ReadFile(filepath.Join("testdata", rt.file))
		if err != nil {
			f.t.Errorf("fixture %s: %v", rt.file, err)
		}
		body = b
	}
	ctype := rt.ctype
	if ctype == "" {
		ctype = "application/json"
	}
	w.Header().Set("Content-Type", ctype)
	for k, v := range rt.headers {
		w.Header().Set(k, v)
	}
	status := rt.status
	if status == 0 {
		status = http.StatusOK
	}
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func (f *fakeService) requests() []hit {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]hit(nil), f.hits...)
}

// newTestClient points a Client at the fake service with a tiny rate interval.
func newTestClient(t *testing.T, f *fakeService, mod func(*Config)) *Client {
	t.Helper()
	cfg := Config{
		BaseURL:         f.srv.URL + "/ws/2",
		CoverArtBaseURL: f.srv.URL + "/caa",
		UserAgent:       "ddsonic-test/0 (https://example.invalid/ddsonic)",
		Gate:            NewGate(time.Millisecond),
		CoverArtGate:    NewGate(time.Millisecond),
	}
	if mod != nil {
		mod(&cfg)
	}
	c, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return c
}

const (
	recordingID = "11111111-1111-4111-8111-111111111111"
	releaseID   = "22222222-2222-4222-8222-222222222222"
)
