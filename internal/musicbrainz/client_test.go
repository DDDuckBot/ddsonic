package musicbrainz

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/internal/appmeta"
)

func TestServiceFailuresAreErrorsAndResolveNothing(t *testing.T) {
	cases := []struct {
		name string
		r    route
		mod  func(*Config)
		want func(error) bool
	}{
		{"server error", route{status: 500, body: []byte("{}")}, nil,
			func(err error) bool { return err != nil && strings.Contains(err.Error(), "500") }},
		{"malformed reply", route{body: []byte("{not json")}, nil,
			func(err error) bool { return err != nil && strings.Contains(err.Error(), "decode") }},
		{"oversized reply", route{file: "release-known.json"}, func(c *Config) { c.MaxResponseBytes = 64 },
			func(err error) bool { return errors.Is(err, ErrResponseTooLarge) }},
		{"slow reply", route{file: "release-known.json", delay: 2 * time.Second}, func(c *Config) { c.RequestTimeout = 50 * time.Millisecond },
			func(err error) bool { return errors.Is(err, context.DeadlineExceeded) }},
		{"rate limited", route{status: 503, headers: map[string]string{"Retry-After": "1"}}, nil,
			func(err error) bool { return errors.Is(err, ErrRateLimited) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeService(t)
			f.route("/ws/2/release/"+releaseID, tc.r)
			res, err := newTestClient(t, f, tc.mod).Resolve(context.Background(), Query{ReleaseID: releaseID})
			if !tc.want(err) {
				t.Fatalf("err = %v", err)
			}
			if res.Match != MatchNone || res.Release != nil {
				t.Fatalf("got %v release=%v on failure", res.Match, res.Release)
			}
		})
	}
}

func TestRetryAfterHoldsBackLaterRequests(t *testing.T) {
	f := newFakeService(t)
	f.route("/ws/2/release/"+releaseID, route{status: 503, headers: map[string]string{"Retry-After": "2"}})
	c := newTestClient(t, f, nil)
	if _, err := c.Resolve(context.Background(), Query{ReleaseID: releaseID}); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("first: err = %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if _, err := c.Resolve(ctx, Query{ReleaseID: releaseID}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("second: err = %v, want it held back past its deadline", err)
	}
	if n := len(f.requests()); n != 1 {
		t.Fatalf("requests = %d, want 1", n)
	}
}

func TestCancelledContextSendsNothing(t *testing.T) {
	f := newFakeService(t)
	f.route("/ws/2/release/"+releaseID, route{file: "release-known.json"})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := newTestClient(t, f, nil).Resolve(ctx, Query{ReleaseID: releaseID}); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if n := len(f.requests()); n != 0 {
		t.Fatalf("requests = %d, want 0", n)
	}
}

func TestSharedGateSpacesRequestsAcrossClients(t *testing.T) {
	const interval = 80 * time.Millisecond
	f := newFakeService(t)
	f.route("/ws/2/release/"+releaseID, route{file: "release-known.json"})
	gate := NewGate(interval)
	a := newTestClient(t, f, func(c *Config) { c.Gate = gate })
	b := newTestClient(t, f, func(c *Config) { c.Gate = gate })
	done := make(chan error, 4)
	for _, c := range []*Client{a, b, a, b} {
		go func(c *Client) {
			_, err := c.Resolve(context.Background(), Query{ReleaseID: releaseID})
			done <- err
		}(c)
	}
	for range 4 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	reqs := f.requests()
	if len(reqs) != 4 {
		t.Fatalf("requests = %d", len(reqs))
	}
	if span := reqs[3].at.Sub(reqs[0].at); span < 3*interval-10*time.Millisecond {
		t.Fatalf("4 requests within %v, want at least ~%v", span, 3*interval)
	}
}

func TestNewRequiresExplicitServiceURLs(t *testing.T) {
	for _, cfg := range []Config{
		{},
		{BaseURL: "musicbrainz.example/ws/2"},
		{BaseURL: "ftp://service.example/ws/2"},
		{BaseURL: "http://service.example/ws/2", CoverArtBaseURL: "file:///tmp"},
	} {
		if _, err := New(cfg); err == nil {
			t.Fatalf("New(%+v) succeeded", cfg)
		}
	}
}

func TestDefaultIdentityIsDdsonic(t *testing.T) {
	f := newFakeService(t)
	f.route("/ws/2/release/"+releaseID, route{file: "release-known.json"})
	c := newTestClient(t, f, func(c *Config) { c.UserAgent = "" })
	if _, err := c.Resolve(context.Background(), Query{ReleaseID: releaseID}); err != nil {
		t.Fatal(err)
	}
	if got := f.requests()[0].userAgent; got != appmeta.UserAgent() {
		t.Fatalf("User-Agent = %q, want %q", got, appmeta.UserAgent())
	}
}

// A redirect to plain http is refused once any hop of the chain was https,
// the Cover Art Archive's chain included (#38).
func TestCheckRedirectRefusesDowngradeAfterAnyHTTPSHop(t *testing.T) {
	for _, tt := range []struct {
		chain []string // the chain so far, then the next hop
		ok    bool
	}{
		{[]string{"https://a.example/x", "https://b.example/y"}, true},
		{[]string{"https://a.example/x", "http://b.example/y"}, false},
		{[]string{"http://a.example/x", "https://b.example/y"}, true},
		{[]string{"http://a.example/x", "https://b.example/y", "http://c.example/z"}, false},
		{[]string{"http://a.example/x", "http://b.example/y", "https://c.example/z", "http://d.example/w"}, false},
	} {
		var rs []*http.Request
		for _, u := range tt.chain {
			r, err := http.NewRequest(http.MethodGet, u, nil)
			if err != nil {
				t.Fatal(err)
			}
			rs = append(rs, r)
		}
		err := checkRedirect(rs[len(rs)-1], rs[:len(rs)-1])
		if tt.ok && err != nil || !tt.ok && !errors.Is(err, ErrRedirectRefused) {
			t.Errorf("%v: %v, want allowed %v", tt.chain, err, tt.ok)
		}
	}
}
