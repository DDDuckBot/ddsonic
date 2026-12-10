package musicbrainz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/bjarneo/cliamp/internal/appmeta"
)

// Defaults for the bounds a Config leaves at zero.
const (
	DefaultRateInterval     = time.Second      // MusicBrainz asks for at most one request a second
	DefaultRequestTimeout   = 10 * time.Second // per request, including the wait for a rate slot
	DefaultMaxResponseBytes = 1 << 20          // a lookup or search reply
	DefaultMaxImageBytes    = 10 << 20         // a cover image, as artwork/ allows
	maxRedirects            = 5
)

// Errors a caller can tell apart. A track that simply does not resolve is not
// an error: it is a Resolution with Match == MatchNone and a Reason.
var (
	ErrResponseTooLarge  = errors.New("musicbrainz: response exceeds the size bound")
	ErrRateLimited       = errors.New("musicbrainz: service asked to slow down")
	ErrUnverifiedRelease = errors.New("musicbrainz: cover art needs a verified release")
	// ErrUnverifiedReleaseGroup: representative art needs a release group
	// ResolveAlbum confirmed.
	ErrUnverifiedReleaseGroup = errors.New("musicbrainz: cover art needs a verified release group")
	ErrNoFrontCover           = errors.New("musicbrainz: release has no front cover")
	// ErrRedirectRefused: a reply redirected past the bound, or from https
	// to http. Asking again would be refused again.
	ErrRedirectRefused = errors.New("musicbrainz: redirect refused")
)

// Config is everything a Client needs. There are no default service hosts:
// a caller names both services explicitly, so nothing in ddsonic reaches the
// public services until it is wired to do so on purpose.
type Config struct {
	BaseURL         string            // MusicBrainz web service root, ending in /ws/2
	CoverArtBaseURL string            // Cover Art Archive root; empty disables cover art
	Transport       http.RoundTripper // nil: http.DefaultTransport
	UserAgent       string            // empty: appmeta.UserAgent()
	// Gate spaces MusicBrainz requests. Share one Gate between every Client
	// that talks to the same service; nil gives this Client its own gate at
	// DefaultRateInterval.
	Gate *Gate
	// CoverArtGate spaces Cover Art Archive requests the same way; nil gives
	// this Client its own at DefaultRateInterval.
	CoverArtGate     *Gate
	RequestTimeout   time.Duration
	MaxResponseBytes int64
	MaxImageBytes    int64
	// DisabledSources are Query.Source values that are never sent anywhere.
	// nil: DefaultDisabledSources. An empty non-nil slice disables none.
	DisabledSources []string
	Now             func() time.Time
}

// DefaultDisabledSources: Spotify-sourced metadata stays out until its terms
// are reviewed for this use (docs/ddsonic/musicbrainz.md).
var DefaultDisabledSources = []string{"spotify"}

// Client resolves tracks and fetches cover art. It is safe for concurrent use.
type Client struct {
	base, caa       *url.URL
	http            *http.Client
	userAgent       string
	gate, caaGate   *Gate
	timeout         time.Duration
	maxBody, maxImg int64
	disabled        map[string]bool
	now             func() time.Time
}

// New validates cfg and returns a Client.
func New(cfg Config) (*Client, error) {
	base, err := serviceURL("BaseURL", cfg.BaseURL)
	if err != nil {
		return nil, err
	}
	c := &Client{
		base:      base,
		userAgent: cfg.UserAgent,
		gate:      cfg.Gate,
		caaGate:   cfg.CoverArtGate,
		timeout:   cfg.RequestTimeout,
		maxBody:   cfg.MaxResponseBytes,
		maxImg:    cfg.MaxImageBytes,
		now:       cfg.Now,
		disabled:  map[string]bool{},
	}
	if cfg.CoverArtBaseURL != "" {
		if c.caa, err = serviceURL("CoverArtBaseURL", cfg.CoverArtBaseURL); err != nil {
			return nil, err
		}
	}
	if c.userAgent == "" {
		c.userAgent = appmeta.UserAgent()
	}
	if c.gate == nil {
		c.gate = NewGate(DefaultRateInterval)
	}
	if c.caaGate == nil {
		c.caaGate = NewGate(DefaultRateInterval)
	}
	if c.timeout <= 0 {
		c.timeout = DefaultRequestTimeout
	}
	if c.maxBody <= 0 {
		c.maxBody = DefaultMaxResponseBytes
	}
	if c.maxImg <= 0 {
		c.maxImg = DefaultMaxImageBytes
	}
	if c.now == nil {
		c.now = time.Now
	}
	disabled := cfg.DisabledSources
	if disabled == nil {
		disabled = DefaultDisabledSources
	}
	for _, s := range disabled {
		c.disabled[strings.ToLower(strings.TrimSpace(s))] = true
	}
	rt := cfg.Transport
	if rt == nil {
		rt = http.DefaultTransport
	}
	c.http = &http.Client{Transport: rt, CheckRedirect: checkRedirect}
	return c, nil
}

func serviceURL(field, raw string) (*url.URL, error) {
	if raw == "" {
		return nil, fmt.Errorf("musicbrainz: %s is required", field)
	}
	u, err := url.Parse(strings.TrimRight(raw, "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("musicbrainz: %s must be an absolute http(s) URL", field)
	}
	return u, nil
}

// checkRedirect bounds redirects and refuses a downgrade from https to http.
func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= maxRedirects {
		return fmt.Errorf("%w: too many redirects", ErrRedirectRefused)
	}
	if via[len(via)-1].URL.Scheme == "https" && req.URL.Scheme != "https" {
		return fmt.Errorf("%w: from https to http", ErrRedirectRefused)
	}
	return nil
}

// endpoint joins path segments (escaped) and a query onto base.
func endpoint(base *url.URL, q url.Values, segments ...string) string {
	u := *base
	for _, s := range segments {
		u.Path += "/" + url.PathEscape(s)
	}
	u.RawPath = ""
	u.RawQuery = q.Encode()
	return u.String()
}

// errInvalidReply: a reply that does not decode as the JSON asked for.
var errInvalidReply = errors.New("musicbrainz: decode reply")

// statusError is a reply the client cannot use.
type statusError struct{ code int }

func (e statusError) Error() string { return "musicbrainz: service replied " + strconv.Itoa(e.code) }

// getJSON makes one rate-gated, time-bounded GET to the MusicBrainz service
// and decodes at most maxBody bytes of its reply into v. found is false for a
// 404, which callers treat as "no such entity", not a failure.
func (c *Client) getJSON(ctx context.Context, rawURL string, v any) (found bool, err error) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	if err := c.gate.Wait(ctx); err != nil {
		return false, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("User-Agent", c.userAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return false, nil
	case resp.StatusCode == http.StatusServiceUnavailable || resp.StatusCode == http.StatusTooManyRequests:
		c.gate.Defer(c.now(), retryAfter(resp.Header.Get("Retry-After")))
		return false, fmt.Errorf("%w (%d)", ErrRateLimited, resp.StatusCode)
	case resp.StatusCode != http.StatusOK:
		return false, statusError{resp.StatusCode}
	}
	body, err := readBounded(resp.Body, c.maxBody)
	if err != nil {
		return false, err
	}
	if err := json.Unmarshal(body, v); err != nil {
		return false, fmt.Errorf("%w: %w", errInvalidReply, err)
	}
	return true, nil
}

// readBounded reads all of r, failing rather than truncating past limit.
func readBounded(r io.Reader, limit int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, ErrResponseTooLarge
	}
	return b, nil
}

// retryAfter reads a Retry-After header in seconds; anything else waits a
// conservative default.
func retryAfter(h string) time.Duration {
	if n, err := strconv.Atoi(strings.TrimSpace(h)); err == nil && n >= 0 {
		if n > 300 {
			n = 300
		}
		return time.Duration(n) * time.Second
	}
	return 5 * time.Second
}
