package library

// ddsonic: Settings, the Library's last root entry. Each row is a
// preference Enter turns on and off (IntentSetting); the UI shows its value
// and saves the change.

// SettingArtwork is Artwork in Track Info: [ddsonic] artwork.
const SettingArtwork = "artwork"

// Settings returns the Settings menu.
func Settings() Level {
	return Menu("Settings",
		Entry{ID: "setting:" + SettingArtwork, Title: "Artwork in Track Info", Intent: IntentSetting, Setting: SettingArtwork},
	)
}
