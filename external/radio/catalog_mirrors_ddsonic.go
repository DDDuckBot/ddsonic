// ddsonic: Radio Browser mirror fallback. Kept in its own file so upstream
// merges of catalog.go stay small.
//
// Radio Browser runs several equivalent API servers and documents how a
// client finds them: the server listing at all.api.radio-browser.info
// (/json/servers, each entry naming one server). Every request still goes to
// the preferred server first, exactly as before; only a transient failure
// there (a network error, a request timeout, HTTP 408, 429 or 5xx) asks the
// listing for mirrors and tries at most maxMirrorFallbacks of them, in random
// order as the directory asks clients to spread their load. There is no
// ranking and nothing is remembered between calls: each call starts on the
// preferred server again.

package radio

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const (
	// radioBrowserPreferredHost is the host of radioBrowserBase.
	radioBrowserPreferredHost = "de1.api.radio-browser.info"
	// radioBrowserServersURL is the directory's documented server listing.
	radioBrowserServersURL = "https://all.api.radio-browser.info/json/servers"
	// maxMirrorFallbacks bounds how many discovered mirrors one call tries
	// after the preferred server fails.
	maxMirrorFallbacks = 2
	// maxServersBody bounds the server listing, a few dozen short entries.
	maxServersBody = 64 << 10
)

var (
	// catalogRequestTimeout bounds each single request, the preferred
	// server's, the listing's, and each mirror's.
	catalogRequestTimeout = 10 * time.Second
	// catalogCallBudget bounds one whole call, fallbacks included, when the
	// caller's context sets no deadline of its own.
	catalogCallBudget = 30 * time.Second
)

// mirrorHost is the shape of a Radio Browser API host: one DNS label under
// api.radio-browser.info. The listing is trusted for nothing else, so it
// cannot send a request, or the query in it, to any other host.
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
// The error is the last server's, so a call that cannot be served reports
// what the listener would have seen before mirrors existed.
func fetchJSONContext(ctx context.Context, u string, out any) error {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, catalogCallBudget)
		defer cancel()
	}
	err := fetchOnce(ctx, u, out)
	if !retryable(ctx, err) {
		return wrapCatalogErr(err)
	}
	mirrors, derr := discoverMirrors(ctx)
	if derr != nil {
		return wrapCatalogErr(err)
	}
	for _, host := range mirrors {
		mirrorURL, perr := withHost(u, host)
		if perr != nil {
			break
		}
		err = fetchOnce(ctx, mirrorURL, out)
		if !retryable(ctx, err) {
			break
		}
	}
	return wrapCatalogErr(err)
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

// discoverMirrors asks the server listing for Radio Browser API hosts other
// than the preferred one, and returns at most maxMirrorFallbacks of them in
// random order.
func discoverMirrors(ctx context.Context) ([]string, error) {
	var servers []struct {
		Name string `json:"name"`
	}
	err := fetchBody(ctx, radioBrowserServersURL, maxServersBody, func(body []byte) error {
		return decodeBounded(bytes.NewReader(body), maxServersBody, &servers)
	})
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{radioBrowserPreferredHost: true}
	var hosts []string
	for _, s := range servers {
		host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s.Name)), ".")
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
	return hosts, nil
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
