package musicbrainz

import (
	"context"
	"errors"
	"mime"
	"net/http"
	"strings"
)

// CoverImage is a release's front cover as the Cover Art Archive served it.
type CoverImage struct {
	ReleaseID   string
	ContentType string
	Data        []byte
}

// frontSize is the Cover Art Archive thumbnail asked for: large enough for
// artwork/, which scales to at most 512 px, and far smaller than an original.
const frontSize = "front-500"

// FrontCover fetches rel's front cover. It takes only a VerifiedRelease, so a
// recording-level or ambiguous match never fetches art: uncertain art is none.
// A release without a front cover is ErrNoFrontCover.
func (c *Client) FrontCover(ctx context.Context, rel *VerifiedRelease) (CoverImage, error) {
	if rel == nil || rel.id == "" {
		return CoverImage{}, ErrUnverifiedRelease
	}
	if c.caa == nil {
		return CoverImage{}, errors.New("musicbrainz: no Cover Art Archive URL configured")
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	if err := c.caaGate.Wait(ctx); err != nil {
		return CoverImage{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint(c.caa, nil, "release", rel.id, frontSize), nil)
	if err != nil {
		return CoverImage{}, err
	}
	req.Header.Set("User-Agent", c.userAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return CoverImage{}, err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return CoverImage{}, ErrNoFrontCover
	case resp.StatusCode == http.StatusServiceUnavailable || resp.StatusCode == http.StatusTooManyRequests:
		c.caaGate.Defer(c.now(), retryAfter(resp.Header.Get("Retry-After")))
		return CoverImage{}, ErrRateLimited
	case resp.StatusCode != http.StatusOK:
		return CoverImage{}, statusError{resp.StatusCode}
	}
	ctype, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if !strings.HasPrefix(ctype, "image/") {
		return CoverImage{}, errors.New("musicbrainz: cover art reply is not an image")
	}
	data, err := readBounded(resp.Body, c.maxImg)
	if err != nil {
		return CoverImage{}, err
	}
	return CoverImage{ReleaseID: rel.id, ContentType: ctype, Data: data}, nil
}
