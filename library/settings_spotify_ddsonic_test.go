package library

// ddsonic: Settings → Music Sources → Spotify (#318).

import (
	"slices"
	"strings"
	"testing"
)

// Spotify follows Radio in Music Sources, A–Z. Its rows are Automatic
// Refresh and Refresh Now, A–Z, and it says, above them, that Automatic
// Refresh is read at launch.
func TestSettingsMusicSourcesSpotify(t *testing.T) {
	sources := child(t, Settings(), "Music Sources")
	if got := titles(load(t, sources)); !slices.Equal(got, []string{"Radio", "Spotify"}) {
		t.Fatalf("Music Sources = %v, want [Radio Spotify]", got)
	}
	spotify := child(t, sources, "Spotify")
	rows := load(t, spotify)
	if got := titles(rows); !slices.Equal(got, []string{"Automatic Refresh", "Refresh Now"}) {
		t.Fatalf("Spotify = %v", got)
	}
	for i, want := range []string{SettingSpotifyRefresh, SettingSpotifyRefreshNow} {
		if rows[i].Intent != IntentSetting || rows[i].Setting != want {
			t.Errorf("row %d = %+v, want setting %q", i, rows[i], want)
		}
	}
	if n, ok := spotify.(NotedLevel); !ok || !strings.Contains(strings.Join(n.Note(false), " "), "at launch") {
		t.Error("Spotify does not say Automatic Refresh is read at launch")
	}
}
