// ddsonic: settings for ddsonic' own features, from the [ddsonic] section of
// config.toml. Load hands the section's keys to parseKey through one tagged
// hook, so upstream merges of config.go stay cheap.

package config

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Defaults for how old a source's last sync may get before startup syncs
// again: Spotify rate-limits development-mode apps; `r` syncs on demand.
const (
	DefaultSpotifyRefresh = 2 * time.Hour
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

// DdsonicConfig is the [ddsonic] section.
type DdsonicConfig struct {
	// SpotifyRefresh is how old the last successful Spotify sync may get
	// before startup syncs again; 0 syncs at every startup.
	SpotifyRefresh time.Duration
	// RadioDirectoryRefresh is how often the Radio Browser directory is
	// checked for a new export while ddsonic runs; 0 ("off") checks only
	// when asked with r.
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
	// RetiredYouTube names the YouTube settings the file still has, as
	// written ("[ytmusic]", "youtube_refresh", `provider = "ytmusic"`).
	// YouTube was retired: they are read past, never removed, and startup
	// says once that they are ignored.
	RetiredYouTube []string
}

func defaultDdsonicConfig() DdsonicConfig {
	return DdsonicConfig{SpotifyRefresh: DefaultSpotifyRefresh, RadioDirectoryRefresh: DefaultRadioDirectoryRefresh, Border: true, Artwork: true, SleepFade: DefaultSleepFade}
}

// parseKey applies one key of the [ddsonic] section. Invalid values keep
// the default.
func (c *DdsonicConfig) parseKey(e configEntry) {
	key, val := e.key, e.val
	switch key {
	case "spotify_refresh":
		setDuration(&c.SpotifyRefresh, val)
	case "radio_directory_refresh":
		setRadioDirectoryRefresh(&c.RadioDirectoryRefresh, val)
	case "youtube_refresh", "youtube_playlists":
		c.retired(key)
	case "border":
		setBool(&c.Border, val)
	case "artwork":
		setBool(&c.Artwork, val)
	case "netease_lyrics":
		setBool(&c.NetEaseLyrics, val)
	case "metadata_enrichment":
		setBool(&c.MetadataEnrichment, val)
	case "sleep_fade_seconds":
		setSeconds(&c.SleepFade, val, MaxSleepFadeSeconds)
	case "sleep_timer_presets_minutes":
		if p, ok := parseSleepPresets(val); ok {
			c.SleepPresets = p
		}
	}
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

// setDuration sets d from a duration value, keeping d when it is invalid
// or negative.
func setDuration(d *time.Duration, val string) {
	if v, err := time.ParseDuration(parseString(val)); err == nil && v >= 0 {
		*d = v
	}
}

// setRadioDirectoryRefresh sets d from "off" or a duration: zero is off,
// and anything else under MinRadioDirectoryRefresh is invalid and keeps d.
func setRadioDirectoryRefresh(d *time.Duration, val string) {
	if parseString(val) == "off" {
		*d = 0
		return
	}
	if v, err := time.ParseDuration(parseString(val)); err == nil && (v == 0 || v >= MinRadioDirectoryRefresh) {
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
