package musicbrainz

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
)

func TestKnownReleaseIDIsVerifiedRelease(t *testing.T) {
	f := newFakeService(t)
	f.route("/ws/2/release/"+releaseID, route{file: "release-known.json"})
	c := newTestClient(t, f, nil)

	res, err := c.Resolve(context.Background(), Query{ReleaseID: releaseID, Artist: "Example Band", Title: "Example Song"})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if res.Match != MatchRelease || res.Release == nil {
		t.Fatalf("Match = %v, Release = %v; want a verified release", res.Match, res.Release)
	}
	if res.Release.ID() != releaseID || res.Release.Title() != "Example Album" {
		t.Fatalf("release = %q %q", res.Release.ID(), res.Release.Title())
	}
	reqs := f.requests()
	if len(reqs) != 1 {
		t.Fatalf("requests = %d, want 1 (a known ID needs no search)", len(reqs))
	}
	if reqs[0].userAgent != "ddsonic-test/0 (https://example.invalid/ddsonic)" {
		t.Fatalf("User-Agent = %q", reqs[0].userAgent)
	}
}

func TestKnownIDFailuresResolveToNothing(t *testing.T) {
	const otherID = "99999999-9999-4999-8999-999999999999"
	cases := []struct {
		name     string
		q        Query
		routes   map[string]route
		want     Reason
		requests int
	}{
		{"malformed release ID is never sent", Query{ReleaseID: "not-an-id"}, nil, ReasonInvalidID, 0},
		{"malformed recording ID is never sent", Query{RecordingID: "1234"}, nil, ReasonInvalidID, 0},
		{"unknown release ID", Query{ReleaseID: releaseID}, nil, ReasonNotFound, 1},
		{"unknown recording ID", Query{RecordingID: recordingID}, nil, ReasonNotFound, 1},
		{"merged release answers as another ID", Query{ReleaseID: otherID},
			map[string]route{"/ws/2/release/" + otherID: {file: "release-known.json"}}, ReasonStale, 1},
		{"merged recording answers as another ID", Query{RecordingID: otherID},
			map[string]route{"/ws/2/recording/" + otherID: {file: "recording-known.json"}}, ReasonStale, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeService(t)
			for p, r := range tc.routes {
				f.route(p, r)
			}
			res, err := newTestClient(t, f, nil).Resolve(context.Background(), tc.q)
			if err != nil {
				t.Fatalf("Resolve: %v", err)
			}
			if res.Match != MatchNone || res.Reason != tc.want || res.Release != nil || res.Recording != nil {
				t.Fatalf("got %v/%q rel=%v rec=%v, want none/%q", res.Match, res.Reason, res.Release, res.Recording, tc.want)
			}
			if n := len(f.requests()); n != tc.requests {
				t.Fatalf("requests = %d, want %d", n, tc.requests)
			}
		})
	}
}

func TestSpotifySourceIsNeverSent(t *testing.T) {
	f := newFakeService(t)
	res, err := newTestClient(t, f, nil).Resolve(context.Background(),
		Query{Source: "Spotify", Artist: "Example Band", Title: "Example Song", ReleaseID: releaseID})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	if res.Match != MatchNone || res.Reason != ReasonSourceDisabled {
		t.Fatalf("got %v/%q, want none/%q", res.Match, res.Reason, ReasonSourceDisabled)
	}
	if n := len(f.requests()); n != 0 {
		t.Fatalf("requests = %d, want 0", n)
	}
}

func TestKnownRecordingIDVerifiesReleaseOnlyWhenAlbumIsUnique(t *testing.T) {
	cases := []struct {
		name    string
		album   string
		match   Match
		reason  Reason
		release string
	}{
		{"no album: recording only", "", MatchRecording, ReasonReleaseUnknown, ""},
		{"two editions share the album title", "Example Album", MatchRecording, ReasonReleaseAmbiguous, ""},
		{"compilation picked out by its own title", "greatest  EXAMPLES", MatchRelease, ReasonNone, "66666666-6666-4666-8666-666666666666"},
		{"album the recording is not on", "Another Album", MatchRecording, ReasonReleaseNoMatch, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeService(t)
			f.route("/ws/2/recording/"+recordingID, route{file: "recording-known.json"})
			res, err := newTestClient(t, f, nil).Resolve(context.Background(),
				Query{RecordingID: strings.ToUpper(recordingID), Album: tc.album})
			if err != nil {
				t.Fatalf("Resolve: %v", err)
			}
			if res.Match != tc.match || res.Reason != tc.reason {
				t.Fatalf("got %v/%q, want %v/%q", res.Match, res.Reason, tc.match, tc.reason)
			}
			if res.Recording == nil || res.Recording.ID != recordingID || res.Recording.ArtistCredit != "Example Band" {
				t.Fatalf("recording = %+v", res.Recording)
			}
			got := ""
			if res.Release != nil {
				got = res.Release.ID()
			}
			if got != tc.release {
				t.Fatalf("release = %q, want %q", got, tc.release)
			}
		})
	}
}

// recordingWithReleases is a recording lookup reply listing n releases, the
// first titled album and the rest titled after their position. extra is
// spliced into the top-level object (e.g. a "release-count" field).
func recordingWithReleases(n int, album, extra string) []byte {
	var b strings.Builder
	b.WriteString(`{"id": "` + recordingID + `", "title": "Example Song",` + extra + `
  "artist-credit": [{"name": "Example Band", "joinphrase": "", "artist": {"id": "33333333-3333-4333-8333-333333333333", "name": "Example Band"}}],
  "releases": [`)
	for i := 0; i < n; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		title := album
		if i > 0 {
			title = fmt.Sprintf("Edition %d", i)
		}
		fmt.Fprintf(&b, `{"id": "%08d-0000-4000-8000-000000000000", "title": %q, "status": "Official"}`, i+1, title)
	}
	b.WriteString("]}")
	return []byte(b.String())
}

// MusicBrainz caps a lookup's linked entities at 25, so a recording listing
// 25 releases may have more: one title among them is not a unique edition.
func TestKnownRecordingIDDeclinesReleaseFromCappedList(t *testing.T) {
	cases := []struct {
		name    string
		n       int
		extra   string
		match   Match
		reason  Reason
		release string
	}{
		{"24 releases are the whole list", 24, "", MatchRelease, ReasonNone, "00000001-0000-4000-8000-000000000000"},
		{"25 releases may be truncated", 25, "", MatchRecording, ReasonReleaseIncomplete, ""},
		{"25 releases with a count of 25 are complete", 25, `"release-count": 25,`, MatchRelease, ReasonNone, "00000001-0000-4000-8000-000000000000"},
		{"25 releases with a larger count are truncated", 25, `"release-count": 40,`, MatchRecording, ReasonReleaseIncomplete, ""},
		{"a count above the list is truncated", 3, `"release-count": 4,`, MatchRecording, ReasonReleaseIncomplete, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeService(t)
			f.route("/ws/2/recording/"+recordingID, route{body: recordingWithReleases(tc.n, "Example Album", tc.extra)})
			res, err := newTestClient(t, f, nil).Resolve(context.Background(),
				Query{RecordingID: recordingID, Album: "Example Album"})
			if err != nil {
				t.Fatalf("Resolve: %v", err)
			}
			if res.Match != tc.match || res.Reason != tc.reason {
				t.Fatalf("got %v/%q, want %v/%q", res.Match, res.Reason, tc.match, tc.reason)
			}
			if res.Recording == nil || res.Recording.ID != recordingID {
				t.Fatalf("recording = %+v, want the resolved recording kept", res.Recording)
			}
			got := ""
			if res.Release != nil {
				got = res.Release.ID()
			}
			if got != tc.release {
				t.Fatalf("release = %q, want %q", got, tc.release)
			}
		})
	}
}

// A source naming both a recording and a release is believed only when the
// recording's own release list shows it on that release; otherwise neither
// is presented, so the release's cover is never offered for that recording.
func TestKnownRecordingAndReleaseIDsMustBeAssociated(t *testing.T) {
	onRelease := bytes.Replace(recordingWithReleases(25, "Other Album", ""),
		[]byte("00000001-0000-4000-8000-000000000000"), []byte(releaseID), 1)
	cases := []struct {
		name      string
		recording route
		match     Match
		reason    Reason
	}{
		{"recording lists the release", route{file: "recording-known.json"}, MatchRelease, ReasonNone},
		{"capped list that still names the release", route{body: onRelease}, MatchRelease, ReasonNone},
		{"recording not on the release", route{body: recordingWithReleases(2, "Example Album", "")}, MatchNone, ReasonUnassociated},
		{"capped list without the release", route{body: recordingWithReleases(25, "Example Album", "")}, MatchNone, ReasonUnassociated},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeService(t)
			f.route("/ws/2/release/"+releaseID, route{file: "release-known.json"})
			f.route("/ws/2/recording/"+recordingID, tc.recording)
			res, err := newTestClient(t, f, nil).Resolve(context.Background(),
				Query{ReleaseID: releaseID, RecordingID: recordingID, Album: "Example Album"})
			if err != nil {
				t.Fatalf("Resolve: %v", err)
			}
			if res.Match != tc.match || res.Reason != tc.reason {
				t.Fatalf("got %v/%q, want %v/%q", res.Match, res.Reason, tc.match, tc.reason)
			}
			if tc.match == MatchNone {
				if res.Release != nil || res.Recording != nil {
					t.Fatalf("rel=%v rec=%+v, want neither presented", res.Release, res.Recording)
				}
				return
			}
			if res.Release == nil || res.Release.ID() != releaseID || res.Recording == nil || res.Recording.ID != recordingID {
				t.Fatalf("rel=%v rec=%+v, want both presented", res.Release, res.Recording)
			}
		})
	}
}
