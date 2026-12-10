package musicbrainz

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"
)

const (
	groupLight = "c0000000-0000-4000-8000-000000000006"
)

// TestResolveAlbumByReleaseGroupID covers a source's release-group ID: the
// service must confirm it, as itself, and a release named beside it must be
// in it. Nothing falls back to a search.
func TestResolveAlbumByReleaseGroupID(t *testing.T) {
	cases := []struct {
		name   string
		routes map[string]string
		q      Query
		match  Match
		reason Reason
		group  string
	}{
		{"confirmed group", map[string]string{"/ws/2/release-group/" + groupDark: "rg-dark.json"},
			Query{Source: "radio", ReleaseGroupID: strings.ToUpper(groupDark)}, MatchReleaseGroup, ReasonNone, groupDark},
		{"missing group", nil, Query{Source: "radio", ReleaseGroupID: groupDark}, MatchNone, ReasonNotFound, ""},
		{"merged group answers as another", map[string]string{"/ws/2/release-group/" + groupLight: "rg-dark.json"},
			Query{Source: "radio", ReleaseGroupID: groupLight}, MatchNone, ReasonStale, ""},
		{"invalid group ID is never sent", nil, Query{Source: "radio", ReleaseGroupID: "nope", Artist: "Example Band", Title: "Clock Song", Album: "Dark Example"},
			MatchNone, ReasonInvalidID, ""},
		{"release in the named group", map[string]string{"/ws/2/release/" + relDarkEdition: "release-dark.json"},
			Query{Source: "radio", ReleaseID: relDarkEdition, ReleaseGroupID: groupDark}, MatchRelease, ReasonNone, groupDark},
		{"release in another group", map[string]string{"/ws/2/release/" + relDarkEdition: "release-dark.json"},
			Query{Source: "radio", ReleaseID: relDarkEdition, ReleaseGroupID: groupLight}, MatchNone, ReasonUnassociated, ""},
		{"disabled source sends nothing", nil, Query{Source: "spotify", ReleaseGroupID: groupDark}, MatchNone, ReasonSourceDisabled, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeService(t)
			for p, file := range tc.routes {
				f.route(p, route{file: file})
			}
			res, err := newTestClient(t, f, nil).ResolveAlbum(context.Background(), tc.q)
			if err != nil {
				t.Fatalf("ResolveAlbum: %v", err)
			}
			if res.Match != tc.match || res.Reason != tc.reason || groupID(res) != tc.group {
				t.Fatalf("got %v/%q group=%q", res.Match, res.Reason, groupID(res))
			}
			if !res.Definitive() != (tc.group == "") {
				t.Fatalf("Definitive() = %v for group %q", res.Definitive(), tc.group)
			}
			for _, h := range f.requests() {
				if strings.Contains(h.query, "query=") {
					t.Fatalf("an ID query fell back to a search: %s?%s", h.path, h.query)
				}
			}
			if tc.reason == ReasonInvalidID || tc.reason == ReasonSourceDisabled {
				if n := len(f.requests()); n != 0 {
					t.Fatalf("%d requests sent", n)
				}
			}
		})
	}
}

// TestRepresentativeAlbumOfRecording covers the approved representative
// album convention for a recording identified by artist and title alone:
// one bounded browse of its releases, accepted only when complete, and one
// original studio album (or one group) among compilation, single and EP
// appearances. Anything else is ambiguous or incomplete.
func TestRepresentativeAlbumOfRecording(t *testing.T) {
	cases := []struct {
		name   string
		file   string
		match  Match
		reason Reason
		group  string
	}{
		{"editions of one album", "browse-editions.json", MatchReleaseGroup, ReasonNone, groupDark},
		{"studio album among compilations and a single", "browse-studio-appearances.json", MatchReleaseGroup, ReasonNone, groupDark},
		{"two original studio albums", "browse-two-studios.json", MatchNone, ReasonReleaseAmbiguous, ""},
		{"studio and live album", "browse-studio-live.json", MatchNone, ReasonReleaseAmbiguous, ""},
		{"a group of unknown type competes", "browse-studio-untyped.json", MatchNone, ReasonReleaseAmbiguous, ""},
		{"only appearances, no studio album", "browse-appearances-only.json", MatchNone, ReasonReleaseAmbiguous, ""},
		{"more releases than the reply holds", "browse-incomplete.json", MatchNone, ReasonReleaseIncomplete, ""},
		{"no count: completeness unknown", "browse-no-count.json", MatchNone, ReasonReleaseIncomplete, ""},
		{"no releases", "browse-empty.json", MatchNone, ReasonReleaseNoMatch, ""},
		{"a group without a usable ID", "browse-bad-group.json", MatchNone, ReasonGroupUnknown, ""},
		// A sole group is the album only when it is an original studio
		// album: uniqueness alone promotes no other type (review F1).
		{"sole single", "browse-sole-single.json", MatchNone, ReasonNoStudioAlbum, ""},
		{"sole EP", "browse-sole-ep.json", MatchNone, ReasonNoStudioAlbum, ""},
		{"sole compilation", "browse-sole-compilation.json", MatchNone, ReasonNoStudioAlbum, ""},
		{"sole live album", "browse-sole-live.json", MatchNone, ReasonNoStudioAlbum, ""},
		{"sole remix album", "browse-sole-remix.json", MatchNone, ReasonNoStudioAlbum, ""},
		{"sole group of unknown type", "browse-sole-untyped.json", MatchNone, ReasonNoStudioAlbum, ""},
		{"sole group of another type", "browse-sole-other.json", MatchNone, ReasonNoStudioAlbum, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeService(t)
			f.route("/ws/2/release", route{file: tc.file})
			res, err := newTestClient(t, f, nil).ResolveAlbum(context.Background(), Query{Source: "radio", RecordingID: recClock})
			if err != nil {
				t.Fatalf("ResolveAlbum: %v", err)
			}
			if res.Match != tc.match || res.Reason != tc.reason || groupID(res) != tc.group {
				t.Fatalf("got %v/%q group=%q", res.Match, res.Reason, groupID(res))
			}
			if res.Definitive() {
				t.Fatal("a representative album is not definitive")
			}
			hits := f.requests()
			if len(hits) != 1 || hits[0].path != "/ws/2/release" {
				t.Fatalf("requests = %+v, want one release browse", hits)
			}
			q, _ := url.ParseQuery(hits[0].query)
			if q.Get("recording") != recClock || q.Get("inc") != "release-groups" || q.Get("limit") != "100" || q.Get("offset") != "" || q.Get("fmt") != "json" {
				t.Fatalf("browse query = %q", hits[0].query)
			}
		})
	}
}

// TestRepresentativeRecordingFromSearch covers the evidence Resolve's
// artist/title search leaves for the representative album: exactly one
// recording matching exactly and naming no version the title does not,
// from a reply that holds every match. Resolve's own answer is unchanged.
func TestRepresentativeRecordingFromSearch(t *testing.T) {
	cases := []struct {
		name    string
		file    string
		title   string
		id      string
		reason  Reason
		resolve Reason // Resolve's own reason, unchanged
		artist  string // "": Example Band
	}{
		{"studio recording beside a live one", "search-studio-live.json", "Hall Song", recordingID, ReasonNone, ReasonAmbiguous, ""},
		{"two plain recordings", "search-duplicates.json", "Twin Song", "", ReasonAmbiguous, ReasonAmbiguous, ""},
		{"only a live version", "search-live-only.json", "Hall Song", "", ReasonVersionConflict, ReasonVersionConflict, ""},
		{"reply leaves matches out", "search-rep-incomplete.json", "Hall Song", "", ReasonSearchIncomplete, ReasonAmbiguous, ""},
		{"reply without a count", "search-rep-no-count.json", "Hall Song", "", ReasonSearchIncomplete, ReasonAmbiguous, ""},
		{"no exact match", "search-studio-live.json", "Other Song", "", ReasonNoMatch, ReasonNoMatch, ""},
		{"jazz: studio and club recordings, neither marked", "search-rep-jazz.json", "So Example", "", ReasonAmbiguous, ReasonAmbiguous, "Example Quintet"},
		{"classical: composer named, performers credited", "search-rep-classical.json", "Symphony No. 1: III. Adagio", "", ReasonNoMatch, ReasonNoMatch, "Gustav Example"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeService(t)
			f.route("/ws/2/recording", route{file: tc.file})
			artist := tc.artist
			if artist == "" {
				artist = "Example Band"
			}
			res, err := newTestClient(t, f, nil).Resolve(context.Background(), Query{Source: "radio", Artist: artist, Title: tc.title})
			if err != nil {
				t.Fatalf("Resolve: %v", err)
			}
			if res.Reason != tc.resolve {
				t.Fatalf("Resolve reason = %q, want %q", res.Reason, tc.resolve)
			}
			id, reason := res.RepresentativeRecording()
			if id != tc.id || reason != tc.reason {
				t.Fatalf("RepresentativeRecording() = %q, %q; want %q, %q", id, reason, tc.id, tc.reason)
			}
		})
	}
	// ID paths leave no representative evidence.
	var res Resolution
	if id, reason := res.RepresentativeRecording(); id != "" || reason != ReasonMissingInput {
		t.Fatalf("zero Resolution: %q, %q", id, reason)
	}
}

// FailureCategory names a lookup failure in fixed words, never with the
// request's address or the song it carried.
func TestFailureCategory(t *testing.T) {
	cases := []struct {
		name  string
		route route
		mod   func(*Config)
		want  string
	}{
		{"throttled", route{status: 503, headers: map[string]string{"Retry-After": "0"}}, nil, "service throttled or unavailable"},
		{"rate limited", route{status: 429, headers: map[string]string{"Retry-After": "0"}}, nil, "service throttled or unavailable"},
		{"server error", route{status: 500}, nil, "service error"},
		{"undecodable reply", route{body: []byte("{")}, nil, "invalid reply"},
		{"oversized reply", route{body: []byte(`{"count": 0, "recordings": []}`)}, func(c *Config) { c.MaxResponseBytes = 4 }, "response too large"},
		{"timeout", route{body: []byte(`{}`), delay: 200 * time.Millisecond}, func(c *Config) { c.RequestTimeout = 20 * time.Millisecond }, "timeout"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeService(t)
			f.route("/ws/2/recording", tc.route)
			_, err := newTestClient(t, f, tc.mod).Resolve(context.Background(), Query{Source: "radio", Artist: "Example Band", Title: "Clock Song"})
			if err == nil {
				t.Fatal("no error")
			}
			if got := FailureCategory(err); got != tc.want {
				t.Fatalf("FailureCategory(%v) = %q, want %q", err, got, tc.want)
			}
		})
	}
	t.Run("network", func(t *testing.T) {
		f := newFakeService(t)
		c := newTestClient(t, f, nil)
		f.srv.Close()
		_, err := c.Resolve(context.Background(), Query{Source: "radio", Artist: "Example Band", Title: "Clock Song"})
		if got := FailureCategory(err); got != "network failure" {
			t.Fatalf("FailureCategory(%v) = %q", err, got)
		}
	})
	if got := FailureCategory(context.Canceled); got != "cancelled" {
		t.Fatalf("cancelled: %q", got)
	}
}
