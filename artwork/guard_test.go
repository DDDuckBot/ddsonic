package artwork

// ddsonic: the guarded remote fetch for artwork from approved image sources
// (#38, Cover Duck §12). Every network fixture here is synthetic: names
// resolve through fakeNet, never DNS, and a dial reaches only a loopback
// test server fakeNet routes a validated public address to. Nothing leaves
// the host.

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeNet is a synthetic resolver and dialer. hosts maps a name to its
// addresses; routes maps "ip:port" to the loopback server that stands in
// for it. It records every address dialed, so a test can show that a
// refused fetch dialed nothing.
type fakeNet struct {
	mu     sync.Mutex
	hosts  map[string][]string
	routes map[string]string
	dialed []string
}

func (f *fakeNet) LookupIPAddr(_ context.Context, host string) ([]net.IPAddr, error) {
	ips, ok := f.hosts[host]
	if !ok {
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}
	var out []net.IPAddr
	for _, ip := range ips {
		out = append(out, net.IPAddr{IP: net.ParseIP(ip)})
	}
	return out, nil
}

func (f *fakeNet) Dial(ctx context.Context, network, addr string) (net.Conn, error) {
	f.mu.Lock()
	f.dialed = append(f.dialed, addr)
	f.mu.Unlock()
	to, ok := f.routes[addr]
	if !ok {
		return nil, errors.New("fakeNet: unrouted " + addr)
	}
	return (&net.Dialer{}).DialContext(ctx, network, to)
}

func (f *fakeNet) dials() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.dialed...)
}

// A synthetic public address: fakeNet routes it to a loopback server, so
// nothing is ever sent to it.
const publicIP = "11.22.33.44"

// imageServer starts a loopback server for h and returns it with its port,
// for a fakeNet route from publicIP (or another synthetic address) to it.
func imageServer(t *testing.T, h http.Handler) (*httptest.Server, string) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	_, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	return srv, port
}

func guarded(f *fakeNet, allow ...string) *Guard {
	return &Guard{
		Allow:    func(host string) bool { return slices.Contains(allow, host) },
		Resolver: f,
		Dial:     f.Dial,
		Proxy:    func(*url.URL) (*url.URL, error) { return nil, nil },
	}
}

// An approved host resolving to a public address loads; the dial goes to
// the validated address, never to the name.
func TestGuardLoadsApprovedPublicHost(t *testing.T) {
	body := pngBytes(t, 30, 30)
	var port string
	srv, port := imageServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "art.example:"+port {
			t.Errorf("Host = %q, want the name", r.Host)
		}
		w.Write(body)
	}))
	f := &fakeNet{
		hosts:  map[string][]string{"art.example": {publicIP}},
		routes: map[string]string{net.JoinHostPort(publicIP, port): srv.Listener.Addr().String()},
	}
	l := &Loader{Guard: guarded(f, "art.example")}
	u := "http://art.example:" + port + "/cover"
	img, err := l.Load(context.Background(), Ref{Key: u, URL: u})
	if err != nil || img.Bounds().Dx() != 30 {
		t.Fatalf("Load = %v, %v", img, err)
	}
	if got := f.dials(); len(got) != 1 || got[0] != net.JoinHostPort(publicIP, port) {
		t.Errorf("dialed %v, want only %s:%s", got, publicIP, port)
	}
}

// An approved host that resolves, wholly or in part, to an address that is
// not public is refused before any dial.
func TestGuardRefusesNonPublicResolution(t *testing.T) {
	for _, ips := range [][]string{
		{"10.0.0.5"},
		{"127.0.0.1"},
		{"169.254.169.254"},
		{"::1"},
		{"fd00::1"},
		{"::ffff:192.168.1.1"},
		{publicIP, "192.168.1.1"}, // one private answer refuses the name
	} {
		f := &fakeNet{hosts: map[string][]string{"art.example": ips}}
		l := &Loader{Guard: guarded(f, "art.example")}
		u := "http://art.example/cover"
		_, err := l.Load(context.Background(), Ref{Key: u, URL: u})
		if !errors.Is(err, ErrRefused) {
			t.Errorf("%v: err = %v, want ErrRefused", ips, err)
		}
		if d := f.dials(); len(d) != 0 {
			t.Errorf("%v: dialed %v", ips, d)
		}
	}
}

// A URL is refused before anything is resolved, dialed or read from the
// cache when its scheme is not http(s), it carries credentials, or its host
// is not approved.
func TestGuardRefusesURL(t *testing.T) {
	for _, u := range []string{
		"ftp://art.example/cover",
		"gopher://art.example/cover",
		"file:///etc/passwd",
		"//art.example/cover",
		"http://user:secret@art.example/cover",
		"https://user@art.example/cover",
		"http://other.example/cover",
		"http://art.example.other.example/cover",
		"http://" + publicIP + "/cover", // an address is not an approved name
		"http://[::1]/cover",
		"http:///cover",
	} {
		dir := t.TempDir()
		f := &fakeNet{hosts: map[string][]string{"art.example": {publicIP}, "other.example": {publicIP}}}
		l := &Loader{Dir: dir, Guard: guarded(f, "art.example")}
		// A cached copy, from before, is not served for a refused URL.
		if err := os.WriteFile(l.cachePath(u), pngBytes(t, 5, 5), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := l.Load(context.Background(), Ref{Key: u, URL: u})
		if !errors.Is(err, ErrRefused) {
			t.Errorf("%s: err = %v, want ErrRefused", u, err)
		}
		if d := f.dials(); len(d) != 0 {
			t.Errorf("%s: dialed %v", u, d)
		}
	}
}

// The approved host matches case-insensitively, as hosts do, and Allow sees
// it lowercase.
func TestGuardHostCase(t *testing.T) {
	srv, port := imageServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(pngBytes(t, 4, 4)) }))
	f := &fakeNet{
		hosts:  map[string][]string{"art.example": {publicIP}},
		routes: map[string]string{net.JoinHostPort(publicIP, port): srv.Listener.Addr().String()},
	}
	l := &Loader{Guard: guarded(f, "art.example")}
	u := "http://ART.Example:" + port + "/cover"
	if _, err := l.Load(context.Background(), Ref{Key: u, URL: u}); err != nil {
		t.Fatalf("Load = %v", err)
	}
}

// A nil Allow approves nothing.
func TestGuardDeniesByDefault(t *testing.T) {
	f := &fakeNet{hosts: map[string][]string{"art.example": {publicIP}}}
	l := &Loader{Guard: &Guard{Resolver: f, Dial: f.Dial, Proxy: func(*url.URL) (*url.URL, error) { return nil, nil }}}
	u := "http://art.example/cover"
	if _, err := l.Load(context.Background(), Ref{Key: u, URL: u}); !errors.Is(err, ErrRefused) {
		t.Errorf("err = %v, want ErrRefused", err)
	}
	if d := f.dials(); len(d) != 0 {
		t.Errorf("dialed %v", d)
	}
}

// Every redirect is checked as the first request is: to an unapproved
// host, a non-public address, a non-http(s) scheme or a credentialed URL it
// is refused, and nothing is dialed for it.
func TestGuardChecksRedirects(t *testing.T) {
	img := pngBytes(t, 6, 6)
	for _, tt := range []struct {
		name, to string
		ok       bool
	}{
		{"approved public host", "http://cdn.example:PORT/img", true},
		{"unapproved host", "http://other.example:PORT/img", false},
		{"approved host, private address", "http://inside.example:PORT/img", false},
		{"address literal", "http://127.0.0.1:PORT/img", false},
		{"cloud metadata", "http://169.254.169.254/latest", false},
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
				"art.example": {publicIP}, "cdn.example": {"11.22.33.45"},
				"other.example": {"11.22.33.46"}, "inside.example": {"10.1.2.3"},
			},
			routes: map[string]string{
				net.JoinHostPort(publicIP, port):      route,
				net.JoinHostPort("11.22.33.45", port): route,
				net.JoinHostPort("11.22.33.46", port): route,
				net.JoinHostPort("10.1.2.3", port):    route,
			},
		}
		l := &Loader{Guard: guarded(f, "art.example", "cdn.example", "inside.example")}
		u := "http://art.example:" + port + "/cover"
		_, err := l.Load(context.Background(), Ref{Key: u, URL: u})
		if tt.ok {
			if err != nil {
				t.Errorf("%s: err = %v", tt.name, err)
			}
			continue
		}
		if !errors.Is(err, ErrRefused) {
			t.Errorf("%s: err = %v, want ErrRefused", tt.name, err)
		}
		if d := f.dials(); len(d) != 1 {
			t.Errorf("%s: dialed %v, want only the first host", tt.name, d)
		}
	}
}

// A redirect chain is bounded.
func TestGuardBoundsRedirects(t *testing.T) {
	var port string
	srv, port := imageServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://art.example:"+port+r.URL.Path+"x", http.StatusFound)
	}))
	f := &fakeNet{
		hosts:  map[string][]string{"art.example": {publicIP}},
		routes: map[string]string{net.JoinHostPort(publicIP, port): srv.Listener.Addr().String()},
	}
	l := &Loader{Guard: guarded(f, "art.example")}
	u := "http://art.example:" + port + "/c"
	if _, err := l.Load(context.Background(), Ref{Key: u, URL: u}); !errors.Is(err, ErrRefused) {
		t.Errorf("err = %v, want ErrRefused", err)
	}
}

// Over TLS, the certificate is checked against the approved name, though
// the connection goes to a validated address; a redirect from https to
// http is refused.
func TestGuardTLS(t *testing.T) {
	img := pngBytes(t, 7, 7)
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/down" {
			http.Redirect(w, r, "http://example.com/img", http.StatusFound)
			return
		}
		w.Write(img)
	}))
	defer srv.Close()
	_, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	f := &fakeNet{
		// httptest's certificate names example.com, not wrong.example.
		hosts: map[string][]string{"example.com": {publicIP}, "wrong.example": {publicIP}},
		routes: map[string]string{
			net.JoinHostPort(publicIP, port): srv.Listener.Addr().String(),
			net.JoinHostPort(publicIP, "80"): srv.Listener.Addr().String(),
		},
	}
	g := guarded(f, "example.com", "wrong.example")
	g.tlsConfig = srv.Client().Transport.(*http.Transport).TLSClientConfig
	l := &Loader{Guard: g}
	load := func(u string) error {
		_, err := l.Load(context.Background(), Ref{Key: u, URL: u})
		return err
	}
	if err := load("https://example.com:" + port + "/img"); err != nil {
		t.Errorf("valid certificate: %v", err)
	}
	if err := load("https://wrong.example:" + port + "/img"); err == nil {
		t.Error("certificate for another name accepted")
	}
	if err := load("https://example.com:" + port + "/down"); !errors.Is(err, ErrRefused) {
		t.Errorf("https to http: err = %v, want ErrRefused", err)
	}
}

// When a proxy applies to a request, the first or a redirect, the fetch is
// refused: through the proxy, the proxy would resolve the name and the
// address check would not apply; around it, the fetch would leave by a way
// the user did not configure. Nothing is dialed for that request.
func TestGuardRefusesProxiedFetch(t *testing.T) {
	var port string
	srv, port := imageServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://cdn.example:"+port+"/img", http.StatusFound)
	}))
	f := &fakeNet{
		hosts:  map[string][]string{"art.example": {publicIP}, "cdn.example": {publicIP}},
		routes: map[string]string{net.JoinHostPort(publicIP, port): srv.Listener.Addr().String()},
	}
	for _, tt := range []struct {
		name  string
		proxy func(*url.URL) (*url.URL, error)
		dials int
	}{
		{"proxy for the first request", func(*url.URL) (*url.URL, error) { return url.Parse("http://proxy.example:8080") }, 0},
		{"socks5 proxy", func(*url.URL) (*url.URL, error) { return url.Parse("socks5h://proxy.example:1080") }, 0},
		{"proxy configuration in error", func(*url.URL) (*url.URL, error) { return nil, errors.New("bad proxy") }, 0},
		{"proxy for the redirect", func(u *url.URL) (*url.URL, error) {
			if u.Hostname() == "cdn.example" {
				return url.Parse("http://proxy.example:8080")
			}
			return nil, nil
		}, 1},
	} {
		f.dialed = nil
		g := guarded(f, "art.example", "cdn.example")
		g.Proxy = tt.proxy
		l := &Loader{Guard: g}
		u := "http://art.example:" + port + "/cover"
		if _, err := l.Load(context.Background(), Ref{Key: u, URL: u}); !errors.Is(err, ErrRefused) {
			t.Errorf("%s: err = %v, want ErrRefused", tt.name, err)
		}
		if d := f.dials(); len(d) != tt.dials {
			t.Errorf("%s: dialed %v, want %d", tt.name, d, tt.dials)
		}
	}
}

// Without a Proxy of its own, the guard takes the environment's, as the
// rest of ddsonic does: HTTP(S)_PROXY, ALL_PROXY and NO_PROXY.
func TestGuardEnvironmentProxy(t *testing.T) {
	for _, tt := range []struct {
		env     map[string]string
		refused bool
	}{
		{map[string]string{"HTTP_PROXY": "http://proxy.example:8080"}, true},
		{map[string]string{"ALL_PROXY": "socks5h://proxy.example:1080"}, true},
		{map[string]string{"HTTP_PROXY": "http://proxy.example:8080", "NO_PROXY": "art.example"}, false},
		{map[string]string{"HTTPS_PROXY": "http://proxy.example:8080"}, false}, // not for http
	} {
		for _, k := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "all_proxy", "no_proxy", "REQUEST_METHOD"} {
			t.Setenv(k, tt.env[k])
		}
		srv, port := imageServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write(pngBytes(t, 3, 3)) }))
		f := &fakeNet{
			hosts:  map[string][]string{"art.example": {publicIP}},
			routes: map[string]string{net.JoinHostPort(publicIP, port): srv.Listener.Addr().String()},
		}
		g := guarded(f, "art.example")
		g.Proxy = nil
		l := &Loader{Guard: g}
		u := "http://art.example:" + port + "/cover"
		_, err := l.Load(context.Background(), Ref{Key: u, URL: u})
		if got := errors.Is(err, ErrRefused); got != tt.refused {
			t.Errorf("%v: err = %v, refused = %v, want %v", tt.env, err, got, tt.refused)
		}
	}
}

// Only public unicast addresses are public: none reserved for a private,
// local, shared, documentation or special purpose, nor one that carries
// such an address inside it.
func TestPublicAddr(t *testing.T) {
	for ip, want := range map[string]bool{
		"11.22.33.44":        true,
		"8.8.4.4":            true,
		"2600:1f18::1":       true,
		"0.0.0.0":            false,
		"0.1.2.3":            false, // this network
		"10.1.2.3":           false,
		"100.64.0.1":         false, // shared (CGNAT)
		"127.0.0.1":          false,
		"169.254.169.254":    false,
		"172.16.0.1":         false,
		"192.0.0.8":          false, // IETF protocol assignments
		"192.0.2.1":          false, // documentation
		"192.88.99.1":        false, // 6to4 relay anycast
		"192.168.0.1":        false,
		"198.18.0.1":         false, // benchmarking
		"198.51.100.1":       false,
		"203.0.113.1":        false,
		"224.0.0.1":          false,
		"240.0.0.1":          false, // reserved
		"255.255.255.255":    false,
		"::":                 false,
		"::1":                false,
		"::ffff:10.0.0.1":    false, // IPv4-mapped
		"::ffff:11.22.33.44": true,
		"::10.0.0.1":         false, // IPv4-compatible, deprecated
		"64:ff9b::a00:1":     false, // NAT64 of 10.0.0.1
		"64:ff9b::b16:212c":  true,  // NAT64 of 11.22.33.44
		"64:ff9b:1::1":       false, // local-use NAT64
		"100::1":             false, // discard-only
		"2001::1":            false, // Teredo
		"2001:db8::1":        false, // documentation
		"2002:a00:1::1":      false, // 6to4 of 10.0.0.1
		"2002:b16:212c::1":   true,  // 6to4 of 11.22.33.44
		"fc00::1":            false,
		"fe80::1":            false,
		"fec0::1":            false, // site-local, deprecated
		"ff02::1":            false,
		"3fff::1":            false, // documentation (RFC 9637)
		"5f00::1":            false, // SRv6 SIDs
	} {
		if got := PublicAddr(net.ParseIP(ip)); got != want {
			t.Errorf("PublicAddr(%s) = %v, want %v", ip, got, want)
		}
	}
	if PublicAddr(nil) {
		t.Error("PublicAddr(nil) = true")
	}
}

// A guarded fetch keeps the loader's limits: at most maxBytes, an image
// that decodes, at most maxPixels a side; an image it fetched is cached and
// the next load dials nothing.
func TestGuardKeepsLimitsAndCache(t *testing.T) {
	huge := pngBytes(t, maxPixels+1, 1)
	srv, port := imageServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/big":
			w.Write(make([]byte, maxBytes+1))
		case "/text":
			w.Write([]byte("<html>not an image</html>"))
		case "/huge":
			w.Write(huge)
		default:
			w.Write(pngBytes(t, 9, 9))
		}
	}))
	f := &fakeNet{
		hosts:  map[string][]string{"art.example": {publicIP}},
		routes: map[string]string{net.JoinHostPort(publicIP, port): srv.Listener.Addr().String()},
	}
	l := &Loader{Dir: t.TempDir(), Guard: guarded(f, "art.example")}
	load := func(path string) error {
		u := "http://art.example:" + port + path
		_, err := l.Load(context.Background(), Ref{Key: u, URL: u})
		return err
	}
	for _, p := range []string{"/big", "/text", "/huge"} {
		if err := load(p); err == nil {
			t.Errorf("%s: loaded", p)
		}
	}
	if err := load("/ok"); err != nil {
		t.Fatalf("/ok: %v", err)
	}
	before := len(f.dials())
	if err := load("/ok"); err != nil {
		t.Fatalf("/ok cached: %v", err)
	}
	if after := len(f.dials()); after != before {
		t.Errorf("cached load dialed: %d dials, then %d", before, after)
	}
}

// A guarded fetch is bounded in time, and ends when its context does.
func TestGuardTimeoutAndCancel(t *testing.T) {
	release := make(chan struct{})
	srv, port := imageServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer close(release)
	f := &fakeNet{
		hosts:  map[string][]string{"art.example": {publicIP}},
		routes: map[string]string{net.JoinHostPort(publicIP, port): srv.Listener.Addr().String()},
	}
	u := "http://art.example:" + port + "/slow"
	g := guarded(f, "art.example")
	g.Timeout = 50 * time.Millisecond
	start := time.Now()
	if _, err := (&Loader{Guard: g}).Load(context.Background(), Ref{Key: u, URL: u}); err == nil {
		t.Error("stalled fetch loaded")
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("timeout took %v", d)
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(20 * time.Millisecond); cancel() }()
	_, err := (&Loader{Guard: guarded(f, "art.example")}).Load(ctx, Ref{Key: u, URL: u})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled: err = %v", err)
	}
}
