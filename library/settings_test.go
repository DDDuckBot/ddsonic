package library

// ddsonic: Settings, last in the root.

import (
	"slices"
	"testing"
)

func TestRootListsSettingsLast(t *testing.T) {
	root := Root(Sources{Local: &fakeProvider{name: "Local"}, Radio: &fakeProvider{name: "Radio"}, Sounds: true, Settings: true})
	if got, want := titles(load(t, root)), []string{"Local", "Radio", "Sounds", "Search", "Settings"}; !slices.Equal(got, want) {
		t.Fatalf("root = %v, want %v", got, want)
	}
	rows := load(t, child(t, root, "Settings"))
	if len(rows) != 1 || rows[0].Title != "Artwork in Track Info" || rows[0].Intent != IntentSetting || rows[0].Setting != SettingArtwork {
		t.Errorf("Settings = %+v, want the one Artwork in Track Info setting", rows)
	}
}
