package musicbrainz

import "testing"

// A source's own release ID is a verified release only when the recording
// the service identified lists it: matched on the caller's machine, never
// sent. Anything else is none.
func TestListedRelease(t *testing.T) {
	const (
		listed   = "22222222-2222-4222-8222-222222222222"
		unlisted = "55555555-5555-4555-8555-555555555555"
	)
	rec := &Recording{ID: "11111111-1111-4111-8111-111111111111", Releases: []ReleaseRef{
		{ID: "33333333-3333-4333-8333-333333333333", Title: "Other Edition", groupID: "44444444-4444-4444-8444-444444444444"},
		{ID: listed, Title: "First Light", groupID: "44444444-4444-4444-8444-444444444444", groupTitle: "First Light"},
	}, releasesIncomplete: true} // a listed release counts even from a capped list
	res := Resolution{Match: MatchRecording, Reason: ReasonReleaseAmbiguous, Recording: rec}

	got := res.ListedRelease(" 22222222-2222-4222-8222-222222222222 ")
	if got == nil || got.ID() != listed || got.Title() != "First Light" {
		t.Fatalf("ListedRelease = %+v, want the listed release", got)
	}
	if res.Release != nil || res.Match != MatchRecording {
		t.Errorf("the Resolution changed: %+v", res)
	}
	for _, tc := range []struct {
		name string
		res  Resolution
		id   string
	}{
		{"unlisted", res, unlisted},
		{"not an ID", res, "not-an-id"},
		{"empty", res, ""},
		{"no recording", Resolution{Match: MatchNone, Reason: ReasonAmbiguous}, listed},
	} {
		if got := tc.res.ListedRelease(tc.id); got != nil {
			t.Errorf("%s: ListedRelease = %+v, want none", tc.name, got)
		}
	}
}
