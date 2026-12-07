package musicbrainz

import (
	"bytes"
	"context"
	"errors"
	"testing"
)

var fakePNG = append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0}, 100)...)

// verifiedRelease resolves the fixture release so tests hold a real VerifiedRelease.
func verifiedRelease(t *testing.T, c *Client, f *fakeService) *VerifiedRelease {
	t.Helper()
	f.route("/ws/2/release/"+releaseID, route{file: "release-known.json"})
	res, err := c.Resolve(context.Background(), Query{ReleaseID: releaseID})
	if err != nil || res.Release == nil {
		t.Fatalf("Resolve: %v %+v", err, res)
	}
	return res.Release
}

func TestFrontCoverFetchesVerifiedReleaseFront(t *testing.T) {
	f := newFakeService(t)
	c := newTestClient(t, f, nil)
	rel := verifiedRelease(t, c, f)
	f.route("/caa/release/"+releaseID+"/front-500", route{status: 307, headers: map[string]string{"Location": "/img/front.png"}})
	f.route("/img/front.png", route{body: fakePNG, ctype: "image/png"})

	img, err := c.FrontCover(context.Background(), rel)
	if err != nil {
		t.Fatalf("FrontCover: %v", err)
	}
	if img.ReleaseID != releaseID || img.ContentType != "image/png" || !bytes.Equal(img.Data, fakePNG) {
		t.Fatalf("image = %s %s %d bytes", img.ReleaseID, img.ContentType, len(img.Data))
	}
	for _, h := range f.requests()[1:] {
		if h.userAgent != "ddsonic-test/0 (https://example.invalid/ddsonic)" {
			t.Fatalf("%s: User-Agent = %q", h.path, h.userAgent)
		}
	}
}

func TestFrontCoverRefusals(t *testing.T) {
	cases := []struct {
		name string
		r    *route
		mod  func(*Config)
		nilR bool
		want func(error) bool
	}{
		{"unverified release is never sent", nil, nil, true,
			func(err error) bool { return errors.Is(err, ErrUnverifiedRelease) }},
		{"no front cover", &route{status: 404}, nil, false,
			func(err error) bool { return errors.Is(err, ErrNoFrontCover) }},
		{"not an image", &route{body: []byte("<html>"), ctype: "text/html"}, nil, false,
			func(err error) bool { return err != nil && !errors.Is(err, ErrNoFrontCover) }},
		{"oversized image", &route{body: fakePNG, ctype: "image/png"}, func(c *Config) { c.MaxImageBytes = 16 }, false,
			func(err error) bool { return errors.Is(err, ErrResponseTooLarge) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeService(t)
			c := newTestClient(t, f, tc.mod)
			var rel *VerifiedRelease
			if !tc.nilR {
				rel = verifiedRelease(t, c, f)
			}
			if tc.r != nil {
				f.route("/caa/release/"+releaseID+"/front-500", *tc.r)
			}
			before := len(f.requests())
			img, err := c.FrontCover(context.Background(), rel)
			if !tc.want(err) || img.Data != nil {
				t.Fatalf("err = %v, %d bytes", err, len(img.Data))
			}
			if tc.nilR && len(f.requests()) != before {
				t.Fatal("a request was sent for an unverified release")
			}
		})
	}
}

func TestFrontCoverNeedsConfiguredService(t *testing.T) {
	f := newFakeService(t)
	c := newTestClient(t, f, func(c *Config) { c.CoverArtBaseURL = "" })
	rel := verifiedRelease(t, c, f)
	if _, err := c.FrontCover(context.Background(), rel); err == nil {
		t.Fatal("FrontCover succeeded without a Cover Art Archive URL")
	}
	if n := len(f.requests()); n != 1 {
		t.Fatalf("requests = %d, want only the release lookup", n)
	}
}
