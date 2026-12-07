package musicbrainz

import (
	"context"
	"net/url"
	"testing"
)

func TestSearchResolvesConservatively(t *testing.T) {
	const (
		rec1 = "11111111-1111-4111-8111-111111111111"
		recD = "dddddddd-dddd-4ddd-8ddd-dddddddddddd"
		rel1 = "22222222-2222-4222-8222-222222222222"
		relE = "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee"
	)
	cases := []struct {
		name       string
		fixture    string
		q          Query
		match      Match
		reason     Reason
		recording  string
		release    string
		candidates int
	}{
		{"formatting differences are exact", "search-formatted.json",
			Query{Artist: "the  example band", Title: "DON'T STOP EXAMPLE"}, MatchRecording, ReasonReleaseUnknown, rec1, "", 1},
		{"artist sort name", "search-formatted.json",
			Query{Artist: "Example Band, The", Title: "Don't Stop Example", Album: "First Light"}, MatchRelease, ReasonNone, rec1, rel1, 1},
		{"artist alias", "search-formatted.json",
			Query{Artist: "Example Band Collective", Title: "Don’t Stop Example"}, MatchRecording, ReasonReleaseUnknown, rec1, "", 1},
		{"different artist", "search-formatted.json",
			Query{Artist: "Example", Title: "Don't Stop Example"}, MatchNone, ReasonNoMatch, "", "", 0},
		{"remaster suffix is not stripped", "search-studio-live.json",
			Query{Artist: "Example Band", Title: "Hall Song - 2011 Remaster"}, MatchNone, ReasonNoMatch, "", "", 0},
		{"duplicate recordings are ambiguous", "search-duplicates.json",
			Query{Artist: "Example Band", Title: "Twin Song"}, MatchNone, ReasonAmbiguous, "", "", 2},
		{"duplicates with an album neither is on", "search-duplicates.json",
			Query{Artist: "Example Band", Title: "Twin Song", Album: "Missing"}, MatchNone, ReasonAmbiguous, "", "", 2},
		{"album picks one duplicate", "search-duplicates.json",
			Query{Artist: "Example Band", Title: "Twin Song", Album: "Twin Album"}, MatchRelease, ReasonNone, rec1, rel1, 2},
		{"studio and live with no album", "search-studio-live.json",
			Query{Artist: "Example Band", Title: "Hall Song"}, MatchNone, ReasonAmbiguous, "", "", 2},
		{"studio album picks studio", "search-studio-live.json",
			Query{Artist: "Example Band", Title: "Hall Song", Album: "Studio Album"}, MatchRelease, ReasonNone, rec1, rel1, 2},
		{"live album picks live", "search-studio-live.json",
			Query{Artist: "Example Band", Title: "Hall Song", Album: "Live at Example Hall"}, MatchRelease, ReasonNone, recD, relE, 2},
		{"only a live version, source not live", "search-live-only.json",
			Query{Artist: "Example Band", Title: "Hall Song"}, MatchNone, ReasonVersionConflict, "", "", 1},
		{"only a live version, source on the live album", "search-live-only.json",
			Query{Artist: "Example Band", Title: "Hall Song", Album: "Live at Example Hall"}, MatchRelease, ReasonNone, recD, relE, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeService(t)
			f.route("/ws/2/recording", route{file: tc.fixture})
			res, err := newTestClient(t, f, nil).Resolve(context.Background(), tc.q)
			if err != nil {
				t.Fatalf("Resolve: %v", err)
			}
			if res.Match != tc.match || res.Reason != tc.reason || res.Candidates != tc.candidates {
				t.Fatalf("got %v/%q candidates=%d, want %v/%q candidates=%d",
					res.Match, res.Reason, res.Candidates, tc.match, tc.reason, tc.candidates)
			}
			gotRec, gotRel := "", ""
			if res.Recording != nil {
				gotRec = res.Recording.ID
			}
			if res.Release != nil {
				gotRel = res.Release.ID()
			}
			if gotRec != tc.recording || gotRel != tc.release {
				t.Fatalf("recording=%q release=%q, want %q %q", gotRec, gotRel, tc.recording, tc.release)
			}
		})
	}
}

func TestSearchQueryIsEscapedAndBounded(t *testing.T) {
	f := newFakeService(t)
	f.route("/ws/2/recording", route{file: "search-formatted.json"})
	_, err := newTestClient(t, f, nil).Resolve(context.Background(), Query{Artist: `A "B" \ C`, Title: "T: (x)"})
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	reqs := f.requests()
	if len(reqs) != 1 {
		t.Fatalf("requests = %d", len(reqs))
	}
	v, _ := url.ParseQuery(reqs[0].query)
	if got, want := v.Get("query"), `recording:"T: (x)" AND artist:"A \"B\" \\ C"`; got != want {
		t.Fatalf("query = %s, want %s", got, want)
	}
	if v.Get("limit") != "25" || v.Get("fmt") != "json" {
		t.Fatalf("limit=%q fmt=%q", v.Get("limit"), v.Get("fmt"))
	}
}

func TestSearchNeedsArtistAndTitle(t *testing.T) {
	for _, q := range []Query{{Title: "Only Title"}, {Artist: "Only Artist"}, {Album: "Only Album"}} {
		f := newFakeService(t)
		res, err := newTestClient(t, f, nil).Resolve(context.Background(), q)
		if err != nil || res.Match != MatchNone || res.Reason != ReasonMissingInput {
			t.Fatalf("%+v: got %v/%q err=%v", q, res.Match, res.Reason, err)
		}
		if n := len(f.requests()); n != 0 {
			t.Fatalf("%+v: requests = %d, want 0", q, n)
		}
	}
}
