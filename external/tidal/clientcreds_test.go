package tidal

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/playlist"
)

// Every value below is synthetic. No test here may print a real client
// credential, so failures report counts and synthetic markers only.

// offlineTransport replaces http.DefaultTransport for one test so no request
// can leave the host. It records each attempt and answers /sessions with a
// canned session (the only call an authenticated cache makes); every other
// request fails.
type offlineTransport struct {
	mu       sync.Mutex
	attempts []string
}

func (o *offlineTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	o.mu.Lock()
	o.attempts = append(o.attempts, r.URL.Path)
	o.mu.Unlock()
	if strings.HasSuffix(r.URL.Path, "/sessions") {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"application/json"}},
			Body:       io.NopCloser(strings.NewReader(`{"sessionId":"s","countryCode":"NO","userId":7}`)),
			Request:    r,
		}, nil
	}
	return nil, errors.New("offline test transport: request refused")
}

func (o *offlineTransport) count() int {
	o.mu.Lock()
	defer o.mu.Unlock()
	return len(o.attempts)
}

// offline isolates the config dir and the network for one test.
func offline(t *testing.T) *offlineTransport {
	t.Helper()
	t.Setenv("DDSONIC_CONFIG_DIR", t.TempDir())
	o := &offlineTransport{}
	prev := http.DefaultTransport
	http.DefaultTransport = o
	t.Cleanup(func() { http.DefaultTransport = prev })
	return o
}

// writeCache stores an authenticated cache minted by the given client.
func writeCache(t *testing.T, clientID, clientSecret string) {
	t.Helper()
	path, err := CredsPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(storedCreds{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		AccessToken:  "synthetic-access",
		RefreshToken: "synthetic-refresh",
		TokenType:    "Bearer",
		ExpiresAt:    time.Now().Add(time.Hour),
		UserID:       "7",
		CountryCode:  "NO",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAuthenticateWithoutClientIDFailsBeforeNetwork(t *testing.T) {
	for _, secret := range []string{"", "synthetic-secret-only"} {
		net := offline(t)
		p := New("lossless", "", secret)
		err := p.Authenticate()
		if !errors.Is(err, ErrNoClientID) {
			t.Errorf("secret set=%v: Authenticate error is not ErrNoClientID", secret != "")
		}
		if n := net.count(); n != 0 {
			t.Errorf("secret set=%v: network attempts = %d, want 0", secret != "", n)
		}
	}
}

func TestCachedSignInWithoutClientIDIsNotUsed(t *testing.T) {
	net := offline(t)
	writeCache(t, "synthetic-inherited-id", "synthetic-inherited-secret")
	p := New("lossless", "", "")
	if _, err := p.ensureClient(); !errors.Is(err, playlist.ErrNeedsAuth) {
		t.Errorf("ensureClient error is not ErrNeedsAuth")
	}
	if n := net.count(); n != 0 {
		t.Errorf("network attempts = %d, want 0", n)
	}
}

func TestCachedSignInFromAnotherClientIsNotUsed(t *testing.T) {
	net := offline(t)
	writeCache(t, "synthetic-inherited-id", "synthetic-inherited-secret")
	p := New("lossless", "synthetic-configured-id", "synthetic-configured-secret")
	if _, err := p.ensureClient(); !errors.Is(err, playlist.ErrNeedsAuth) {
		t.Errorf("ensureClient error is not ErrNeedsAuth")
	}
	if n := net.count(); n != 0 {
		t.Errorf("network attempts = %d, want 0", n)
	}
}

func TestCachedSignInFromConfiguredClientIsUsed(t *testing.T) {
	for _, tc := range []struct{ name, id, secret, cachedSecret string }{
		{"id and secret", "synthetic-configured-id", "synthetic-configured-secret", "synthetic-configured-secret"},
		// ID-only configuration uses the ID as the secret (python-tidal
		// convention), so caches it minted keep working.
		{"id only", "synthetic-solo-id", "", "synthetic-solo-id"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			net := offline(t)
			writeCache(t, tc.id, tc.cachedSecret)
			p := New("lossless", tc.id, tc.secret)
			c, err := p.ensureClient()
			if err != nil {
				t.Fatalf("ensureClient failed with the configured client's cache")
			}
			if c.clientID != tc.id {
				t.Errorf("client is not the configured client")
			}
			if n := net.count(); n != 1 {
				t.Errorf("network attempts = %d, want 1 (session check only)", n)
			}
		})
	}
}

func TestProbeWithoutClientIDFailsBeforeNetwork(t *testing.T) {
	for _, cached := range []bool{false, true} {
		net := offline(t)
		if cached {
			writeCache(t, "synthetic-inherited-id", "synthetic-inherited-secret")
		}
		var out bytes.Buffer
		err := Probe(context.Background(), &out, "query", "", "")
		if !errors.Is(err, ErrNoClientID) {
			t.Errorf("cached=%v: Probe error is not ErrNoClientID", cached)
		}
		if n := net.count(); n != 0 {
			t.Errorf("cached=%v: network attempts = %d, want 0", cached, n)
		}
		if out.Len() != 0 {
			t.Errorf("cached=%v: Probe wrote %d bytes, want none", cached, out.Len())
		}
	}
}
