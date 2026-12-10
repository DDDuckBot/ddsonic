package library

// ddsonic: Settings, the Library's last root entry (#318). Its categories,
// and the settings in each, are A–Z, and a category with no setting is not
// listed. Each setting row is a preference Enter turns on and off
// (IntentSetting); the UI shows its value and saves the change.

// SettingArtwork is Artwork in Track Info: the root artwork.
const SettingArtwork = "artwork"

// SettingBorder is Border: the root border. It applies at once.
const SettingBorder = "border"

// SettingKeyHints is Keyboard Hints: the hint bar's level, Full, Minimal
// or Off, stepped by Enter as H steps it, at once. Off is saved in the
// root hide_help_bar, as H saves it; Minimal lasts for the session.
const SettingKeyHints = "hide_help_bar"

// SettingTheme is Theme: the root theme. Enter lists Default and every
// theme, and Enter on one saves it and applies it at once.
const SettingTheme = "theme"

// SettingAutoPlay is Auto Play: the root auto_play, the default the next
// launch starts with; --auto-play and --no-auto-play decide over it.
const SettingAutoPlay = "auto_play"

// SettingMetadata is Metadata Enrichment: the root metadata_enrichment.
// The UI asks before turning it on (#41).
const SettingMetadata = "metadata_enrichment"

// SettingRadioRefresh is Music Sources → Radio → Automatic Refresh: [radio]
// directory_refresh, how often the running app checks the Radio Browser
// directory for a new copy. Enter steps through Daily, Every 3 days,
// Weekly, Every 2 weeks, Monthly and Manual only; a change applies at once.
const SettingRadioRefresh = "radio.directory_refresh"

// SettingRadioRefreshNow is Music Sources → Radio → Refresh Now: its value
// is the radio directory's refresh status, and Enter refreshes the
// directory now, as r does. It is the one row of Settings that reaches the
// network, and only when chosen.
const SettingRadioRefreshNow = "radio.refresh_now"

// SettingRadioHomeCountry is Music Sources → Radio → Home Country: [radio]
// country, unset by default. Enter lists Not set and every country, and
// Enter on one saves it or clears it; Countries then opens with it first.
// Nothing is detected and nothing is requested. ddsonic: Omakase V §17.
const SettingRadioHomeCountry = "radio.country"

// SettingVolumeNormalization is Playback → Volume Normalization: the root
// volume_normalization. Enter steps through Off, Track and Album; a change
// applies from the next track (#261).
const SettingVolumeNormalization = "volume_normalization"

// SettingAlbumSort is Sorting → Albums: the root album_sort, the order
// every source's Albums list opens in. Enter lists the orders an Albums
// list offers, and Enter on one saves it; Albums opened from then on open
// in it. ddsonic: Homeward §16, #301.
const SettingAlbumSort = "album_sort"

// sortingNote says what Sorting's default is and what S still does, above
// its rows.
var sortingNote = []string{
	"Albums lists open in this order on every source; without the dates or years it needs, a list opens Album A–Z.",
	"S still changes the order of the list you are in until you leave it; that is not saved.",
}

// playbackNote says what Volume Normalization reads and leaves alone,
// above Playback's rows.
var playbackNote = []string{
	"Local files play with the ReplayGain tags they already have; nothing is scanned or changed.",
	"Album keeps an album's tracks at their relative levels. Spotify keeps its own normalization; radio is not normalized.",
}

// RadioDirectorySource is the radio directory's name in the library's sync
// status and in refresh (SetCatalogSync); it is not a catalog provider.
const RadioDirectorySource = "radio directory"

// autoPlayNote says when Auto Play applies, above General's rows.
var autoPlayNote = []string{"Applies from the next launch; --auto-play and --no-auto-play still decide over it."}

// Settings returns the Settings menu: Appearance, General, Metadata &
// Lyrics, Music Sources, Playback and Sorting.
func Settings() Level {
	return Menu("Settings",
		Entry{Title: "Appearance", Open: Menu("Appearance",
			setting(SettingArtwork, "Artwork in Track Info"),
			setting(SettingBorder, "Border"),
			setting(SettingKeyHints, "Keyboard Hints"), // ddsonic: Omakase V §16
			setting(SettingTheme, "Theme"),
		)},
		Entry{Title: "General", Open: &notedMenu{
			Level: Menu("General", setting(SettingAutoPlay, "Auto Play")),
			note:  autoPlayNote,
		}},
		Entry{Title: "Metadata & Lyrics", Open: Menu("Metadata & Lyrics",
			setting(SettingMetadata, "Metadata Enrichment"),
		)},
		Entry{Title: "Music Sources", Open: Menu("Music Sources",
			Entry{Title: "Radio", Open: Menu("Radio",
				setting(SettingRadioRefresh, "Automatic Refresh"),
				setting(SettingRadioHomeCountry, "Home Country"), // ddsonic: Omakase V §17
				setting(SettingRadioRefreshNow, "Refresh Now"),
			)},
			spotifySettings(), // ddsonic: settings_spotify_ddsonic.go
		)},
		Entry{Title: "Playback", Open: &notedMenu{ // ddsonic (#261)
			Level: Menu("Playback", setting(SettingVolumeNormalization, "Volume Normalization")),
			note:  playbackNote,
		}},
		Entry{Title: "Sorting", Open: &notedMenu{ // ddsonic: Homeward §16
			Level: Menu("Sorting", setting(SettingAlbumSort, "Albums")),
			note:  sortingNote,
		}},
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
