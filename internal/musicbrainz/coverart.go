package musicbrainz

import (
	"context"
	"errors"
	"mime"
	"net/http"
	"strings"
)

// CoverImage is a release's or release group's front cover as the Cover Art
// Archive served it. Exactly one of ReleaseID and ReleaseGroupID is set.
type CoverImage struct {
	ReleaseID      string
	ReleaseGroupID string
	ContentType    string
	Data           []byte
}

// CoverArtImageHost reports whether host (lowercase, without port) may serve
// a Cover Art Archive image to a guarded image transport: only the hosts the
// Cover Art Archive API documentation names for it
// (https://musicbrainz.org/doc/Cover_Art_Archive/API): coverartarchive.org,
// which answers an image request, and archive.org, whose /download/ path it
// redirects to. Any other host, an Internet Archive storage host included,
// is refused until its use is documented and admitted.
func CoverArtImageHost(host string) bool {
	return host == "coverartarchive.org" || host == "archive.org"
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
	ctype, data, err := c.front(ctx, "release", rel.id)
	if err != nil {
		return CoverImage{}, err
	}
	return CoverImage{ReleaseID: rel.id, ContentType: ctype, Data: data}, nil
}

// ReleaseGroupFrontCover fetches the representative front cover the Cover Art
// Archive chooses for g, an album ResolveAlbum confirmed. It takes only a
// VerifiedReleaseGroup, so unconfirmed albums never fetch art. A group
// without a front cover is ErrNoFrontCover.
func (c *Client) ReleaseGroupFrontCover(ctx context.Context, g *VerifiedReleaseGroup) (CoverImage, error) {
	if g == nil || g.id == "" {
		return CoverImage{}, ErrUnverifiedReleaseGroup
	}
	ctype, data, err := c.front(ctx, "release-group", g.id)
	if err != nil {
		return CoverImage{}, err
	}
	return CoverImage{ReleaseGroupID: g.id, ContentType: ctype, Data: data}, nil
}

// front makes one gated, bounded request for an entity's front-500 image.
func (c *Client) front(ctx context.Context, entity, id string) (ctype string, data []byte, err error) {
	if c.caa == nil {
		return "", nil, errors.New("musicbrainz: no Cover Art Archive URL configured")
	}
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	if err := c.caaGate.Wait(ctx); err != nil {
		return "", nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint(c.caa, nil, entity, id, frontSize), nil)
	if err != nil {
		return "", nil, err
	}
	req.Header.Set("User-Agent", c.userAgent)
	resp, err := c.http.Do(req)
	if err != nil {
		return "", nil, err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return "", nil, ErrNoFrontCover
	case resp.StatusCode == http.StatusServiceUnavailable || resp.StatusCode == http.StatusTooManyRequests:
		c.caaGate.Defer(c.now(), retryAfter(resp.Header.Get("Retry-After")))
		return "", nil, ErrRateLimited
	case resp.StatusCode != http.StatusOK:
		return "", nil, statusError{resp.StatusCode}
	}
	ctype, _, _ = mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if !strings.HasPrefix(ctype, "image/") {
		return "", nil, errors.New("musicbrainz: cover art reply is not an image")
	}
	data, err = readBounded(resp.Body, c.maxImg)
	if err != nil {
		return "", nil, err
	}
	return ctype, data, nil
}
