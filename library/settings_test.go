package library

// ddsonic: Settings, last in the root, in categories A–Z (#318).

import (
	"slices"
	"strings"
	"testing"
)

func TestRootListsSettingsLast(t *testing.T) {
	root := Root(Sources{Local: &fakeProvider{name: "Local"}, Radio: &fakeProvider{name: "Radio"}, Sounds: true, Settings: true})
	if got, want := titles(load(t, root)), []string{"Local", "Radio", "Sounds", "Search", "Settings"}; !slices.Equal(got, want) {
		t.Fatalf("root = %v, want %v", got, want)
	}
	settings := child(t, root, "Settings")
	if got, want := titles(load(t, settings)), []string{"Appearance", "General", "Metadata & Lyrics", "Music Sources", "Playback", "Sorting"}; !slices.Equal(got, want) {
		t.Fatalf("Settings = %v, want %v", got, want)
	}
	for _, tt := range []struct {
		category string
		settings []string // A–Z by title
	}{
		{"Appearance", []string{SettingArtwork, SettingBorder, SettingKeyHints, SettingTheme}},
		{"General", []string{SettingAutoPlay}},
		{"Metadata & Lyrics", []string{SettingMetadata}},
		{"Playback", []string{SettingVolumeNormalization}},
		{"Sorting", []string{SettingAlbumSort}}, // Homeward §16
	} {
		var got []string
		for _, r := range load(t, child(t, settings, tt.category)) {
			if r.Intent != IntentSetting {
				t.Errorf("%s → %s is not a setting", tt.category, r.Title)
			}
			got = append(got, r.Setting)
		}
		if !slices.Equal(got, tt.settings) {
			t.Errorf("%s = %v, want %v", tt.category, got, tt.settings)
		}
	}
	if n, ok := child(t, settings, "General").(NotedLevel); !ok || !strings.Contains(strings.Join(n.Note(false), " "), "next launch") {
		t.Error("General does not say Auto Play applies from the next launch")
	}
}

// Settings → Music Sources holds Radio, whose rows are Automatic Refresh,
// Home Country and Refresh Now, A–Z. Automatic Refresh applies at once, so Radio has no
// next-launch note.
func TestSettingsMusicSourcesRadio(t *testing.T) {
	sources := child(t, Settings(), "Music Sources")
	if got := titles(load(t, sources)); !slices.Equal(got, []string{"Radio", "Spotify"}) {
		t.Fatalf("Music Sources = %v, want [Radio Spotify]", got)
	}
	radio := child(t, sources, "Radio")
	rows := load(t, radio)
	if got := titles(rows); !slices.Equal(got, []string{"Automatic Refresh", "Home Country", "Refresh Now"}) {
		t.Fatalf("Radio = %v", got)
	}
	for i, want := range []string{SettingRadioRefresh, SettingRadioHomeCountry, SettingRadioRefreshNow} {
		if rows[i].Intent != IntentSetting || rows[i].Setting != want {
			t.Errorf("row %d = %+v, want setting %q", i, rows[i], want)
		}
	}
	if n, ok := radio.(NotedLevel); ok && strings.Contains(strings.Join(n.Note(false), " "), "next launch") {
		t.Error("Radio still says Automatic Refresh applies from the next launch")
	}
}
