package library

// ddsonic: Settings, last in the root, in categories A–Z (#318).

import (
	"slices"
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
}

// Settings carries no standing prose: no level of it has a note above its
// rows; what a setting does is in docs/ddsonic/navigation.md (#318).
func TestSettingsHaveNoNotes(t *testing.T) {
	var walk func(l Level, path string)
	walk = func(l Level, path string) {
		if n, ok := l.(NotedLevel); ok && (len(n.Note(false)) > 0 || len(n.Note(true)) > 0) {
			t.Errorf("%s has a note: %q", path, n.Note(false))
		}
		for _, e := range load(t, l) {
			if e.Open != nil {
				walk(e.Open, path+" → "+e.Title)
			}
		}
	}
	walk(Settings(), "Settings")
}

// Settings → Music Sources holds Local, Radio and Spotify, A–Z, each with
// its Enabled row (#318). Radio's rows are Automatic Refresh, Enabled,
// Home Country and Refresh Now, A–Z.
func TestSettingsMusicSourcesRadio(t *testing.T) {
	sources := child(t, Settings(), "Music Sources")
	if got := titles(load(t, sources)); !slices.Equal(got, []string{"Local", "Radio", "Spotify"}) {
		t.Fatalf("Music Sources = %v, want [Local Radio Spotify]", got)
	}
	if rows := load(t, child(t, sources, "Local")); len(rows) != 1 || rows[0].Title != "Enabled" || rows[0].Setting != SettingLocalEnabled {
		t.Errorf("Local = %+v, want Enabled alone", rows)
	}
	radio := child(t, sources, "Radio")
	rows := load(t, radio)
	if got := titles(rows); !slices.Equal(got, []string{"Automatic Refresh", "Enabled", "Home Country", "Refresh Now"}) {
		t.Fatalf("Radio = %v", got)
	}
	for i, want := range []string{SettingRadioRefresh, SettingRadioEnabled, SettingRadioHomeCountry, SettingRadioRefreshNow} {
		if rows[i].Intent != IntentSetting || rows[i].Setting != want {
			t.Errorf("row %d = %+v, want setting %q", i, rows[i], want)
		}
	}
}

// With every source off and no catalog, Music lists Settings and no
// Search, which would have nothing to search.
func TestRootWithEverySourceOff(t *testing.T) {
	if got, want := titles(load(t, Root(Sources{Settings: true}))), []string{"Settings"}; !slices.Equal(got, want) {
		t.Fatalf("root = %v, want %v", got, want)
	}
}
