package musicbrainz

import (
	"bytes"
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
)

// Release groups, releases and recordings of the album fixtures (testdata/rg-*,
// rec-on-group-*, recording-* and release-dark.json). All synthetic.
const (
	groupDark       = "c0000000-0000-4000-8000-000000000001" // "Dark Example", Example Band
	groupDarkLive   = "c0000000-0000-4000-8000-000000000002"
	groupGreatest   = "c0000000-0000-4000-8000-000000000004"
	groupJazz       = "c0000000-0000-4000-8000-000000000011"
	groupPerformers = "c0000000-0000-4000-8000-000000000024"
	recClock        = "c2000000-0000-4000-8000-000000000001"
	relDarkEdition  = "c1000000-0000-4000-8000-000000000002"
	relDarkOriginal = "c1000000-0000-4000-8000-000000000001"
)

// albumRoutes serves a release-group search and a recording search reply.
func albumRoutes(f *fakeService, groups, recordings string) {
	if groups != "" {
		f.route("/ws/2/release-group", route{file: groups})
	}
	if recordings != "" {
		f.route("/ws/2/recording", route{file: recordings})
	}
}

func groupID(res Resolution) string {
	if res.ReleaseGroup == nil {
		return ""
	}
	return res.ReleaseGroup.ID()
}

// TestResolveAlbumByArtistTitleAndAlbum covers the text path: artist, track
// and album must all be given, the album must name exactly one release group
// by that artist, and the track must be confirmed on that group.
func TestResolveAlbumByArtistTitleAndAlbum(t *testing.T) {
	cases := []struct {
		name       string
		groups     string
		recordings string
		q          Query
		match      Match
		reason     Reason
		group      string
		requests   int
	}{
		{"strong popular match, any edition", "rg-search-strong.json", "rec-on-group-strong.json",
			Query{Source: "radio", Artist: "Example Band", Title: "Clock Song", Album: "Dark Example"},
			MatchReleaseGroup, ReasonNone, groupDark, 2},
		{"formatting folds as in Resolve", "rg-search-strong.json", "rec-on-group-strong.json",
			Query{Source: "radio", Artist: "example  band", Title: "CLOCK SONG", Album: "dark example"},
			MatchReleaseGroup, ReasonNone, groupDark, 2},
		{"track not confirmed on the album", "rg-search-strong.json", "rec-on-group-other.json",
			Query{Source: "radio", Artist: "Example Band", Title: "Clock Song", Album: "Dark Example"},
			MatchNone, ReasonNotOnAlbum, "", 2},
		{"track title is not folded to a similar one", "rg-search-strong.json", "rec-on-group-strong.json",
			Query{Source: "radio", Artist: "Example Band", Title: "Clock Song (Live)", Album: "Dark Example"},
			MatchNone, ReasonNotOnAlbum, "", 2},
		{"another album title is not folded to this one", "rg-search-strong.json", "",
			Query{Source: "radio", Artist: "Example Band", Title: "Clock Song", Album: "Dark Example Tribute"},
			MatchNone, ReasonNoMatch, "", 1},
		{"jazz album named by several release groups", "rg-search-jazz-ambiguous.json", "",
			Query{Source: "radio", Artist: "Example Quintet", Title: "So Example", Album: "Kind of Example"},
			MatchNone, ReasonAmbiguous, "", 1},
		{"jazz album named by one release group", "rg-search-jazz-unique.json", "rec-on-group-jazz.json",
			Query{Source: "radio", Artist: "Example Quintet", Title: "So Example", Album: "Kind of Example"},
			MatchReleaseGroup, ReasonNone, groupJazz, 2},
		{"classical: composer and title name several recordings", "rg-search-classical-ambiguous.json", "",
			Query{Source: "radio", Artist: "Gustav Example", Title: "Symphony No. 1: III. Adagio", Album: "Symphonies 1 & 2"},
			MatchNone, ReasonAmbiguous, "", 1},
		{"classical: performers and album name one recording", "rg-search-classical-performer.json", "rec-on-group-classical.json",
			Query{Source: "radio", Artist: "Example Philharmonic, Anna Example", Title: "Symphony No. 1: III. Adagio", Album: "Symphonies 1 & 2"},
			MatchReleaseGroup, ReasonNone, groupPerformers, 2},
		{"classical: the composer is not the recording's artist", "rg-search-classical-composer.json", "rec-on-group-composer.json",
			Query{Source: "radio", Artist: "Gustav Example", Title: "Lied I", Album: "Example Lieder"},
			MatchNone, ReasonNotOnAlbum, "", 2},
		{"search reply may leave out another exact album", "rg-search-incomplete.json", "",
			Query{Source: "radio", Artist: "Example Band", Title: "Clock Song", Album: "Dark Example"},
			MatchNone, ReasonSearchIncomplete, "", 1},
		{"no such album", "", "",
			Query{Source: "radio", Artist: "Example Band", Title: "Clock Song", Album: "Dark Example"},
			MatchNone, ReasonNoMatch, "", 1},
		{"unqualified artist and title", "", "",
			Query{Source: "radio", Artist: "Example Band", Title: "Clock Song"},
			MatchNone, ReasonMissingInput, "", 0},
		{"album without a track title", "", "",
			Query{Source: "radio", Artist: "Example Band", Album: "Dark Example"},
			MatchNone, ReasonMissingInput, "", 0},
		{"album without an artist", "", "",
			Query{Source: "radio", Title: "Clock Song", Album: "Dark Example"},
			MatchNone, ReasonMissingInput, "", 0},
		{"disabled source sends nothing", "rg-search-strong.json", "rec-on-group-strong.json",
			Query{Source: "spotify", Artist: "Example Band", Title: "Clock Song", Album: "Dark Example"},
			MatchNone, ReasonSourceDisabled, "", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeService(t)
			albumRoutes(f, tc.groups, tc.recordings)
			res, err := newTestClient(t, f, nil).ResolveAlbum(context.Background(), tc.q)
			if err != nil {
				t.Fatalf("ResolveAlbum: %v", err)
			}
			if res.Match != tc.match || res.Reason != tc.reason || groupID(res) != tc.group {
				t.Fatalf("got %v/%q group=%q, want %v/%q group=%q", res.Match, res.Reason, groupID(res), tc.match, tc.reason, tc.group)
			}
			if res.Release != nil || res.Recording != nil {
				t.Fatalf("text path claimed a release or recording: %+v", res)
			}
			if got := len(f.requests()); got != tc.requests {
				t.Fatalf("%d requests, want %d", got, tc.requests)
			}
		})
	}
}

func TestResolveAlbumSearchQueries(t *testing.T) {
	f := newFakeService(t)
	albumRoutes(f, "rg-search-strong.json", "rec-on-group-strong.json")
	if _, err := newTestClient(t, f, nil).ResolveAlbum(context.Background(),
		Query{Source: "radio", Artist: `Example "Band"`, Title: "Clock Song", Album: "Dark Example"}); err != nil {
		t.Fatal(err)
	}
	hits := f.requests()
	if len(hits) != 1 {
		// The quoted artist matches no credit, so only the group search is sent.
		t.Fatalf("%d requests, want 1", len(hits))
	}
	q, _ := url.ParseQuery(hits[0].query)
	if hits[0].path != "/ws/2/release-group" || q.Get("query") != `releasegroup:"Dark Example" AND artist:"Example \"Band\""` ||
		q.Get("limit") != "25" || q.Get("fmt") != "json" {
		t.Fatalf("group search = %s?%s", hits[0].path, hits[0].query)
	}

	f = newFakeService(t)
	albumRoutes(f, "rg-search-strong.json", "rec-on-group-strong.json")
	if _, err := newTestClient(t, f, nil).ResolveAlbum(context.Background(),
		Query{Source: "radio", Artist: "Example Band", Title: "Clock Song", Album: "Dark Example"}); err != nil {
		t.Fatal(err)
	}
	hits = f.requests()
	q, _ = url.ParseQuery(hits[1].query)
	if hits[1].path != "/ws/2/recording" || q.Get("query") != `recording:"Clock Song" AND artist:"Example Band" AND rgid:`+groupDark {
		t.Fatalf("recording search = %s?%s", hits[1].path, hits[1].query)
	}
	for _, h := range hits {
		if strings.Contains(h.query, "radio") {
			t.Fatalf("the source label was sent: %s", h.query)
		}
	}
}

// TestResolveAlbumByIDs covers source IDs: a confirmed release names its
// group; a recording with an album names a group only when its complete
// release list, narrowed by the album, lies in exactly one group, so
// editions of one album agree and an album and a compilation do not. A
// recording without an album takes the representative convention
// (representative_test.go).
func TestResolveAlbumByIDs(t *testing.T) {
	cases := []struct {
		name     string
		routes   map[string]string
		q        Query
		match    Match
		reason   Reason
		group    string
		release  string
		recorded bool
	}{
		{"confirmed release names its group", map[string]string{"/ws/2/release/" + relDarkEdition: "release-dark.json"},
			Query{ReleaseID: relDarkEdition}, MatchRelease, ReasonNone, groupDark, relDarkEdition, false},
		{"release and a recording not on it", map[string]string{
			"/ws/2/release/" + relDarkEdition: "release-dark.json", "/ws/2/recording/" + recClock: "recording-truncated.json"},
			Query{ReleaseID: relDarkEdition, RecordingID: recClock}, MatchNone, ReasonUnassociated, "", "", false},
		{"missing release", nil, Query{ReleaseID: relDarkEdition}, MatchNone, ReasonNotFound, "", "", false},
		{"editions of one album agree", map[string]string{"/ws/2/recording/" + recClock: "recording-editions.json"},
			Query{RecordingID: recClock, Album: "Dark Example"}, MatchRecording, ReasonNone, groupDark, "", true},
		{"two studio albums without an album", map[string]string{"/ws/2/release": "browse-two-studios.json"},
			Query{RecordingID: recClock}, MatchNone, ReasonReleaseAmbiguous, "", "", false},
		{"the compilation when the album names it", map[string]string{"/ws/2/recording/" + recClock: "recording-editions.json"},
			Query{RecordingID: recClock, Album: "Greatest Examples"}, MatchRecording, ReasonNone, groupGreatest, "", true},
		{"album the recording is not on", map[string]string{"/ws/2/recording/" + recClock: "recording-editions.json"},
			Query{RecordingID: recClock, Album: "Other Example"}, MatchRecording, ReasonReleaseNoMatch, "", "", true},
		{"recording on one album only", map[string]string{"/ws/2/release": "browse-editions.json"},
			Query{RecordingID: recClock}, MatchReleaseGroup, ReasonNone, groupDark, "", false},
		{"two albums share the title", map[string]string{"/ws/2/recording/" + recClock: "recording-shared-title.json"},
			Query{RecordingID: recClock, Album: "Dark Example"}, MatchRecording, ReasonReleaseAmbiguous, "", "", true},
		{"truncated release list", map[string]string{"/ws/2/recording/" + recClock: "recording-truncated.json"},
			Query{RecordingID: recClock, Album: "Dark Example"}, MatchRecording, ReasonReleaseIncomplete, "", "", true},
		{"invalid ID is never sent", nil, Query{RecordingID: "not-an-id", Artist: "Example Band", Title: "Clock Song", Album: "Dark Example"},
			MatchNone, ReasonInvalidID, "", "", false},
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
			rel := ""
			if res.Release != nil {
				rel = res.Release.ID()
			}
			if res.Match != tc.match || res.Reason != tc.reason || groupID(res) != tc.group || rel != tc.release || (res.Recording != nil) != tc.recorded {
				t.Fatalf("got %v/%q group=%q release=%q recording=%v", res.Match, res.Reason, groupID(res), rel, res.Recording != nil)
			}
			for _, h := range f.requests() {
				if strings.Contains(h.path, "release-group") || strings.Contains(h.query, "query=") {
					t.Fatalf("an ID query fell back to a search: %s?%s", h.path, h.query)
				}
			}
		})
	}
}

// TestResolveUnchangedByAlbumResolution pins the Local path: Resolve never
// names a release group, and editions of one album stay release-ambiguous.
func TestResolveUnchangedByAlbumResolution(t *testing.T) {
	f := newFakeService(t)
	f.route("/ws/2/recording/"+recClock, route{file: "recording-editions.json"})
	f.route("/ws/2/release/"+relDarkEdition, route{file: "release-dark.json"})
	c := newTestClient(t, f, nil)
	res, err := c.Resolve(context.Background(), Query{Source: "local", RecordingID: recClock, Album: "Dark Example"})
	if err != nil || res.Match != MatchRecording || res.Reason != ReasonReleaseAmbiguous || res.Release != nil || res.ReleaseGroup != nil {
		t.Fatalf("Resolve by recording = %+v, %v", res, err)
	}
	res, err = c.Resolve(context.Background(), Query{Source: "local", ReleaseID: relDarkEdition})
	if err != nil || res.Match != MatchRelease || res.Release.ID() != relDarkEdition || res.ReleaseGroup != nil {
		t.Fatalf("Resolve by release = %+v, %v", res, err)
	}
}

func TestReleaseGroupFrontCover(t *testing.T) {
	f := newFakeService(t)
	albumRoutes(f, "rg-search-strong.json", "rec-on-group-strong.json")
	c := newTestClient(t, f, nil)
	res, err := c.ResolveAlbum(context.Background(), Query{Source: "radio", Artist: "Example Band", Title: "Clock Song", Album: "Dark Example"})
	if err != nil || res.ReleaseGroup == nil {
		t.Fatalf("ResolveAlbum: %+v %v", res, err)
	}
	if res.ReleaseGroup.Title() != "Dark Example" {
		t.Fatalf("group title = %q", res.ReleaseGroup.Title())
	}
	f.route("/caa/release-group/"+groupDark+"/front-500", route{status: 307, headers: map[string]string{"Location": "/img/group.png"}})
	f.route("/img/group.png", route{body: fakePNG, ctype: "image/png"})
	img, err := c.ReleaseGroupFrontCover(context.Background(), res.ReleaseGroup)
	if err != nil {
		t.Fatalf("ReleaseGroupFrontCover: %v", err)
	}
	if img.ReleaseGroupID != groupDark || img.ReleaseID != "" || img.ContentType != "image/png" || !bytes.Equal(img.Data, fakePNG) {
		t.Fatalf("image = %q %q %s %d bytes", img.ReleaseGroupID, img.ReleaseID, img.ContentType, len(img.Data))
	}

	before := len(f.requests())
	if _, err := c.ReleaseGroupFrontCover(context.Background(), nil); !errors.Is(err, ErrUnverifiedReleaseGroup) {
		t.Fatalf("nil group: %v", err)
	}
	if _, err := c.ReleaseGroupFrontCover(context.Background(), &VerifiedReleaseGroup{}); !errors.Is(err, ErrUnverifiedReleaseGroup) {
		t.Fatalf("zero group: %v", err)
	}
	if len(f.requests()) != before {
		t.Fatal("an unverified group was sent")
	}
	f.route("/caa/release-group/"+groupDark+"/front-500", route{status: 404})
	if _, err := c.ReleaseGroupFrontCover(context.Background(), res.ReleaseGroup); !errors.Is(err, ErrNoFrontCover) {
		t.Fatalf("missing cover: %v", err)
	}
}

// TestAlbumResolverInSession reuses Session's identity, admission and cache
// for album lookups: a repeated Query is answered from memory.
func TestAlbumResolverInSession(t *testing.T) {
	f := newFakeService(t)
	albumRoutes(f, "rg-search-strong.json", "rec-on-group-strong.json")
	c := newTestClient(t, f, nil)
	got := make(chan Result, 2)
	s, err := NewSession(SessionConfig{Resolver: c.AlbumResolver(), Deliver: func(r Result) { got <- r }, Enabled: func() bool { return true }})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	q := Query{Source: "radio", Artist: "Example Band", Title: "Clock Song", Album: "Dark Example"}
	for i := 0; i < 2; i++ {
		s.Stop()
		s.Request(q)
		r := <-got
		if !s.Admit(r) || r.Err != nil || groupID(r.Resolution) != groupDark {
			t.Fatalf("round %d: %+v", i, r)
		}
	}
	if n := len(f.requests()); n != 2 {
		t.Fatalf("%d requests, want 2 (second answer from the cache)", n)
	}
}

// Representative art never comes from a release the resolver did not
// confirm: the release's own path stays on FrontCover.
func TestReleaseGroupIsNotARelease(t *testing.T) {
	f := newFakeService(t)
	f.route("/ws/2/release", route{file: "browse-editions.json"})
	res, err := newTestClient(t, f, nil).ResolveAlbum(context.Background(), Query{RecordingID: recClock})
	if err != nil || res.ReleaseGroup == nil || res.Release != nil {
		t.Fatalf("%+v %v", res, err)
	}
	if res.ReleaseGroup.ID() == relDarkOriginal {
		t.Fatal("group carries a release ID")
	}
}

// TestResolveAlbumSharedCreditVeto: on the text path, uniqueness is decided
// over every same-title release group the station's artist could be on — a
// wider credit that names the artist, a credit the artist line names, any
// compilation, or another group told apart only by disambiguation. Any second
// plausible group falls back, and the winner still needs the exact credit.
func TestResolveAlbumSharedCreditVeto(t *testing.T) {
	const combined = "Gustav Example; Example Philharmonic, Anna Example"
	cases := []struct {
		name       string
		groups     string
		artist     string
		title      string
		album      string
		reason     Reason
		candidates int
	}{
		{"composer-only group among composer-and-performer groups", "rg-search-classical-shared.json",
			"Gustav Example", "Adagio", "Symphony No. 2", ReasonAmbiguous, 3},
		{"full classical credit beside a composer-only group", "rg-search-classical-combined.json",
			combined, "Adagio", "Symphony No. 2", ReasonAmbiguous, 2},
		{"artist beside artist & guest", "rg-search-popular-guest.json",
			"Example Band", "Clock Song", "Dark Example", ReasonAmbiguous, 2},
		{"only a wider credit names the album", "rg-search-wider-only.json",
			"Example Band", "Clock Song", "Dark Example", ReasonNoMatch, 1},
		{"various artists compilation with the title", "rg-search-va-compilation.json",
			"Example Band", "Clock Song", "Dark Example", ReasonAmbiguous, 2},
		{"another artist's compilation with the title", "rg-search-other-compilation.json",
			"Example Band", "Clock Song", "Dark Example", ReasonAmbiguous, 2},
		{"same artist, told apart only by disambiguation", "rg-search-disambiguation.json",
			"Example Band", "Clock Song", "Dark Example", ReasonAmbiguous, 2},
		{"reply without a count", "rg-search-no-count.json",
			"Example Band", "Clock Song", "Dark Example", ReasonSearchIncomplete, 1},
		{"a malformed exact group still competes", "rg-search-bad-id.json",
			"Example Band", "Clock Song", "Dark Example", ReasonAmbiguous, 2},
		{"a malformed exact group alone is unusable", "rg-search-bad-id-only.json",
			"Example Band", "Clock Song", "Dark Example", ReasonGroupUnknown, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeService(t)
			albumRoutes(f, tc.groups, "rec-on-group-strong.json")
			res, err := newTestClient(t, f, nil).ResolveAlbum(context.Background(),
				Query{Source: "radio", Artist: tc.artist, Title: tc.title, Album: tc.album})
			if err != nil {
				t.Fatalf("ResolveAlbum: %v", err)
			}
			if res.Match != MatchNone || res.Reason != tc.reason || res.ReleaseGroup != nil || res.Candidates != tc.candidates {
				t.Fatalf("got %v/%q group=%q candidates=%d, want none/%q candidates=%d",
					res.Match, res.Reason, groupID(res), res.Candidates, tc.reason, tc.candidates)
			}
			if n := len(f.requests()); n != 1 {
				t.Fatalf("%d requests, want 1: the track search is sent only for one album", n)
			}
		})
	}
}

// TestResolveAlbumVetoKeepsIDPaths: trusted identifiers never consult the
// album search, so a shared title elsewhere does not affect them.
func TestResolveAlbumVetoKeepsIDPaths(t *testing.T) {
	f := newFakeService(t)
	albumRoutes(f, "rg-search-popular-guest.json", "")
	f.route("/ws/2/release/"+relDarkEdition, route{file: "release-dark.json"})
	f.route("/ws/2/recording/"+recClock, route{file: "recording-one-group.json"})
	c := newTestClient(t, f, nil)
	for _, q := range []Query{
		{ReleaseID: relDarkEdition, Artist: "Example Band", Title: "Clock Song", Album: "Dark Example"},
		{RecordingID: recClock, Artist: "Example Band", Title: "Clock Song", Album: "Dark Example"},
	} {
		res, err := c.ResolveAlbum(context.Background(), q)
		if err != nil || groupID(res) != groupDark || res.Reason != ReasonNone {
			t.Fatalf("%+v: %+v %v", q, res, err)
		}
	}
	for _, h := range f.requests() {
		if h.path == "/ws/2/release-group" {
			t.Fatal("an ID query sent the album search")
		}
	}
}
