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
	if len(rows) != 2 ||
		rows[0].Title != "Artwork in Track Info" || rows[0].Intent != IntentSetting || rows[0].Setting != SettingArtwork ||
		rows[1].Title != "Metadata Enrichment" || rows[1].Intent != IntentSetting || rows[1].Setting != SettingMetadata {
		t.Errorf("Settings = %+v, want Artwork in Track Info, then Metadata Enrichment", rows)
	}
}
