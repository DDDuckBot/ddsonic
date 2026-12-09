package library

// ddsonic: Settings → Music Sources → Spotify (#318).

// SettingSpotifyRefresh is Music Sources → Spotify → Automatic Refresh:
// [spotify] refresh, how old Spotify's last sync may get before a launch
// syncs it again. Enter steps through Every 2, 4, 6 (the default) and 12
// hours, Daily and Manual only.
const SettingSpotifyRefresh = "spotify.refresh"

// SettingSpotifyRefreshNow is Music Sources → Spotify → Refresh Now: its
// value is Spotify's sync status, and Enter syncs Spotify now, as r does
// on Spotify.
const SettingSpotifyRefreshNow = "spotify.refresh_now"

// spotifySettings is Music Sources → Spotify.
func spotifySettings() Entry {
	return Entry{Title: "Spotify", Open: Menu("Spotify",
		setting(SettingSpotifyRefresh, "Automatic Refresh"),
		setting(SettingSpotifyEnabled, "Enabled"),
		setting(SettingSpotifyRefreshNow, "Refresh Now"),
	)}
}
