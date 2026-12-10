package library

// ddsonic: Settings → Music Sources → Spotify (#318).

import (
	"slices"
	"testing"
)

// Spotify follows Radio in Music Sources, A–Z. Its rows are Automatic
// Refresh, Enabled and Refresh Now, A–Z.
func TestSettingsMusicSourcesSpotify(t *testing.T) {
	spotify := child(t, child(t, Settings(), "Music Sources"), "Spotify")
	rows := load(t, spotify)
	if got := titles(rows); !slices.Equal(got, []string{"Automatic Refresh", "Enabled", "Refresh Now"}) {
		t.Fatalf("Spotify = %v", got)
	}
	for i, want := range []string{SettingSpotifyRefresh, SettingSpotifyEnabled, SettingSpotifyRefreshNow} {
		if rows[i].Intent != IntentSetting || rows[i].Setting != want {
			t.Errorf("row %d = %+v, want setting %q", i, rows[i], want)
		}
	}
}
