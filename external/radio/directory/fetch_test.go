package directory

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"testing"
	"time"
)

// exportServer stands in for the Radio Browser backup host. Its client
// sends requests for the canonical export URL to the test server, so the
// fetcher's own URL handling is what the test sees.
type exportServer struct {
	t       *testing.T
	handler http.HandlerFunc
	reqs    []*http.Request
	client  *http.Client
}

func newExportServer(t *testing.T, h http.HandlerFunc) *exportServer {
	es := &exportServer{t: t, handler: h}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		es.reqs = append(es.reqs, r.Clone(context.Background()))
		es.handler(w, r)
	}))
	t.Cleanup(srv.Close)
	target, _ := url.Parse(srv.URL)
	es.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != ExportURL && r.URL.Host != target.Host {
			t.Errorf("request for %s, want only the canonical export URL", r.URL)
		}
		r = r.Clone(r.Context())
		r.Header.Set("X-Requested-URL", r.URL.String())
		r.URL.Scheme, r.URL.Host = target.Scheme, target.Host
		return http.DefaultTransport.RoundTrip(r)
	})}
	return es
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func (es *exportServer) fetcher() *Fetcher {
	return &Fetcher{Client: es.client, Now: testOptions().Now, UserAgent: "ddtest/1.0"}
}

func TestFetchDownloadsCanonicalExportWithValidators(t *testing.T) {
	body := gz(t, stations(3))
	es := newExportServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"6b14c878-62cda3"`)
		w.Header().Set("Last-Modified", "Sun, 06 Dec 2026 02:29:12 GMT")
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Write(body)
	})
	dir := t.TempDir()
	d, err := es.fetcher().Fetch(context.Background(), Validators{}, dir)
	if err != nil {
		t.Fatalf("Fetch() error = %v", err)
	}
	defer d.Close()
	got, _ := io.ReadAll(d.Body)
	if d.NotModified || !bytes.Equal(got, body) {
		t.Fatalf("Fetch() = not modified %v, %d body bytes; want the %d-byte export", d.NotModified, len(got), len(body))
	}
	want := Source{URL: ExportURL, ETag: `"6b14c878-62cda3"`, LastModified: "Sun, 06 Dec 2026 02:29:12 GMT"}
	if d.Source != want {
		t.Errorf("Fetch() source = %+v, want %+v", d.Source, want)
	}
	r := es.reqs[0]
	if r.Header.Get("X-Requested-URL") != ExportURL || r.Method != http.MethodGet ||
		r.Header.Get("User-Agent") != "ddtest/1.0" || r.Header.Get("Accept-Encoding") != "identity" ||
		r.Header.Get("If-None-Match") != "" || r.Header.Get("If-Modified-Since") != "" {
		t.Errorf("request = %s %s %v", r.Method, r.Header.Get("X-Requested-URL"), r.Header)
	}
	d.Close()
	if left, _ := os.ReadDir(dir); len(left) != 0 {
		t.Errorf("Close() left %d files in the download folder", len(left))
	}
}

func TestFetchRevalidatesAndAcceptsBodylessNotModified(t *testing.T) {
	es := newExportServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"v1"`)
		w.WriteHeader(http.StatusNotModified)
	})
	d, err := es.fetcher().Fetch(context.Background(),
		Validators{ETag: `"v1"`, LastModified: "Sun, 06 Dec 2026 02:29:12 GMT"}, t.TempDir())
	if err != nil {
		t.Fatalf("Fetch() error = %v", err)
	}
	defer d.Close()
	if !d.NotModified || d.Body != nil {
		t.Errorf("Fetch() = %+v, want not modified without a body", d)
	}
	r := es.reqs[0]
	if r.Header.Get("If-None-Match") != `"v1"` || r.Header.Get("If-Modified-Since") != "Sun, 06 Dec 2026 02:29:12 GMT" {
		t.Errorf("conditional headers = %v", r.Header)
	}
}

func TestFetchFailures(t *testing.T) {
	now := testOptions().Now()
	body := gz(t, stations(3))
	tests := []struct {
		name      string
		handler   http.HandlerFunc
		max       int64
		retryAt   time.Time
		status    int
		wantFiles bool
	}{
		{name: "retry after seconds", status: 503, retryAt: now.Add(120 * time.Second),
			handler: status(503, "120")},
		{name: "retry after date", status: 429, retryAt: time.Date(2027, 1, 16, 8, 0, 0, 0, time.UTC),
			handler: status(429, "Sat, 16 Jan 2027 08:00:00 GMT")},
		{name: "retry after capped", status: 503, retryAt: now.Add(MaxRetryAfter),
			handler: status(503, "99999999")},
		{name: "retry after in the past ignored", status: 503, handler: status(503, "Sun, 06 Dec 2026 02:29:12 GMT")},
		{name: "retry after unparseable ignored", status: 503, handler: status(503, "soon")},
		{name: "not found", status: 404, handler: status(404, "")},
		{name: "redirect refused", status: 302, handler: func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://mirror.example/export.json.gz", http.StatusFound)
		}},
		{name: "declared length too large", max: 10, handler: func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Length", strconv.Itoa(len(body)))
			w.Write(body)
		}},
		{name: "streamed body too large", max: 10, handler: func(w http.ResponseWriter, r *http.Request) {
			w.(http.Flusher).Flush() // chunked: no declared length
			w.Write(body)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			es := newExportServer(t, tt.handler)
			f := es.fetcher()
			f.MaxBytes = tt.max
			dir := t.TempDir()
			_, err := f.Fetch(context.Background(), Validators{}, dir)
			if err == nil {
				t.Fatal("Fetch() succeeded")
			}
			var he *HTTPError
			switch {
			case tt.status != 0:
				if !errors.As(err, &he) || he.Status != tt.status || !he.RetryAt.Equal(tt.retryAt) {
					t.Errorf("Fetch() error = %v (%+v), want HTTP %d retry at %v", err, he, tt.status, tt.retryAt)
				}
			case !errors.Is(err, ErrTooLarge):
				t.Errorf("Fetch() error = %v, want ErrTooLarge", err)
			}
			if left, _ := os.ReadDir(dir); len(left) != 0 {
				t.Errorf("failed Fetch() left %d files", len(left))
			}
		})
	}
}

func status(code int, retryAfter string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if retryAfter != "" {
			w.Header().Set("Retry-After", retryAfter)
		}
		w.WriteHeader(code)
	}
}

func TestRefreshAppliesEachOutcome(t *testing.T) {
	ctx := context.Background()
	s, _ := openTemp(t, testOptions())
	var respond http.HandlerFunc
	es := newExportServer(t, func(w http.ResponseWriter, r *http.Request) { respond(w, r) })
	f := es.fetcher()

	// A first download imports, storing its validators.
	respond = func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"v1"`)
		w.Write(gz(t, stations(4)))
	}
	out, err := Refresh(ctx, s, f, t.TempDir(), false)
	if err != nil || out.NotModified || out.Result.Stations != 4 {
		t.Fatalf("Refresh(new export) = %+v, %v", out, err)
	}

	// Revalidation with those validators: 304 updates only the check time.
	respond = func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") != `"v1"` {
			t.Errorf("revalidation If-None-Match = %q", r.Header.Get("If-None-Match"))
		}
		w.WriteHeader(http.StatusNotModified)
	}
	if out, err = Refresh(ctx, s, f, t.TempDir(), false); err != nil || !out.NotModified {
		t.Fatalf("Refresh(not modified) = %+v, %v", out, err)
	}

	// A server failure keeps the generation and records when to retry.
	respond = status(503, "3600")
	if _, err = Refresh(ctx, s, f, t.TempDir(), false); err == nil {
		t.Fatal("Refresh(503) succeeded")
	}
	st, _ := s.Status(ctx)
	if st.Generation != 1 || st.Failure == "" || !st.RetryAt.Equal(testOptions().Now().Add(time.Hour)) {
		t.Errorf("Status() after 503 = %+v", st)
	}

	// A rejected download keeps the generation too.
	respond = func(w http.ResponseWriter, r *http.Request) { w.Write(gz(t, stations(1))) }
	if _, err = Refresh(ctx, s, f, t.TempDir(), false); !errors.Is(err, ErrRejected) {
		t.Fatalf("Refresh(tiny export) error = %v, want ErrRejected", err)
	}
	if p := query(t, s, Query{}); len(p.Stations) != 4 || p.Generation != 1 {
		t.Errorf("after rejected refresh: %d stations, generation %d", len(p.Stations), p.Generation)
	}
}
