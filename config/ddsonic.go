// ddsonic: settings for ddsonic's own features. config.toml holds them in
// its canonical layout (#318): the preferences are root keys, and
// synchronization is [spotify] refresh and [radio] directory_refresh. Load
// hands those keys to the parsers here through tagged hooks, so upstream
// merges of config.go stay cheap. The retired [ddsonic] table is not read.

package config

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// How often a source is synchronized automatically, and the shortest
// period accepted. "off" (or zero) syncs only when asked, with r.
const (
	// DefaultSpotifyRefresh is how old the last Spotify sync may get
	// before startup syncs again: Spotify rate-limits development-mode
	// apps, and r syncs on demand.
	DefaultSpotifyRefresh = 6 * time.Hour
	MinSpotifyRefresh     = 2 * time.Hour
	// DefaultRadioDirectoryRefresh is how often the Radio Browser directory
	// is checked for a new export; MinRadioDirectoryRefresh, the shortest
	// period accepted, matches the export's daily publication.
	DefaultRadioDirectoryRefresh = 7 * 24 * time.Hour
	MinRadioDirectoryRefresh     = 24 * time.Hour
	// DefaultSleepFade is the sleep timer's fade-out unless the config
	// says otherwise.
	DefaultSleepFade = 30 * time.Second
	// MaxSleepFadeSeconds is the longest fade sleep_fade_seconds may ask
	// for: an hour, more than the longest timer needs. A larger value
	// keeps the default, like any other invalid one.
	MaxSleepFadeSeconds = 3600
	// MaxSleepPresetMinutes is the longest sleep timer preset
	// sleep_timer_presets_minutes may list: a day.
	MaxSleepPresetMinutes = 1440
)

// DdsonicConfig is ddsonic's own settings, wherever config.toml keeps them.
type DdsonicConfig struct {
	// SpotifyRefresh is how old the last successful Spotify sync may get
	// before startup syncs again ([spotify] refresh); 0 ("off") syncs only
	// when asked with r.
	SpotifyRefresh time.Duration
	// RadioDirectoryRefresh is how often the Radio Browser directory is
	// checked for a new export while ddsonic runs ([radio]
	// directory_refresh); 0 ("off") checks only when asked with r.
	RadioDirectoryRefresh time.Duration
	// Border draws a border around the screen and rules between its parts.
	Border bool
	// Artwork shows album artwork in the track info view, in terminals
	// that can draw images.
	Artwork bool
	// NetEaseLyrics looks lyrics up on NetEase Cloud Music when LRCLIB has
	// none. Off by default: the lookup is plain HTTP, so the artist and
	// title go over the network unencrypted (#136).
	NetEaseLyrics bool
	// MetadataEnrichment lets Track Info take metadata enrichment
	// (metadata_enrichment): album artwork identified for the recording a
	// station plays, and the station artwork permitted for it. Off by
	// default, Track Info shows the source's own metadata and artwork and
	// says enrichment is disabled, and nothing is sent. On, main wires in
	// Track Info's MusicBrainz and Cover Art Archive lookup
	// (main_metadata_ddsonic.go, docs/ddsonic/musicbrainz.md, #297).
	MetadataEnrichment bool
	// SleepFade is how long the sleep timer fades out before it pauses
	// playback; 0 pauses at once (sleep_fade_seconds, #35).
	SleepFade time.Duration
	// SleepPresets are the durations the sleep timer's key steps through
	// before Off (sleep_timer_presets_minutes, #204); nil keeps the
	// built-in 15, 30, 45, 60 and 90 minutes.
	SleepPresets []time.Duration
	// VolumeNormalization is Volume Normalization (volume_normalization,
	// #261): NormalizationOff, the default, NormalizationTrack or
	// NormalizationAlbum, the ReplayGain a local track plays with.
	VolumeNormalization string
	// AlbumSort is Settings → Sorting → Albums (album_sort, Homeward §16):
	// the order every source's Albums list opens in, one of the
	// AlbumSort* values; AlbumSortAlbumAZ by default.
	AlbumSort string
	// KeyHints is the hint bar's level (key_hints, #50): KeyHintsFull,
	// KeyHintsMinimal or KeyHintsOff, or "" when the file does not say,
	// and the legacy hide_help_bar decides (Config.KeyHints).
	KeyHints string

	// LibraryPins are the Library's pinned destinations, in order, as
	// library.Pin keys (library_pins, #319); nil for none. The library
	// checks each one.
	LibraryPins []string
	// RetiredYouTube names the YouTube settings the file still has, as
	// written ("[ytmusic]", `provider = "ytmusic"`).
	// YouTube was retired: they are read past, never removed, and startup
	// says once that they are ignored.
	RetiredYouTube []string
}

func defaultDdsonicConfig() DdsonicConfig {
	return DdsonicConfig{SpotifyRefresh: DefaultSpotifyRefresh, RadioDirectoryRefresh: DefaultRadioDirectoryRefresh, Border: true, Artwork: true, SleepFade: DefaultSleepFade, VolumeNormalization: NormalizationOff, AlbumSort: AlbumSortAlbumAZ}
}

// parseRootKey applies one of ddsonic's root keys, and reports whether key
// is one. Invalid values keep the default; quoted values are read as before
// (setBool, setSeconds).
func (c *DdsonicConfig) parseRootKey(e configEntry) bool {
	switch e.key {
	case "border":
		setBool(&c.Border, e.val)
	case "artwork":
		setBool(&c.Artwork, e.val)
	case "netease_lyrics":
		setBool(&c.NetEaseLyrics, e.val)
	case "metadata_enrichment":
		setBool(&c.MetadataEnrichment, e.val)
	case "sleep_fade_seconds":
		setSeconds(&c.SleepFade, e.val, MaxSleepFadeSeconds)
	case "library_pins": // #319
		c.LibraryPins = parseStringArray(e.val)
	case "sleep_timer_presets_minutes":
		if p, ok := parseSleepPresets(e.val); ok {
			c.SleepPresets = p
		}
	case "volume_normalization": // ddsonic (#261)
		if mode, ok := normalizationMode(parseString(e.val)); ok {
			c.VolumeNormalization = mode
		}
	case "key_hints": // ddsonic (#50)
		if level, ok := keyHintsLevel(parseString(e.val)); ok {
			c.KeyHints = level
		}
	case "album_sort": // ddsonic (Homeward §16)
		if order, ok := albumSortOrder(parseString(e.val)); ok {
			c.AlbumSort = order
		}
	default:
		return false
	}
	return true
}

// retired records a YouTube setting found in the file, once.
func (c *DdsonicConfig) retired(setting string) {
	if !slices.Contains(c.RetiredYouTube, setting) {
		c.RetiredYouTube = append(c.RetiredYouTube, setting)
	}
}

// retiredProvider records a start provider that was YouTube's.
func (c *DdsonicConfig) retiredProvider(provider string) {
	switch provider {
	case "yt", "youtube", "ytmusic":
		c.retired(fmt.Sprintf("provider = %q", provider))
	}
}

// parseStringArray reads a one-line array of strings, as configEntries
// renders it. Anything else, or an empty array, is nil.
func parseStringArray(val string) []string {
	inner, open := strings.CutPrefix(val, "[")
	inner, closed := strings.CutSuffix(inner, "]")
	if !open || !closed {
		return nil
	}
	var out []string
	for _, p := range strings.Split(inner, ",") {
		if p = strings.TrimSpace(p); p == "" {
			continue
		}
		s, err := strconv.Unquote(p)
		if err != nil || !strings.HasPrefix(p, `"`) {
			return nil
		}
		out = append(out, s)
	}
	return out
}

// parseSleepPresets reads a one-line array of whole minutes, each from 1 to
// MaxSleepPresetMinutes, in strictly increasing order. Anything else, an
// empty array included, is invalid: the caller keeps the default.
func parseSleepPresets(val string) ([]time.Duration, bool) {
	inner, open := strings.CutPrefix(val, "[")
	inner, closed := strings.CutSuffix(inner, "]")
	if !open || !closed {
		return nil, false
	}
	var out []time.Duration
	for _, p := range strings.Split(inner, ",") {
		if p = strings.TrimSpace(p); p == "" {
			continue // TOML allows a trailing comma
		}
		v, err := strconv.Atoi(p)
		if err != nil || v < 1 || v > MaxSleepPresetMinutes {
			return nil, false
		}
		d := time.Duration(v) * time.Minute // bounded first: no overflow
		if len(out) > 0 && d <= out[len(out)-1] {
			return nil, false
		}
		out = append(out, d)
	}
	return out, len(out) > 0
}

// setRefresh sets d from "off" or a duration: zero is off, and anything
// else under minimum is invalid and keeps d.
func setRefresh(d *time.Duration, val string, minimum time.Duration) {
	val = parseString(val)
	if val == "off" {
		*d = 0
		return
	}
	if v, err := time.ParseDuration(val); err == nil && (v == 0 || v >= minimum) {
		*d = v
	}
}

// setBool sets b from a true or false value, keeping b otherwise.
func setBool(b *bool, val string) {
	switch parseString(val) {
	case "true":
		*b = true
	case "false":
		*b = false
	}
}

// setSeconds sets d from a whole number of seconds up to maxSeconds,
// keeping d when it is invalid, negative or too large. The bound comes
// before the multiplication, so a huge value cannot overflow time.Duration.
func setSeconds(d *time.Duration, val string, maxSeconds int) {
	if v, err := strconv.Atoi(parseString(val)); err == nil && v >= 0 && v <= maxSeconds {
		*d = time.Duration(v) * time.Second
	}
}

// Volume Normalization's modes, as volume_normalization holds them.
const (
	NormalizationOff   = "off"
	NormalizationTrack = "track"
	NormalizationAlbum = "album"
)

// normalizationMode reads a Volume Normalization mode, without regard to
// case.
func normalizationMode(s string) (string, bool) {
	switch mode := strings.ToLower(s); mode {
	case NormalizationOff, NormalizationTrack, NormalizationAlbum:
		return mode, true
	}
	return "", false
}

// The hint bar's levels, as key_hints holds them (#50).
const (
	KeyHintsFull    = "full"
	KeyHintsMinimal = "minimal"
	KeyHintsOff     = "off"
)

// keyHintsLevel reads a hint bar level, without regard to case.
func keyHintsLevel(s string) (string, bool) {
	switch level := strings.ToLower(s); level {
	case KeyHintsFull, KeyHintsMinimal, KeyHintsOff:
		return level, true
	}
	return "", false
}

// KeyHints is the hint bar's level the launch starts with: key_hints when
// the file holds a level, else the legacy hide_help_bar, true as Off and
// anything else as Full. --help-bar and --no-help-bar decide over both
// (Overrides.Apply).
func (c Config) KeyHints() string {
	if c.Ddsonic.KeyHints != "" {
		return c.Ddsonic.KeyHints
	}
	if c.HideHelpBar {
		return KeyHintsOff
	}
	return KeyHintsFull
}

// Albums' default orders, as album_sort holds them (Homeward §16).
const (
	AlbumSortAlbumAZ       = "album_az"
	AlbumSortAlbumZA       = "album_za"
	AlbumSortArtistAZ      = "artist_az"
	AlbumSortArtistZA      = "artist_za"
	AlbumSortNewestRelease = "newest_release"
	AlbumSortOldestRelease = "oldest_release"
	AlbumSortRecentlyAdded = "recently_added"
	AlbumSortOldestAdded   = "oldest_added"
)

// AlbumSorts are album_sort's values, in an Albums list's S cycle.
var AlbumSorts = []string{AlbumSortAlbumAZ, AlbumSortAlbumZA, AlbumSortArtistAZ, AlbumSortArtistZA,
	AlbumSortNewestRelease, AlbumSortOldestRelease, AlbumSortRecentlyAdded, AlbumSortOldestAdded}

// albumSortOrder reads an album_sort value, without regard to case.
func albumSortOrder(s string) (string, bool) {
	order := strings.ToLower(s)
	return order, slices.Contains(AlbumSorts, order)
}
