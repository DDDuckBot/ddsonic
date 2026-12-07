package main

// ddsonic: the one-shot MusicBrainz / Cover Art Archive qualification probe
// (#297, docs/ddsonic/musicbrainz.md "Qualification probe"). It is skipped
// unless DDSONIC_METADATA_LIVE_PROBE=1, and then sends at most
// probeMaxMusicBrainz requests to MusicBrainz and probeMaxCoverArt logical
// requests to the Cover Art Archive (each followed by at most the client's
// own redirect bound), through the production service (metadataService) and
// its shared gates. It reads no config, library, history or other profile
// data: every query is a public catalogue example or synthetic text below.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/artwork"
	"github.com/bjarneo/cliamp/internal/appmeta"
	"github.com/bjarneo/cliamp/internal/musicbrainz"
)

// probeEnv turns the live probe on; anything but "1" skips it.
const probeEnv = "DDSONIC_METADATA_LIVE_PROBE"

// The probe's request budget, for the whole test process.
const (
	probeMaxMusicBrainz = 8  // requests to musicbrainz.org
	probeMaxCoverArt    = 2  // logical requests to coverartarchive.org
	probeMaxRedirects   = 10 // redirect hops in all: the client follows at most 5 per request
)

// probeBudget is the probe's transport. It refuses, without sending, any
// request over budget, any request that is not https, and any host but
// musicbrainz.org and coverartarchive.org; a redirect hop is allowed only
// from a Cover Art Archive request to the Internet Archive host serving
// its image. It never retries: one call is at most one request.
type probeBudget struct {
	inner http.RoundTripper

	mu            sync.Mutex
	mb, caa, hops int
	log           []string
}

var errProbeRefused = errors.New("probe: request refused")

func (b *probeBudget) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := b.admit(req); err != nil {
		return nil, err
	}
	resp, err := b.inner.RoundTrip(req)
	b.mu.Lock()
	if err != nil {
		b.log = append(b.log, fmt.Sprintf("%s -> error: %v", req.URL, err))
	} else {
		b.log = append(b.log, fmt.Sprintf("%s -> %d %s", req.URL, resp.StatusCode, resp.Header.Get("Location")))
	}
	b.mu.Unlock()
	return resp, err
}

func (b *probeBudget) admit(req *http.Request) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	refuse := func(why string) error {
		b.log = append(b.log, fmt.Sprintf("%s -> refused: %s", req.URL, why))
		return fmt.Errorf("%w: %s", errProbeRefused, why)
	}
	host := req.URL.Hostname()
	switch {
	case req.URL.Scheme != "https":
		return refuse("not https")
	case req.Header.Get("User-Agent") != appmeta.UserAgent():
		return refuse("not the project User-Agent")
	case req.Response != nil: // a redirect hop
		from := req.Response.Request.URL.Hostname()
		if (from != "coverartarchive.org" && !archiveHost(from)) || !archiveHost(host) {
			return refuse("redirect outside the Cover Art Archive")
		}
		if b.hops >= probeMaxRedirects {
			return refuse("redirect budget spent")
		}
		b.hops++
	case host == "musicbrainz.org":
		if b.mb >= probeMaxMusicBrainz {
			return refuse("MusicBrainz budget spent")
		}
		b.mb++
	case host == "coverartarchive.org":
		if b.caa >= probeMaxCoverArt {
			return refuse("Cover Art Archive budget spent")
		}
		b.caa++
	default:
		return refuse("host not in the probe")
	}
	return nil
}

func archiveHost(h string) bool { return h == "archive.org" || strings.HasSuffix(h, ".archive.org") }

func (b *probeBudget) counts() (mb, caa, hops int, log []string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.mb, b.caa, b.hops, append([]string(nil), b.log...)
}

// liveProbeBudget is the one budget of a test process: a second run in the
// same process (-count=2) finds it spent and is refused before sending.
var liveProbeBudget = &probeBudget{inner: http.DefaultTransport}

// The public catalogue examples. The release and recording IDs are the
// examples in MusicBrainz's and the Cover Art Archive's own API
// documentation; the missing release and the no-match text are synthetic.
const (
	probeReleaseID   = "76df3287-6cda-33eb-8e9a-044b5e15ffdd" // CAA API documentation example; has a front cover
	probeRecordingID = "b9ad642e-b012-41c7-b72a-42cf4911f9ff" // MusicBrainz API documentation example
	probeMissingID   = "00000000-0000-4000-8000-000000000000" // well-formed, names nothing
)

// TestMetadataLiveProbe is the qualification probe. Off by default.
func TestMetadataLiveProbe(t *testing.T) {
	if os.Getenv(probeEnv) != "1" {
		t.Skipf("live probe off: set %s=1 to send at most %d MusicBrainz and %d Cover Art Archive requests", probeEnv, probeMaxMusicBrainz, probeMaxCoverArt)
	}
	svc, err := metadataService(true, liveProbeBudget)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		mb, caa, hops, log := liveProbeBudget.counts()
		for _, l := range log {
			t.Logf("request: %s", l)
		}
		t.Logf("sent: %d MusicBrainz (max %d), %d Cover Art Archive (max %d), %d redirect hops (max %d)", mb, probeMaxMusicBrainz, caa, probeMaxCoverArt, hops, probeMaxRedirects)
		if mb > probeMaxMusicBrainz || caa > probeMaxCoverArt || hops > probeMaxRedirects {
			t.Errorf("over budget")
		}
	}()
	resolve := func(name string, q musicbrainz.Query) musicbrainz.Resolution {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		res, err := svc.Resolve(ctx, q)
		if err != nil {
			t.Fatalf("%s: %v (not retried)", name, err)
		}
		rec, rel := "", ""
		if res.Recording != nil {
			rec = res.Recording.ID + " " + res.Recording.Title + " · " + res.Recording.ArtistCredit
		}
		if res.Release != nil {
			rel = res.Release.ID() + " " + res.Release.Title()
		}
		t.Logf("%s: match=%s reason=%q candidates=%d recording=%q release=%q", name, res.Match, res.Reason, res.Candidates, rec, rel)
		return res
	}
	cover := func(name string, rel *musicbrainz.VerifiedRelease) (musicbrainz.CoverImage, error) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		img, err := svc.FrontCover(ctx, rel)
		if err != nil {
			t.Logf("%s: %v", name, err)
			return img, err
		}
		decoded, derr := artwork.Decode(img.Data) // in memory only, as Track Info does
		if derr != nil {
			t.Errorf("%s: %d bytes of %s do not decode: %v", name, len(img.Data), img.ContentType, derr)
			return img, derr
		}
		t.Logf("%s: %s, %d bytes, decoded %v in memory; nothing written", name, img.ContentType, len(img.Data), decoded.Bounds().Size())
		return img, nil
	}

	// 1. Known release ID: verified release (1 MusicBrainz request).
	res := resolve("known release ID", musicbrainz.Query{Source: "local", ReleaseID: probeReleaseID})
	if res.Match != musicbrainz.MatchRelease || res.Release == nil || res.Release.ID() != probeReleaseID {
		t.Errorf("known release ID: want a verified release %s", probeReleaseID)
	}

	// 2. Its front cover: verified image (1 logical Cover Art Archive
	// request, redirected to the Internet Archive).
	if res.Release != nil {
		if _, err := cover("verified release front cover", res.Release); err != nil {
			t.Errorf("verified release front cover: want an image")
		}
	}

	// 3. Known recording ID, no album: the recording is identified and no
	// release is claimed for it (1 request).
	rec := resolve("known recording ID, no album", musicbrainz.Query{Source: "local", RecordingID: probeRecordingID})
	if rec.Match != musicbrainz.MatchRecording || rec.Reason != musicbrainz.ReasonReleaseUnknown || rec.Release != nil ||
		rec.Recording == nil || rec.Recording.ID != probeRecordingID {
		t.Fatalf("known recording ID, no album: want recording %s and release-unknown", probeRecordingID)
	}

	// 4. The same recording ID with one of its releases' titles as the
	// source's album: a release is verified only if that title picks out
	// exactly one release (1 request).
	album := ""
	if len(rec.Recording.Releases) > 0 {
		album = rec.Recording.Releases[0].Title
	}
	byAlbum := resolve("known recording ID, source album", musicbrainz.Query{Source: "local", RecordingID: probeRecordingID, Album: album})
	if err := probeSourceAlbumOutcome(byAlbum, rec.Recording, album); err != nil {
		t.Error(err)
	}

	// 5. That release's front cover, if one was verified: an image, or
	// none (1 logical Cover Art Archive request at most).
	if byAlbum.Release != nil {
		if _, err := cover("source album front cover", byAlbum.Release); err != nil && !errors.Is(err, musicbrainz.ErrNoFrontCover) {
			t.Errorf("source album front cover: want an image or none, got %v", err)
		}
	}

	// 6. Ordinary text, no IDs: the recording's own title and credit. It
	// identifies one recording or nothing; no release without an album,
	// and never a choice among candidates (1 request).
	text := resolve("ordinary text", musicbrainz.Query{Source: "local", Artist: rec.Recording.ArtistCredit, Title: rec.Recording.Title})
	if text.Release != nil || (text.Match == musicbrainz.MatchNone) == (text.Recording != nil) {
		t.Errorf("ordinary text: want one recording without a release, or nothing")
	}

	// 7. A title with many exact recordings and no album: ambiguous, so
	// nothing is identified (1 request).
	amb := resolve("ambiguous text", musicbrainz.Query{Source: "radio", Artist: "Nirvana", Title: "Smells Like Teen Spirit"})
	if amb.Match != musicbrainz.MatchNone || amb.Recording != nil || amb.Reason != musicbrainz.ReasonAmbiguous {
		t.Errorf("ambiguous text: want ambiguous and nothing identified")
	}

	// 8. A well-formed release ID that names nothing: not-found (1 request).
	if miss := resolve("missing release ID", musicbrainz.Query{Source: "local", ReleaseID: probeMissingID}); miss.Reason != musicbrainz.ReasonNotFound || miss.Release != nil {
		t.Errorf("missing release ID: want not-found")
	}

	// 9. Synthetic text that names no recording: no-match (1 request).
	if none := resolve("no-match text", musicbrainz.Query{Source: "local", Artist: "ddsonic probe synthetic artist", Title: "no such recording 7f3c9e"}); none.Reason != musicbrainz.ReasonNoMatch || none.Recording != nil {
		t.Errorf("no-match text: want no-match")
	}
}

// echoTransport answers every request it is handed, offline.
type echoTransport struct {
	mu   sync.Mutex
	sent int
}

func (e *echoTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	e.mu.Lock()
	e.sent++
	e.mu.Unlock()
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: http.NoBody, Request: req}, nil
}

// The probe's budget refuses, without sending, whatever it was not given:
// requests past each service's cap, plain http, other hosts, a foreign
// User-Agent, and redirects anywhere but from the Cover Art Archive to the
// Internet Archive, past their own cap.
func TestProbeBudgetRefusesBeyondItsCaps(t *testing.T) {
	inner := &echoTransport{}
	b := &probeBudget{inner: inner}
	get := func(raw string, from *http.Request) error {
		req, _ := http.NewRequest(http.MethodGet, raw, nil)
		req.Header.Set("User-Agent", appmeta.UserAgent())
		if from != nil {
			req.Response = &http.Response{Request: from}
		}
		_, err := b.RoundTrip(req)
		return err
	}
	for i := 0; i < probeMaxMusicBrainz; i++ {
		if err := get("https://musicbrainz.org/ws/2/release/x", nil); err != nil {
			t.Fatalf("MusicBrainz request %d refused: %v", i+1, err)
		}
	}
	if err := get("https://musicbrainz.org/ws/2/release/x", nil); !errors.Is(err, errProbeRefused) {
		t.Errorf("MusicBrainz request %d: %v, want refused", probeMaxMusicBrainz+1, err)
	}
	caa, _ := http.NewRequest(http.MethodGet, "https://coverartarchive.org/release/x/front-500", nil)
	for i := 0; i < probeMaxCoverArt; i++ {
		if err := get(caa.URL.String(), nil); err != nil {
			t.Fatalf("Cover Art Archive request %d refused: %v", i+1, err)
		}
	}
	if err := get(caa.URL.String(), nil); !errors.Is(err, errProbeRefused) {
		t.Errorf("Cover Art Archive request %d: %v, want refused", probeMaxCoverArt+1, err)
	}
	mbReq, _ := http.NewRequest(http.MethodGet, "https://musicbrainz.org/ws/2/release/x", nil)
	for _, tt := range []struct {
		name string
		url  string
		from *http.Request
	}{
		{"plain http", "http://musicbrainz.org/ws/2/release/x", nil},
		{"another host", "https://example.org/x", nil},
		{"redirect from MusicBrainz", "https://ia800000.us.archive.org/x.jpg", mbReq},
		{"redirect off the archive", "https://example.org/x.jpg", caa},
	} {
		if err := get(tt.url, tt.from); !errors.Is(err, errProbeRefused) {
			t.Errorf("%s: %v, want refused", tt.name, err)
		}
	}
	foreign, _ := http.NewRequest(http.MethodGet, "https://musicbrainz.org/ws/2/release/x", nil)
	foreign.Header.Set("User-Agent", "Go-http-client/1.1")
	if _, err := b.RoundTrip(foreign); !errors.Is(err, errProbeRefused) {
		t.Errorf("foreign User-Agent: %v, want refused", err)
	}
	for i := 0; i < probeMaxRedirects; i++ {
		if err := get("https://ia800000.us.archive.org/x.jpg", caa); err != nil {
			t.Fatalf("redirect hop %d refused: %v", i+1, err)
		}
	}
	if err := get("https://archive.org/download/x.jpg", caa); !errors.Is(err, errProbeRefused) {
		t.Errorf("redirect hop %d: %v, want refused", probeMaxRedirects+1, err)
	}
	if want := probeMaxMusicBrainz + probeMaxCoverArt + probeMaxRedirects; inner.sent != want {
		t.Errorf("sent %d requests, want exactly the %d admitted", inner.sent, want)
	}
}

// Off, the default, the probe sends nothing.
func TestMetadataLiveProbeOffByDefault(t *testing.T) {
	if os.Getenv(probeEnv) == "1" {
		t.Skip("probe is on in this run")
	}
	mb, caa, hops, _ := liveProbeBudget.counts()
	if mb+caa+hops != 0 {
		t.Fatalf("probe sent %d requests while off", mb+caa+hops)
	}
}

// probeSourceAlbumOutcome checks probe case 4: the recording's first
// release's title as the source album either verifies one of the
// recording's releases with that title, or verifies none: release-ambiguous,
// or release-incomplete when the recording's release list reached
// MusicBrainz's linked-entity cap (the recording is kept).
func probeSourceAlbumOutcome(byAlbum musicbrainz.Resolution, rec *musicbrainz.Recording, album string) error {
	switch {
	case byAlbum.Match == musicbrainz.MatchRelease:
		for _, r := range rec.Releases {
			if r.ID == byAlbum.Release.ID() && r.Title == byAlbum.Release.Title() {
				return nil
			}
		}
		return fmt.Errorf("source album: verified a release that is not one of the recording's titled %q", album)
	case byAlbum.Reason == musicbrainz.ReasonReleaseIncomplete:
		if byAlbum.Match != musicbrainz.MatchRecording || byAlbum.Release != nil || byAlbum.Recording == nil || byAlbum.Recording.ID != rec.ID {
			return fmt.Errorf("source album %q: release-incomplete must keep the recording and verify no release", album)
		}
	case byAlbum.Reason != musicbrainz.ReasonReleaseAmbiguous || byAlbum.Release != nil:
		return fmt.Errorf("source album %q: want a verified release, release-ambiguous or release-incomplete", album)
	}
	return nil
}

// Case 4 offline: since release safety (3f4ef800a), a recording whose
// release list reached MusicBrainz's 25-entity cap keeps the recording and
// verifies no release (release-incomplete). The probe accepts that, as it
// accepts release-ambiguous, and still rejects any other outcome.
func TestProbeSourceAlbumOutcome(t *testing.T) {
	rec := &musicbrainz.Recording{ID: probeRecordingID, Releases: []musicbrainz.ReleaseRef{{ID: probeReleaseID, Title: "Album"}}}
	for _, tt := range []struct {
		name string
		res  musicbrainz.Resolution
		ok   bool
	}{
		{"release-ambiguous", musicbrainz.Resolution{Match: musicbrainz.MatchRecording, Reason: musicbrainz.ReasonReleaseAmbiguous, Recording: rec}, true},
		{"release-incomplete", musicbrainz.Resolution{Match: musicbrainz.MatchRecording, Reason: musicbrainz.ReasonReleaseIncomplete, Recording: rec}, true},
		{"release-incomplete without the recording", musicbrainz.Resolution{Match: musicbrainz.MatchNone, Reason: musicbrainz.ReasonReleaseIncomplete}, false},
		{"release-no-match", musicbrainz.Resolution{Match: musicbrainz.MatchRecording, Reason: musicbrainz.ReasonReleaseNoMatch, Recording: rec}, false},
		{"release-unknown", musicbrainz.Resolution{Match: musicbrainz.MatchRecording, Reason: musicbrainz.ReasonReleaseUnknown, Recording: rec}, false},
		{"unassociated", musicbrainz.Resolution{Match: musicbrainz.MatchNone, Reason: musicbrainz.ReasonUnassociated}, false},
	} {
		if err := probeSourceAlbumOutcome(tt.res, rec, "Album"); (err == nil) != tt.ok {
			t.Errorf("%s: err=%v, want ok=%v", tt.name, err, tt.ok)
		}
	}
}
