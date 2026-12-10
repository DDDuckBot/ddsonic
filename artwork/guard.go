package artwork

// ddsonic: the guarded remote fetch for artwork from approved image sources
// (#38, Cover Duck §12).

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/bjarneo/cliamp/internal/httpclient"
)

// ErrRefused means the guard refused to fetch an image: the URL, a redirect,
// the proxy in the way, or the address its host resolves to is not one an
// image may be fetched from. Fetching it again would be refused again.
var ErrRefused = errors.New("artwork: fetch refused")

// guardTimeout bounds one guarded fetch, redirects included, when Guard
// sets no Timeout.
const guardTimeout = 20 * time.Second

// Guard enforces, for every request of a guarded fetch, redirects included,
// what the transport may reach. Whether a source may supply an image at all
// (a station's own artwork, say) is the caller's decision, made before it
// builds a Ref; Guard decides only whether the URL it was given may be
// fetched, and how.
//
// It is deny by default: a nil Allow approves no host.
type Guard struct {
	// Allow approves a URL's host (lowercase, without port) for fetching.
	Allow func(host string) bool
	// Resolver resolves an approved host; nil is net.DefaultResolver.
	Resolver interface {
		LookupIPAddr(ctx context.Context, host string) ([]net.IPAddr, error)
	}
	// Dial connects to a validated address; nil is a net.Dialer.
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)
	// Proxy returns the proxy configured for a URL, or nil; a fetch a
	// proxy applies to is refused. nil is the environment's, as for the rest
	// of ddsonic (httpclient.EnvProxy).
	Proxy func(*url.URL) (*url.URL, error)
	// Timeout bounds one fetch, redirects included; zero is guardTimeout.
	Timeout time.Duration

	tlsConfig *tls.Config // tests: trust a loopback server's certificate

	once   sync.Once
	client *http.Client
}

// maxGuardRedirects bounds a guarded fetch's redirect chain.
const maxGuardRedirects = 5

func refused(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrRefused, fmt.Sprintf(format, args...))
}

// httpClient is the guard's client, built once.
func (g *Guard) httpClient() *http.Client {
	g.once.Do(func() {
		timeout := g.Timeout
		if timeout <= 0 {
			timeout = guardTimeout
		}
		tr := &http.Transport{
			Proxy:                 nil, // never: see check
			DialContext:           g.dial,
			ForceAttemptHTTP2:     true,
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: timeout,
			MaxIdleConns:          4,
			IdleConnTimeout:       30 * time.Second,
			TLSClientConfig:       g.tlsConfig.Clone(),
		}
		g.client = &http.Client{
			Timeout:       timeout,
			Transport:     &guardedTransport{g: g, next: tr},
			CheckRedirect: checkGuardRedirect,
		}
	})
	return g.client
}

// RoundTripper is the guard's transport for a client of the caller's own,
// one with its own rate gate, User-Agent and redirect policy (the Cover Art
// Archive client's, say). It checks every request the client sends, the
// first and each redirect's, as Load's fetch does, and dials only validated
// public addresses. The caller's client must bound its redirects and refuse
// one from https to http, as Guard's own client does: the transport sees
// requests, not the chain.
func (g *Guard) RoundTripper() http.RoundTripper { return g.httpClient().Transport }

// guardedTransport checks each request, the first and every redirect's,
// before it is sent.
type guardedTransport struct {
	g    *Guard
	next http.RoundTripper
}

func (t *guardedTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := t.g.check(req.URL); err != nil {
		return nil, err
	}
	return t.next.RoundTrip(req)
}

// checkGuardRedirect bounds a redirect chain and refuses a redirect from
// https to http; guardedTransport checks the rest, as for any request.
func checkGuardRedirect(req *http.Request, via []*http.Request) error {
	if len(via) > maxGuardRedirects {
		return refused("over %d redirects", maxGuardRedirects)
	}
	if via[0].URL.Scheme == "https" && req.URL.Scheme != "https" {
		return refused("redirect from https to %s", req.URL.Scheme)
	}
	return nil
}

// check refuses a URL the guard may not fetch: one that is not http(s),
// carries credentials, or whose host is not approved.
func (g *Guard) check(u *url.URL) error {
	if u.Scheme != "http" && u.Scheme != "https" {
		return refused("scheme %q", u.Scheme)
	}
	if u.User != nil {
		return refused("URL carries credentials")
	}
	host := strings.ToLower(u.Hostname())
	if host == "" || g.Allow == nil || !g.Allow(host) {
		return refused("host not approved")
	}
	proxyFor := g.Proxy
	if proxyFor == nil {
		proxyFor = httpclient.EnvProxy
	}
	// Through a proxy, the proxy resolves the name and the address check
	// cannot apply; around it, the fetch would leave by a way the user did
	// not configure. Neither: refused.
	if p, err := proxyFor(u); err != nil {
		return refused("proxy configuration unreadable") // its text may hold the proxy URL's credentials
	} else if p != nil {
		return refused("a proxy applies")
	}
	return nil
}

// Permits reports, without touching the network, whether the guard would
// send a request for rawURL: nil when its scheme, credentials, host and the
// proxy configuration allow it (its addresses are still checked when it
// is dialed), else an ErrRefused. A caller can use it to skip work whose
// only purpose is a fetch the guard would refuse.
func (g *Guard) Permits(rawURL string) error { return g.checkRaw(rawURL) }

// checkRaw is check for a URL not yet parsed.
func (g *Guard) checkRaw(rawURL string) error {
	u, err := url.Parse(rawURL)
	if err != nil {
		return refused("unparsable URL")
	}
	return g.check(u)
}

// dial resolves addr's host, refuses it unless every address it resolves to
// is public, and connects to one of those addresses: the connection goes
// to the address checked, never to a name resolved again.
func (g *Guard) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	host = strings.ToLower(host)
	if err != nil || g.Allow == nil || !g.Allow(host) {
		return nil, refused("host not approved") // only ever a request's own host: there is no proxy
	}
	var resolver interface {
		LookupIPAddr(context.Context, string) ([]net.IPAddr, error)
	} = net.DefaultResolver
	if g.Resolver != nil {
		resolver = g.Resolver
	}
	ips, err := resolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, fmt.Errorf("artwork: resolve: %w", err)
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("artwork: resolve: no addresses")
	}
	for _, ip := range ips {
		if !PublicAddr(ip.IP) {
			return nil, refused("host resolves to a non-public address")
		}
	}
	dial := g.Dial
	if dial == nil {
		dial = (&net.Dialer{Timeout: 10 * time.Second}).DialContext
	}
	var errs []error
	for _, ip := range ips {
		conn, err := dial(ctx, network, net.JoinHostPort(ip.IP.String(), port))
		if err == nil {
			return conn, nil
		}
		errs = append(errs, err)
	}
	return nil, fmt.Errorf("artwork: dial: %w", errors.Join(errs...))
}

// nonPublic are the special-purpose ranges (the IANA IPv4 and IPv6
// Special-Purpose Address Registries) that IsGlobalUnicast and IsPrivate
// leave in: none is a public image host's.
var nonPublic = func() []netip.Prefix {
	var ps []netip.Prefix
	for _, s := range []string{
		"0.0.0.0/8",       // this network
		"100.64.0.0/10",   // shared address space (CGNAT)
		"192.0.0.0/24",    // IETF protocol assignments
		"192.0.2.0/24",    // documentation
		"192.88.99.0/24",  // 6to4 relay anycast
		"198.18.0.0/15",   // benchmarking
		"198.51.100.0/24", // documentation
		"203.0.113.0/24",  // documentation
		"240.0.0.0/4",     // reserved
		"::/96",           // IPv4-compatible, deprecated
		"64:ff9b:1::/48",  // local-use IPv4/IPv6 translation
		"100::/64",        // discard-only
		"2001::/23",       // IETF protocol assignments, Teredo included
		"2001:db8::/32",   // documentation
		"3fff::/20",       // documentation
		"5f00::/16",       // SRv6 SIDs
		"fec0::/10",       // site-local, deprecated
	} {
		ps = append(ps, netip.MustParsePrefix(s))
	}
	return ps
}()

var (
	nat64  = netip.MustParsePrefix("64:ff9b::/96")
	sixTo4 = netip.MustParsePrefix("2002::/16")
)

// PublicAddr reports whether ip is a public unicast address: not private,
// loopback, link-local, multicast, unspecified or otherwise special-purpose
// (nonPublic). An IPv4 address carried in IPv6 (mapped, NAT64 or 6to4) is
// judged as itself.
func PublicAddr(ip net.IP) bool {
	a, ok := netip.AddrFromSlice(ip)
	if !ok {
		return false
	}
	a = a.Unmap()
	if !a.IsGlobalUnicast() || a.IsPrivate() {
		return false
	}
	for _, p := range nonPublic {
		if p.Contains(a) {
			return false
		}
	}
	b := a.As16()
	switch {
	case nat64.Contains(a):
		return PublicAddr(net.IP(b[12:16]))
	case sixTo4.Contains(a):
		return PublicAddr(net.IP(b[2:6]))
	}
	return true
}
