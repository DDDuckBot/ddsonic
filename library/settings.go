package library

// ddsonic: Settings, the Library's last root entry. Each row is a
// preference Enter turns on and off (IntentSetting); the UI shows its value
// and saves the change.

// SettingArtwork is Artwork in Track Info: [ddsonic] artwork.
const SettingArtwork = "artwork"

// SettingMetadata is Metadata Enrichment: [ddsonic] metadata_enrichment.
// The UI asks before turning it on (#41).
const SettingMetadata = "metadata_enrichment"

// Settings returns the Settings menu.
func Settings() Level {
	return Menu("Settings",
		Entry{ID: "setting:" + SettingArtwork, Title: "Artwork in Track Info", Intent: IntentSetting, Setting: SettingArtwork},
		Entry{ID: "setting:" + SettingMetadata, Title: "Metadata Enrichment", Intent: IntentSetting, Setting: SettingMetadata},
	)
}
