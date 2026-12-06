// ddsonic: Radio Browser mirror fallback. Kept in its own file so upstream
// merges of catalog.go stay small.
//
// Radio Browser runs several equivalent API servers. Its documentation names
// them through DNS, which is what clients are asked to use, and offers the
// /json/servers listing at all.api.radio-browser.info for clients that cannot
// use DNS. Every request still goes to the preferred server first, exactly as
// before; only a transient failure there (a network error, a request timeout,
// HTTP 408, 429 or 5xx) looks for mirrors. It asks DNS for the SRV record
// _api._tcp.radio-browser.info and reads the listing only when DNS fails or
// names no usable mirror. The listing is served from the same round-robin
// name as the preferred server, so an overloaded directory can fail both; DNS
// does not depend on any of the directory's web servers. At most
// maxMirrorFallbacks mirrors are tried, in random order as the directory asks
// clients to spread their load. There is no ranking and nothing is
// remembered between listener actions: each starts on the preferred server
// again. Within one action that makes several lookups (a genre's
// spellings), a mirror that answered goes first for the rest
// (withMirrorReuse).

package radio

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	// radioBrowserPreferredHost is the host of radioBrowserBase.
	radioBrowserPreferredHost = "de1.api.radio-browser.info"
	// radioBrowserSRV* name the directory's DNS service record,
	// _api._tcp.radio-browser.info, whose targets are its API servers.
	radioBrowserSRVService = "api"
	radioBrowserSRVProto   = "tcp"
	radioBrowserSRVName    = "radio-browser.info"
	// radioBrowserServersURL is the directory's server listing, used only
	// when DNS names no mirror.
	radioBrowserServersURL = "https://all.api.radio-browser.info/json/servers"
	// maxMirrorFallbacks bounds how many discovered mirrors one call tries
	// after the preferred server fails.
	maxMirrorFallbacks = 2
	// maxServersBody bounds the server listing, a few dozen short entries.
	maxServersBody = 64 << 10
)

var (
	// catalogRequestTimeout bounds each single request, the preferred
	// server's, the DNS lookup, the listing's, and each mirror's.
	catalogRequestTimeout = 10 * time.Second
	// catalogCallBudget bounds one whole call, fallbacks included, when the
	// caller's context sets no deadline of its own.
	catalogCallBudget = 30 * time.Second
)

// srvResolver is the part of *net.Resolver mirror discovery uses.
type srvResolver interface {
	LookupSRV(ctx context.Context, service, proto, name string) (string, []*net.SRV, error)
}

// catalogResolver answers mirror discovery's DNS query; tests replace it.
var catalogResolver srvResolver = net.DefaultResolver

// mirrorHost is the shape of a Radio Browser API host: one DNS label under
// api.radio-browser.info. DNS and the listing are trusted for nothing else,
// so neither can send a request, or the query in it, to any other host.
var mirrorHost = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.api\.radio-browser\.info$`)

// StationsContext is Stations, bounded by ctx: cancelling ctx stops the call,
// including any mirror fallback, and returns the context's error.
func StationsContext(ctx context.Context, q StationQuery) ([]CatalogStation, error) {
	var stations []CatalogStation
	if err := fetchJSONContext(ctx, radioBrowserBase+"/stations/search?"+q.values().Encode(), &stations); err != nil {
		return nil, err
	}
	return stations, nil
}

// fetchJSONContext reads a JSON document from the Radio Browser API, from
// the preferred server or, after a transient failure there, from a mirror.
// When no server can serve it, the error is the last one tried: the
// preferred server's when no mirror was found, otherwise the last mirror's.
//
// Within an action marked by withMirrorReuse, a call starts on the mirror
// that last answered for that action instead, and discovery skips it.
func fetchJSONContext(ctx context.Context, u string, out any) error {
	if err := ctx.Err(); err != nil {
		return wrapCatalogErr(err) // the caller has gone: send nothing
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, catalogCallBudget)
		defer cancel()
	}
	reuse, _ := ctx.Value(mirrorReuseKey{}).(*mirrorReuse)
	first, start := u, reuse.get()
	if start != "" {
		if reused, perr := withHost(u, start); perr == nil {
			first = reused
		} else {
			start = ""
		}
	}
	err := fetchOnce(ctx, first, out)
	if !retryable(ctx, err) {
		return wrapCatalogErr(err)
	}
	mirrors, derr := discoverMirrors(ctx, start)
	if derr != nil {
		return wrapCatalogErr(err)
	}
	for _, host := range mirrors {
		mirrorURL, perr := withHost(u, host)
		if perr != nil {
			break
		}
		err = fetchOnce(ctx, mirrorURL, out)
		if err == nil {
			reuse.set(host)
		}
		if !retryable(ctx, err) {
			break
		}
	}
	return wrapCatalogErr(err)
}

// mirrorReuse remembers, for one listener action only, the mirror that
// answered after the preferred server failed transiently.
type mirrorReuse struct {
	mu   sync.Mutex
	host string
}

type mirrorReuseKey struct{}

// withMirrorReuse marks ctx as one listener action whose several lookups
// (a genre's spellings) should go on to the mirror that answered one of
// them, rather than each starting on the failing preferred server and
// discovering mirrors again. The bound per lookup is unchanged: one first
// request and at most maxMirrorFallbacks discovered mirrors. Nothing
// outlives the action.
func withMirrorReuse(ctx context.Context) context.Context {
	return context.WithValue(ctx, mirrorReuseKey{}, &mirrorReuse{})
}

func (r *mirrorReuse) get() string {
	if r == nil {
		return ""
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.host
}

func (r *mirrorReuse) set(host string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	r.host = host
	r.mu.Unlock()
}

func wrapCatalogErr(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("radio-browser: %w", err)
}

// retryable reports whether err is worth trying on another server: it was
// transient, and the caller has neither cancelled nor run out of time.
func retryable(ctx context.Context, err error) bool {
	if err == nil || ctx.Err() != nil {
		return false
	}
	var status *httpStatusError
	if errors.As(err, &status) {
		switch status.code {
		case http.StatusRequestTimeout, http.StatusTooManyRequests,
			http.StatusInternalServerError, http.StatusBadGateway,
			http.StatusServiceUnavailable, http.StatusGatewayTimeout:
			return true
		}
		return false
	}
	var transient *transientError
	return errors.As(err, &transient)
}

// transientError marks a failure of the connection rather than of the
// document: the request did not complete, or its body could not be read.
type transientError struct{ err error }

func (e *transientError) Error() string { return e.err.Error() }
func (e *transientError) Unwrap() error { return e.err }

// fetchOnce performs one bounded request and decodes its body into out. An
// oversized or malformed document is not transient: another server would
// most likely serve the same one.
func fetchOnce(ctx context.Context, u string, out any) error {
	return fetchBody(ctx, u, maxCatalogBody, func(body []byte) error {
		return decodeBounded(bytes.NewReader(body), maxCatalogBody, out)
	})
}

func fetchBody(ctx context.Context, u string, limit int64, decode func([]byte) error) error {
	attempt, cancel := context.WithTimeout(ctx, catalogRequestTimeout)
	defer cancel()
	resp, err := get(attempt, catalogClient, u)
	if err != nil {
		var status *httpStatusError
		if errors.As(err, &status) {
			return err
		}
		return &transientError{err}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return &transientError{err}
	}
	return decode(body)
}

// discoverMirrors returns at most maxMirrorFallbacks Radio Browser API hosts
// other than the preferred one, in random order. DNS names them; the listing
// is asked only when DNS fails or names none.
// A host in skip, one that just failed, is not returned either.
func discoverMirrors(ctx context.Context, skip string) ([]string, error) {
	if hosts := mirrorsFromDNS(ctx, skip); len(hosts) > 0 {
		return hosts, nil
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return mirrorsFromListing(ctx, skip)
}

// mirrorsFromDNS reads the directory's SRV record. Its priorities and
// weights are ignored: mirrors are picked at random, not ranked.
func mirrorsFromDNS(ctx context.Context, skip string) []string {
	lookup, cancel := context.WithTimeout(ctx, catalogRequestTimeout)
	defer cancel()
	_, records, err := catalogResolver.LookupSRV(lookup, radioBrowserSRVService, radioBrowserSRVProto, radioBrowserSRVName)
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(records))
	for _, r := range records {
		if r != nil {
			names = append(names, r.Target)
		}
	}
	return pickMirrors(names, skip)
}

// mirrorsFromListing reads the /json/servers listing.
func mirrorsFromListing(ctx context.Context, skip string) ([]string, error) {
	var servers []struct {
		Name string `json:"name"`
	}
	err := fetchBody(ctx, radioBrowserServersURL, maxServersBody, func(body []byte) error {
		return decodeBounded(bytes.NewReader(body), maxServersBody, &servers)
	})
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(servers))
	for _, s := range servers {
		names = append(names, s.Name)
	}
	return pickMirrors(names, skip), nil
}

// pickMirrors keeps the Radio Browser API hosts among names, other than the
// preferred one or skip and without repeats, and returns at most maxMirrorFallbacks
// of them in random order.
func pickMirrors(names []string, skip string) []string {
	seen := map[string]bool{radioBrowserPreferredHost: true, skip: true}
	var hosts []string
	for _, name := range names {
		host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), ".")
		if seen[host] || !mirrorHost.MatchString(host) {
			continue
		}
		seen[host] = true
		hosts = append(hosts, host)
	}
	rand.Shuffle(len(hosts), func(i, j int) { hosts[i], hosts[j] = hosts[j], hosts[i] })
	if len(hosts) > maxMirrorFallbacks {
		hosts = hosts[:maxMirrorFallbacks]
	}
	return hosts
}

// withHost returns u addressed to host instead, path and query unchanged.
func withHost(u, host string) (string, error) {
	parsed, err := url.Parse(u)
	if err != nil {
		return "", err
	}
	parsed.Host = host
	return parsed.String(), nil
}

// httpStatusError is a response other than 200. Its message is unchanged
// from the plain "HTTP %d" error it replaces.
type httpStatusError struct{ code int }

func (e *httpStatusError) Error() string { return fmt.Sprintf("HTTP %d", e.code) }
