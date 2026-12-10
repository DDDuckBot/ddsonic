package artwork

// ddsonic: the identified radio artwork sources (owner direction on #38:
// broadcaster-named current-track art, a confirmed album's Cover Art
// Archive front and its redirects, a directory station's favicon) are
// fetched from any public host, without a per-host list, through the same
// Guard: every request and redirect checked, every dial to a validated
// public address, no https→http, no credentials, refused through a proxy.
// Every fixture is synthetic: names resolve through fakeNet, dials reach a
// loopback server only.

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// anyHostGuard is the identified sources' guard over f.
func anyHostGuard(f *fakeNet) *Guard {
	return &Guard{Allow: AnyHost, Resolver: f, Dial: f.Dial, Proxy: func(*url.URL) (*url.URL, error) { return nil, nil }}
}

// Any public host is fetched, and a redirect to another public host is
// followed, without either being named in advance; a redirect to a
// non-public address, an address literal, credentials or another scheme is
// still refused, dialing nothing for it.
func TestAnyHostFollowsPublicRedirects(t *testing.T) {
	img := pngBytes(t, 6, 6)
	for _, tt := range []struct {
		name, to string
		ok       bool
	}{
		{"another public host", "http://cdn.example:PORT/img", true},
		{"a third public host", "http://elsewhere.example:PORT/img", true},
		{"private address", "http://inside.example:PORT/img", false},
		{"loopback literal", "http://127.0.0.1:PORT/img", false},
		{"cloud metadata", "http://169.254.169.254/latest", false},
		{"unresolvable", "http://nowhere.example:PORT/img", false},
		{"credentials", "http://u:p@cdn.example:PORT/img", false},
		{"other scheme", "ftp://cdn.example/img", false},
	} {
		var port string
		srv, port := imageServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/img" {
				w.Write(img)
				return
			}
			http.Redirect(w, r, strings.ReplaceAll(tt.to, "PORT", port), http.StatusFound)
		}))
		route := srv.Listener.Addr().String()
		f := &fakeNet{
			hosts: map[string][]string{
				"station.example": {publicIP}, "cdn.example": {"11.22.33.45"},
				"elsewhere.example": {"2001:4860::7"}, "inside.example": {"10.1.2.3"},
			},
			routes: map[string]string{
				net.JoinHostPort(publicIP, port):       route,
				net.JoinHostPort("11.22.33.45", port):  route,
				net.JoinHostPort("2001:4860::7", port): route,
				net.JoinHostPort("10.1.2.3", port):     route,
			},
		}
		l := &Loader{Guard: anyHostGuard(f)}
		ref := GuardedURLRef("http://station.example:" + port + "/now.png")
		_, err := l.Load(context.Background(), ref)
		if tt.ok {
			if err != nil {
				t.Errorf("%s: err = %v", tt.name, err)
			}
			continue
		}
		if err == nil {
			t.Errorf("%s: loaded, want refused", tt.name)
		}
		for _, d := range f.dials()[1:] {
			if h, _, _ := net.SplitHostPort(d); !PublicAddr(net.ParseIP(h)) {
				t.Errorf("%s: dialed non-public %s", tt.name, d)
			}
		}
	}
}

// AnyHost approves every host name, and nothing else is loosened: a
// non-public resolution, credentials, another scheme, an https→http
// redirect and a proxy are refused as for a listed host.
func TestAnyHostKeepsTheGuard(t *testing.T) {
	if !AnyHost("art.example") || AnyHost("") {
		t.Fatalf("AnyHost: any name, never the empty host")
	}
	f := &fakeNet{hosts: map[string][]string{"art.example": {"192.168.0.9"}}}
	l := &Loader{Guard: anyHostGuard(f)}
	if _, err := l.Load(context.Background(), GuardedURLRef("http://art.example/a.png")); !errors.Is(err, ErrRefused) {
		t.Errorf("private resolution: %v, want ErrRefused", err)
	}
	for _, u := range []string{"http://u:p@art.example/a.png", "ftp://art.example/a.png"} {
		if err := anyHostGuard(f).Permits(u); !errors.Is(err, ErrRefused) {
			t.Errorf("%s: %v, want ErrRefused", u, err)
		}
	}
	proxied := anyHostGuard(f)
	proxied.Proxy = func(*url.URL) (*url.URL, error) { return url.Parse("http://proxy.example:3128") }
	if err := proxied.Permits("https://art.example/a.png"); !errors.Is(err, ErrRefused) {
		t.Errorf("through a proxy: %v, want ErrRefused", err)
	}
	if len(f.dials()) != 0 {
		t.Errorf("dialed %v", f.dials())
	}
	for _, tt := range redirectChains {
		rs := requestsOf(t, tt.chain)
		err := checkGuardRedirect(rs[len(rs)-1], rs[:len(rs)-1])
		if tt.ok && err != nil || !tt.ok && !errors.Is(err, ErrRefused) {
			t.Errorf("redirect %s: %v, want allowed %v", tt.name, err, tt.ok)
		}
	}
}

func mustRequest(t *testing.T, u string) *http.Request {
	t.Helper()
	r, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// GuardedURLRef locates an http(s) image only a Guard may fetch, under a key
// of its own; anything else is the zero Ref.
func TestGuardedURLRef(t *testing.T) {
	r := GuardedURLRef(" https://art.example/a.png ")
	if !r.Guarded || r.URL != "https://art.example/a.png" || r.Key == "" || r.Key == r.URL {
		t.Errorf("GuardedURLRef = %+v", r)
	}
	if r.Key != GuardedURLRef("https://art.example/a.png").Key {
		t.Errorf("the same image has two keys")
	}
	for _, u := range []string{"", "file:///etc/passwd", "data:image/png;base64,AA==", "ftp://art.example/a", "art.example/a.png", "https://u:p@art.example/a.png", "https:///a.png"} {
		if r := GuardedURLRef(u); !r.IsZero() {
			t.Errorf("GuardedURLRef(%q) = %+v, want zero", u, r)
		}
	}
}

// A loader without a Guard never fetches a guarded Ref, from the network or
// its cache; with one, the Guard fetches it.
func TestGuardedRefNeedsAGuard(t *testing.T) {
	var hits int
	srv, _ := imageServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Write(pngBytes(t, 4, 4))
	}))
	l := &Loader{Dir: t.TempDir(), Client: srv.Client()}
	ref := GuardedURLRef(srv.URL + "/a.png")
	if _, err := l.Load(context.Background(), ref); !errors.Is(err, ErrRefused) {
		t.Errorf("no guard: %v, want ErrRefused", err)
	}
	if hits != 0 {
		t.Errorf("fetched %d times without a guard", hits)
	}
}

// An image that is fetched but is not one ddsonic can show (not PNG, JPEG
// or GIF, damaged, or over a decode limit) is ErrUndecodable: discarded,
// and not one to retry.
func TestUndecodableIsMarked(t *testing.T) {
	for name, data := range map[string][]byte{
		"not an image": []byte("<html>favicon</html>"),
		"ico":          {0, 0, 1, 0, 1, 0, 16, 16, 0, 0, 1, 0, 32, 0},
		"damaged png":  pngBytes(t, 16, 16)[:40],
		"too wide":     pngBytes(t, maxPixels+1, 1),
	} {
		if _, err := Decode(data); !errors.Is(err, ErrUndecodable) {
			t.Errorf("%s: %v, want ErrUndecodable", name, err)
		}
	}
}
