package radio

import (
	"testing"

	radiodir "github.com/bjarneo/cliamp/external/radio/directory"
)

// A directory station plays and shows as the online directory's do, and
// keeps its identity for favorites and Station Details.
func TestDirectoryTrack(t *testing.T) {
	st := radiodir.Station{
		UUID: "960e57c5-0601-11e8-ae97-52543be04c81", Name: "Radio Paradise",
		StreamURL: "https://stream.radioparadise.com/flac", Homepage: "https://radioparadise.com/",
		Tags: []string{"eclectic", "rock"}, Country: "US",
	}
	track := DirectoryTrack(st)
	if track.Path != st.StreamURL || !track.Stream || !track.Realtime {
		t.Fatalf("track = %+v, want a live stream of %s", track, st.StreamURL)
	}
	if track.Title != "Radio Paradise · United States" || track.Genre != "eclectic,rock" {
		t.Errorf("title, genre = %q, %q", track.Title, track.Genre)
	}
	for key, want := range map[string]string{
		"radio.name": "Radio Paradise", "radio.url": st.StreamURL, "radio.country": "United States",
		"radio.homepage": st.Homepage, "radio.uuid": st.UUID, "radio.codec": "", "radio.bitrate": "",
	} {
		if got := track.Meta(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if cs, ok := StationFromTrack(track); !ok || cs.Name != "Radio Paradise" || cs.URL != st.StreamURL {
		t.Errorf("StationFromTrack = %+v, %v, want the station back", cs, ok)
	}

	// Nameless and unclassified: the display name, no country.
	bare := DirectoryTrack(radiodir.Station{UUID: st.UUID, StreamURL: "https://s.example/live", Homepage: "https://home.example/x"})
	if bare.Title != "home.example" || bare.Meta("radio.name") != "home.example" || bare.Meta("radio.country") != "" {
		t.Errorf("bare = %q, meta %v", bare.Title, bare.ProviderMeta)
	}
}
