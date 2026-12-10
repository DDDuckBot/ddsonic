package artwork

// ddsonic: the station album cover's image transport (Cover Duck, #38): the
// production Cover Art Archive client (musicbrainz.Client, base
// https://coverartarchive.org) over this Guard with AnyHost: any public host
// the chain redirects to, with no list of hosts (owner direction of
// 2026-12-10), every hop still checked. Every name resolves through fakeNet to
// a synthetic public address routed to one loopback HTTPS server whose
// certificate a synthetic CA issued for those names; nothing reaches a real
// host, and no real Cover Art Archive behaviour (its redirect chain, its
// hosts) is assumed: each chain here is a fixture.

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/internal/appmeta"
	"github.com/bjarneo/cliamp/internal/musicbrainz"
)

const (
	chainGroup   = "c0000000-0000-4000-8000-000000000001"
	chainRelease = "c1000000-0000-4000-8000-000000000002"
	chainFront   = "/release-group/" + chainGroup + "/front-500"
	chainArchive = "https://archive.org/download/mbid-" + chainRelease + "/mbid-" + chainRelease + "-1-500.jpg"
)

// chainNames are the names the synthetic CA certifies, so a refusal is the
// guard's, never a certificate's.
var chainNames = []string{"coverartarchive.org", "archive.org", "ia800000.us.archive.org", "evil.example", "musicbrainz.org"}

// chainTLS returns a server certificate for chainNames and a client
// configuration trusting only its synthetic CA.
func chainTLS(t *testing.T) (tls.Certificate, *tls.Config) {
	t.Helper()
	caKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	ca := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "synthetic test CA"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	caCert, _ := x509.ParseCertificate(caDER)
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	leaf := &x509.Certificate{
		SerialNumber: big.NewInt(2), DNSNames: chainNames,
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, leaf, caCert, &key.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(caCert)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, &tls.Config{RootCAs: pool}
}

// chainServer is the loopback HTTPS server standing in for every name. It
// records each request as "host path" with its User-Agent.
type chainServer struct {
	mu   sync.Mutex
	seen []string
	ua   []string
	h    func(w http.ResponseWriter, r *http.Request)
}

func (c *chainServer) requests() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.seen...)
}

// caaChain is the production Cover Art Archive client over a Guard that
// approves AnyHost, every name resolving as hosts says
// (publicIP by default) and publicIP:443 routed to the server.
func caaChain(t *testing.T, h func(w http.ResponseWriter, r *http.Request), hosts map[string][]string, proxy func(*url.URL) (*url.URL, error)) (*musicbrainz.Client, *chainServer, *fakeNet) {
	t.Helper()
	cert, clientTLS := chainTLS(t)
	cs := &chainServer{h: h}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cs.mu.Lock()
		cs.seen = append(cs.seen, r.Host+" "+r.URL.Path)
		cs.ua = append(cs.ua, r.Header.Get("User-Agent"))
		cs.mu.Unlock()
		cs.h(w, r)
	}))
	srv.TLS = &tls.Config{Certificates: []tls.Certificate{cert}}
	srv.StartTLS()
	t.Cleanup(srv.Close)
	f := &fakeNet{hosts: map[string][]string{}, routes: map[string]string{net.JoinHostPort(publicIP, "443"): srv.Listener.Addr().String()}}
	for _, n := range chainNames {
		f.hosts[n] = []string{publicIP}
	}
	for n, ips := range hosts {
		f.hosts[n] = ips
	}
	if proxy == nil {
		proxy = func(*url.URL) (*url.URL, error) { return nil, nil }
	}
	g := &Guard{Allow: AnyHost, Resolver: f, Dial: f.Dial, Proxy: proxy, tlsConfig: clientTLS}
	c, err := musicbrainz.New(musicbrainz.Config{
		BaseURL: "https://musicbrainz.org/ws/2", CoverArtBaseURL: "https://coverartarchive.org",
		Transport: g.RoundTripper(), CoverArtGate: musicbrainz.NewGate(0),
	})
	if err != nil {
		t.Fatal(err)
	}
	return c, cs, f
}

// chainGroupFor confirms chainGroup through a loopback MusicBrainz, as
// ResolveAlbum would for the station's album: VerifiedReleaseGroup has no
// other maker.
func chainGroupFor(t *testing.T) *musicbrainz.VerifiedReleaseGroup {
	t.Helper()
	mb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"id": "` + chainRelease + `", "title": "Dark Example", "release-group": {"id": "` + chainGroup + `", "title": "Dark Example"}}`))
	}))
	t.Cleanup(mb.Close)
	c, err := musicbrainz.New(musicbrainz.Config{BaseURL: mb.URL + "/ws/2", Gate: musicbrainz.NewGate(0)})
	if err != nil {
		t.Fatal(err)
	}
	res, err := c.ResolveAlbum(context.Background(), musicbrainz.Query{Source: "radio", ReleaseID: chainRelease})
	if err != nil || res.ReleaseGroup == nil {
		t.Fatalf("setup: ResolveAlbum = %+v, %v", res, err)
	}
	return res.ReleaseGroup
}

// redirectTo answers the front with a 307 to loc and serves the image at
// the archive's path.
func redirectTo(loc string, img []byte) func(w http.ResponseWriter, r *http.Request) {
	return func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Host == "coverartarchive.org" && r.URL.Path == chainFront:
			http.Redirect(w, r, loc, http.StatusTemporaryRedirect)
		case r.Host == "archive.org" && strings.HasPrefix(r.URL.Path, "/download/"):
			w.Header().Set("Content-Type", "image/jpeg")
			w.Write(img)
		default:
			http.NotFound(w, r)
		}
	}
}

// The documented chain, HTTPS throughout: the release group's front-500 on
// coverartarchive.org, redirected to archive.org/download, loads through
// the guard: the image served, the dials only to the validated address,
// the project's User-Agent on each request.
func TestCAAChainAllowedHTTPS(t *testing.T) {
	img := pngBytes(t, 9, 9)
	c, cs, f := caaChain(t, redirectTo(chainArchive, img), nil, nil)
	got, err := c.ReleaseGroupFrontCover(context.Background(), chainGroupFor(t))
	if err != nil {
		t.Fatalf("ReleaseGroupFrontCover: %v", err)
	}
	if string(got.Data) != string(img) || got.ReleaseGroupID != chainGroup {
		t.Errorf("got %d bytes for %q, want the %d served for the group", len(got.Data), got.ReleaseGroupID, len(img))
	}
	want := []string{"coverartarchive.org " + chainFront, "archive.org /download/mbid-" + chainRelease + "/mbid-" + chainRelease + "-1-500.jpg"}
	if reqs := cs.requests(); !slices.Equal(reqs, want) {
		t.Errorf("requests %q, want %q", reqs, want)
	}
	for i, ua := range cs.ua {
		if ua != appmeta.UserAgent() {
			t.Errorf("request %d User-Agent %q, want the project's", i, ua)
		}
	}
	for _, d := range f.dials() {
		if d != net.JoinHostPort(publicIP, "443") {
			t.Errorf("dialed %s, want only the validated address", d)
		}
	}
}

// A redirect to any other public host, an Internet Archive storage host
// or another host entirely, is followed and its image served.
func TestCAAChainFollowsPublicHosts(t *testing.T) {
	img := pngBytes(t, 9, 9)
	for _, loc := range []string{"https://ia800000.us.archive.org/0/items/x.jpg", "https://evil.example/x.jpg", "https://musicbrainz.org/x.jpg"} {
		c, cs, f := caaChain(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Host == "coverartarchive.org" {
				http.Redirect(w, r, loc, http.StatusTemporaryRedirect)
				return
			}
			w.Write(img)
		}, nil, nil)
		got, err := c.ReleaseGroupFrontCover(context.Background(), chainGroupFor(t))
		if err != nil || string(got.Data) != string(img) {
			t.Errorf("%s: %d bytes, %v; want the image", loc, len(got.Data), err)
		}
		if n := len(cs.requests()); n != 2 {
			t.Errorf("%s: requests %q", loc, cs.requests())
		}
		for _, d := range f.dials() {
			if d != net.JoinHostPort(publicIP, "443") {
				t.Errorf("%s: dialed %s, want only the validated address", loc, d)
			}
		}
	}
}

// Anything else fails closed, with nothing sent where it was refused: a
// redirect to plain HTTP or with credentials; a host resolving to a private
// address; a proxy in the way. A front the archive does not have is ErrNoFrontCover,
// and a service asking to slow down is ErrRateLimited. Each refusal is one
// the caller can tell from a service failure.
func TestCAAChainFailsClosed(t *testing.T) {
	img := pngBytes(t, 9, 9)
	proxied := func(*url.URL) (*url.URL, error) { return url.Parse("http://proxy.example:3128") }
	for _, tc := range []struct {
		name  string
		h     func(w http.ResponseWriter, r *http.Request)
		hosts map[string][]string
		proxy func(*url.URL) (*url.URL, error)
		want  error
		seen  int // requests the server received
	}{
		{name: "downgrade to http", h: redirectTo("http://archive.org/download/x.jpg", img), want: musicbrainz.ErrRedirectRefused, seen: 1},
		{name: "credentials", h: redirectTo("https://user@archive.org/download/x.jpg", img), want: ErrRefused, seen: 1},
		{name: "archive resolves private", h: redirectTo(chainArchive, img), hosts: map[string][]string{"archive.org": {"10.1.2.3"}}, want: ErrRefused, seen: 1},
		{name: "storage host resolves private", h: redirectTo("https://ia800000.us.archive.org/x.jpg", img), hosts: map[string][]string{"ia800000.us.archive.org": {"192.168.7.7"}}, want: ErrRefused, seen: 1},
		{name: "caa resolves loopback", h: redirectTo(chainArchive, img), hosts: map[string][]string{"coverartarchive.org": {"127.0.0.1"}}, want: ErrRefused},
		{name: "proxy applies", h: redirectTo(chainArchive, img), proxy: proxied, want: ErrRefused},
		{name: "no front", h: func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) }, want: musicbrainz.ErrNoFrontCover, seen: 1},
		{name: "slow down", h: func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }, want: musicbrainz.ErrRateLimited, seen: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, cs, f := caaChain(t, tc.h, tc.hosts, tc.proxy)
			_, err := c.ReleaseGroupFrontCover(context.Background(), chainGroupFor(t))
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if n := len(cs.requests()); n != tc.seen {
				t.Errorf("server received %q, want %d requests", cs.requests(), tc.seen)
			}
			for _, d := range f.dials() {
				if d != net.JoinHostPort(publicIP, "443") {
					t.Errorf("dialed %s", d)
				}
			}
		})
	}
}
