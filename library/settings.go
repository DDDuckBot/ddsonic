package library

// ddsonic: Settings, the Library's last root entry (#318). Its categories,
// and the settings in each, are A–Z, and a category with no setting is not
// listed. Each setting row is a preference Enter turns on and off
// (IntentSetting); the UI shows its value and saves the change.

// SettingArtwork is Artwork in Track Info: the root artwork.
const SettingArtwork = "artwork"

// SettingBorder is Border: the root border. It applies at once.
const SettingBorder = "border"

// SettingAutoPlay is Auto Play: the root auto_play, the default the next
// launch starts with; --auto-play and --no-auto-play decide over it.
const SettingAutoPlay = "auto_play"

// SettingMetadata is Metadata Enrichment: the root metadata_enrichment.
// The UI asks before turning it on (#41).
const SettingMetadata = "metadata_enrichment"

// SettingRadioRefresh is Music Sources → Radio → Automatic Refresh: [radio]
// directory_refresh, how often the running app checks the Radio Browser
// directory for a new copy. Enter steps through Daily, Weekly and Off; the
// next launch reads it.
const SettingRadioRefresh = "radio.directory_refresh"

// SettingRadioRefreshNow is Music Sources → Radio → Refresh Now: its value
// is the radio directory's refresh status, and Enter refreshes the
// directory now, as r does. It is the one row of Settings that reaches the
// network, and only when chosen.
const SettingRadioRefreshNow = "radio.refresh_now"

// RadioDirectorySource is the radio directory's name in the library's sync
// status and in refresh (SetCatalogSync); it is not a catalog provider.
const RadioDirectorySource = "radio directory"

// autoPlayNote says when Auto Play applies, above General's rows.
var autoPlayNote = []string{"Applies from the next launch; --auto-play and --no-auto-play still decide over it."}

// radioNote says when Automatic Refresh applies, above Radio's rows.
var radioNote = []string{"Automatic Refresh applies from the next launch."}

// Settings returns the Settings menu: Appearance, General, Metadata &
// Lyrics, and Music Sources.
func Settings() Level {
	return Menu("Settings",
		Entry{Title: "Appearance", Open: Menu("Appearance",
			setting(SettingArtwork, "Artwork in Track Info"),
			setting(SettingBorder, "Border"),
		)},
		Entry{Title: "General", Open: &notedMenu{
			Level: Menu("General", setting(SettingAutoPlay, "Auto Play")),
			note:  autoPlayNote,
		}},
		Entry{Title: "Metadata & Lyrics", Open: Menu("Metadata & Lyrics",
			setting(SettingMetadata, "Metadata Enrichment"),
		)},
		Entry{Title: "Music Sources", Open: Menu("Music Sources",
			Entry{Title: "Radio", Open: &notedMenu{
				Level: Menu("Radio",
					setting(SettingRadioRefresh, "Automatic Refresh"),
					setting(SettingRadioRefreshNow, "Refresh Now"),
				),
				note: radioNote,
			}},
			spotifySettings(), // ddsonic: settings_spotify_ddsonic.go
		)},
	)
}

// setting is the row of the setting named key, titled title.
func setting(key, title string) Entry {
	return Entry{ID: "setting:" + key, Title: title, Intent: IntentSetting, Setting: key}
}

// notedMenu is a menu with a fixed note above its rows (NotedLevel).
type notedMenu struct {
	Level
	note []string
}

func (l *notedMenu) Note(bool) []string { return l.note }
