package config

// ddsonic: the canonical config.toml layout (#318). The fork's preferences
// are root keys, synchronization is [spotify] refresh and [radio]
// directory_refresh, and the retired [ddsonic] table and the sections of
// the providers ddsonic does not ship are read past and kept in the file.
// There are no aliases: an old spelling is ignored, not translated.

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// loadText loads body as config.toml from an isolated config directory,
// and checks that loading left the file as it was.
func loadText(t *testing.T, body string) Config {
	t.Helper()
	path := writeConfigFile(t, body)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != body {
		t.Errorf("Load changed config.toml:\n%s", got)
	}
	return cfg
}

// The documented defaults, as the example and the docs state them.
func TestCanonicalDefaults(t *testing.T) {
	if DefaultSpotifyRefresh != 6*time.Hour || MinSpotifyRefresh != 2*time.Hour {
		t.Errorf("Spotify refresh default %v, minimum %v; want 6h, 2h", DefaultSpotifyRefresh, MinSpotifyRefresh)
	}
	if DefaultRadioDirectoryRefresh != 168*time.Hour || MinRadioDirectoryRefresh != 24*time.Hour {
		t.Errorf("radio directory default %v, minimum %v; want 168h, 24h", DefaultRadioDirectoryRefresh, MinRadioDirectoryRefresh)
	}
	for _, body := range []string{"", "volume = -3\n"} {
		d := loadText(t, body).Ddsonic
		if d.SpotifyRefresh != 6*time.Hour || d.RadioDirectoryRefresh != 168*time.Hour {
			t.Errorf("%q: refresh spotify %v, radio directory %v; want 6h, 168h", body, d.SpotifyRefresh, d.RadioDirectoryRefresh)
		}
		if !d.Border || !d.Artwork || d.NetEaseLyrics || d.MetadataEnrichment || d.SleepFade != 30*time.Second || d.SleepPresets != nil {
			t.Errorf("%q: %+v; want border and artwork on, NetEase and enrichment off, a 30s fade, the built-in presets", body, d)
		}
	}
	// No file at all has the same defaults.
	t.Setenv("HOME", t.TempDir())
	t.Setenv("DDSONIC_CONFIG_DIR", filepath.Join(t.TempDir(), "none"))
	cfg, err := Load()
	if err != nil || !reflect.DeepEqual(cfg.Ddsonic, loadText(t, "").Ddsonic) {
		t.Errorf("without a file: %+v (err %v)", cfg.Ddsonic, err)
	}
}

// The fork's preferences are root keys, read with the validators they had,
// quoted values included.
func TestCanonicalRootPreferences(t *testing.T) {
	d := loadText(t, "border = false\nartwork = false\nnetease_lyrics = true\nmetadata_enrichment = true\n"+
		"sleep_fade_seconds = 5\nsleep_timer_presets_minutes = [10, 20]\n\n[spotify]\nbitrate = 160\n").Ddsonic
	if d.Border || d.Artwork || !d.NetEaseLyrics || !d.MetadataEnrichment || d.SleepFade != 5*time.Second ||
		!slices.Equal(d.SleepPresets, []time.Duration{10 * time.Minute, 20 * time.Minute}) {
		t.Errorf("root preferences = %+v", d)
	}
	quoted := loadText(t, "border = \"false\"\nmetadata_enrichment = \"true\"\nsleep_fade_seconds = \"7\"\n").Ddsonic
	if quoted.Border || !quoted.MetadataEnrichment || quoted.SleepFade != 7*time.Second {
		t.Errorf("quoted values = %+v; want border off, enrichment on, a 7s fade", quoted)
	}
	invalid := loadText(t, "border = 1\nsleep_fade_seconds = 4000\nsleep_timer_presets_minutes = [30, 10]\n").Ddsonic
	if !invalid.Border || invalid.SleepFade != DefaultSleepFade || invalid.SleepPresets != nil {
		t.Errorf("invalid values = %+v; want the defaults", invalid)
	}
}

func TestSpotifyRefresh(t *testing.T) {
	for _, tt := range []struct {
		name, toml string
		want       time.Duration
	}{
		{"six hours by default", "[spotify]\nbitrate = 160\n", 6 * time.Hour},
		{"a longer period", "[spotify]\nrefresh = \"12h\"\n", 12 * time.Hour},
		{"two hours is the shortest", "[spotify]\nrefresh = \"2h\"\n", 2 * time.Hour},
		{"off is manual only", "[spotify]\nrefresh = \"off\"\n", 0},
		{"zero is manual only", "[spotify]\nrefresh = \"0s\"\n", 0},
		{"shorter than two hours keeps the default", "[spotify]\nrefresh = \"1h59m\"\n", 6 * time.Hour},
		{"the old one-hour value keeps the default", "[spotify]\nrefresh = \"45m\"\n", 6 * time.Hour},
		{"invalid keeps the default", "[spotify]\nrefresh = \"soon\"\n", 6 * time.Hour},
		{"negative keeps the default", "[spotify]\nrefresh = \"-6h\"\n", 6 * time.Hour},
		{"case matters for off", "[spotify]\nrefresh = \"OFF\"\n", 6 * time.Hour},
		{"a dotted key", "spotify.refresh = \"off\"\n", 0},
		{"an inline table", "spotify = { refresh = \"8h\" }\n", 8 * time.Hour},
		{"section name case", "[Spotify]\nrefresh = \"8h\"\n", 8 * time.Hour},
		{"not a root key", "refresh = \"8h\"\n", 6 * time.Hour},
		{"not another section's", "[radio]\nrefresh = \"8h\"\n", 6 * time.Hour},
		{"not a subtable's", "[spotify.extra]\nrefresh = \"8h\"\n", 6 * time.Hour},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := loadText(t, tt.toml).Ddsonic.SpotifyRefresh; got != tt.want {
				t.Errorf("SpotifyRefresh = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestRadioDirectoryRefresh(t *testing.T) {
	for _, tt := range []struct {
		name, toml string
		want       time.Duration
	}{
		{"weekly by default", "[radio]\ncountry = \"DE\"\n", 168 * time.Hour},
		{"a longer period", "[radio]\ndirectory_refresh = \"720h\"\n", 720 * time.Hour},
		{"daily is the shortest", "[radio]\ndirectory_refresh = \"24h\"\n", 24 * time.Hour},
		{"off is manual only", "[radio]\ndirectory_refresh = \"off\"\n", 0},
		{"zero is manual only", "[radio]\ndirectory_refresh = \"0s\"\n", 0},
		{"shorter than a day keeps the default", "[radio]\ndirectory_refresh = \"23h\"\n", 168 * time.Hour},
		{"invalid keeps the default", "[radio]\ndirectory_refresh = \"weekly\"\n", 168 * time.Hour},
		{"negative keeps the default", "[radio]\ndirectory_refresh = \"-168h\"\n", 168 * time.Hour},
		{"a dotted key", "radio.directory_refresh = \"off\"\n", 0},
		{"an inline table", "radio = { directory_refresh = \"48h\", country = \"DE\" }\n", 48 * time.Hour},
		{"not a root key", "directory_refresh = \"off\"\n", 168 * time.Hour},
		{"not a subtable's", "[radio.x]\ndirectory_refresh = \"off\"\n", 168 * time.Hour},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := loadText(t, tt.toml).Ddsonic.RadioDirectoryRefresh; got != tt.want {
				t.Errorf("RadioDirectoryRefresh = %v, want %v", got, tt.want)
			}
		})
	}
	// [radio] country is read beside it, as before.
	cfg := loadText(t, "[radio]\ncountry = \"DE\"\ndirectory_refresh = \"off\"\n")
	if cfg.Radio.Country != "DE" || cfg.Ddsonic.RadioDirectoryRefresh != 0 {
		t.Errorf("radio = %+v, directory refresh %v", cfg.Radio, cfg.Ddsonic.RadioDirectoryRefresh)
	}
}

// legacyDdsonic sets every [ddsonic] key away from its default, the old
// synchronization keys to manual, and a retired YouTube key.
const legacyDdsonic = `border = false
artwork = false
netease_lyrics = true
metadata_enrichment = true
sleep_fade_seconds = 5
sleep_timer_presets_minutes = [10, 20]
spotify_refresh = "off"
radio_directory_refresh = "off"
youtube_refresh = "6h"
`

// The whole [ddsonic] table is read past, in every shape TOML gives it,
// and the old key names are no aliases anywhere.
func TestLegacyDdsonicTableIsReadPast(t *testing.T) {
	inline := "ddsonic = { " + strings.Join(strings.Split(strings.TrimSpace(legacyDdsonic), "\n"), ", ") + " }\n"
	dotted := ""
	for _, l := range strings.Split(strings.TrimSpace(legacyDdsonic), "\n") {
		dotted += "ddsonic." + l + "\n"
	}
	want := loadText(t, "").Ddsonic
	for _, tt := range []struct{ name, toml string }{
		{"the table", "[ddsonic]\n" + legacyDdsonic},
		{"upper case", "[DDSONIC]\n" + legacyDdsonic},
		{"a quoted name", "[\"ddsonic\"]\n" + legacyDdsonic},
		{"dotted keys", dotted},
		{"an inline table", inline},
		{"a subtable", "[ddsonic.sub]\n" + legacyDdsonic},
		{"a nested inline table", "ddsonic = { sub = { border = false, netease_lyrics = true } }\n"},
		{"the old names at the root", "spotify_refresh = \"off\"\nradio_directory_refresh = \"off\"\nyoutube_refresh = \"6h\"\n"},
		{"the old names in the new sections", "[spotify]\nspotify_refresh = \"off\"\n[radio]\nradio_directory_refresh = \"off\"\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := loadText(t, tt.toml).Ddsonic; !reflect.DeepEqual(got, want) {
				t.Errorf("Ddsonic = %+v\nwant the defaults %+v", got, want)
			}
		})
	}
}

// A legacy or unknown table never shadows a root preference or a
// synchronization key, before or after it.
func TestLegacyTablesDoNotShadowCanonicalKeys(t *testing.T) {
	cfg := loadText(t, "border = false\nnetease_lyrics = false\nmetadata_enrichment = false\n\n"+
		"[ddsonic]\nborder = true\nnetease_lyrics = true\nmetadata_enrichment = true\nspotify_refresh = \"0s\"\n\n"+
		"[spotify]\nrefresh = \"off\"\n\n[lastfm]\nborder = true\nartwork = false\nrefresh = \"2h\"\n\n"+
		"[radio]\ndirectory_refresh = \"48h\"\n\n[ddsonic.later]\nnetease_lyrics = true\ndirectory_refresh = \"off\"\n")
	d := cfg.Ddsonic
	if d.Border || d.NetEaseLyrics || d.MetadataEnrichment || !d.Artwork || d.SpotifyRefresh != 0 || d.RadioDirectoryRefresh != 48*time.Hour {
		t.Errorf("Ddsonic = %+v; want the root and canonical section values", d)
	}
	if !cfg.Spotify.Enabled {
		t.Error("[spotify] no longer turns Spotify on")
	}
}

// The sections of the providers ddsonic does not ship are no longer read:
// their values do not reach the configuration, and a [qobuz] or [tidal]
// header turns nothing on. The file keeps them.
func TestUnsupportedProviderSectionsAreReadPast(t *testing.T) {
	cfg := loadText(t, `[navidrome]
url = "http://navidrome.invalid"
user = "u"
password = "p"
browse_sort = "newest"
scrobble = false

[lyrion]
url = "http://lyrion.invalid"
show_unplayable = true

[plex]
url = "http://plex.invalid"
token = "t"
libraries = ["Music"]

[jellyfin]
url = "http://jellyfin.invalid"
token = "t"

[emby]
url = "http://emby.invalid"
user_id = "id"

[audiobookshelf]
url = "http://abs.invalid"
libraries = ["Books"]

[qobuz]
quality = 27

[tidal]
client_id = "id"
client_secret = "secret"

[yandex]
enabled = true
token = "t"

[podcast]
country = "de"

[spotify]
bitrate = 160

[radio]
country = "DE"
`)
	def := defaultConfig()
	for name, pair := range map[string][2]any{
		"navidrome":      {cfg.Navidrome, def.Navidrome},
		"lyrion":         {cfg.Lyrion, def.Lyrion},
		"plex":           {cfg.Plex, def.Plex},
		"jellyfin":       {cfg.Jellyfin, def.Jellyfin},
		"emby":           {cfg.Emby, def.Emby},
		"audiobookshelf": {cfg.Audiobookshelf, def.Audiobookshelf},
		"qobuz":          {cfg.Qobuz, def.Qobuz},
		"tidal":          {cfg.Tidal, def.Tidal},
		"yandex":         {cfg.Yandex, def.Yandex},
		"podcast":        {cfg.Podcast, def.Podcast},
	} {
		if !reflect.DeepEqual(pair[0], pair[1]) {
			t.Errorf("[%s] was read: %+v, want the default %+v", name, pair[0], pair[1])
		}
	}
	if cfg.Qobuz.IsSet() || cfg.Tidal.IsSet() {
		t.Error("a [qobuz] or [tidal] header still turns the provider on")
	}
	if !cfg.Spotify.Enabled || cfg.Spotify.Bitrate != 160 || cfg.Radio.Country != "DE" {
		t.Errorf("the supported sections were not read: spotify %+v, radio %+v", cfg.Spotify, cfg.Radio)
	}
}

// Artwork and Metadata Enrichment in Settings write their root entries and
// nothing else: comments, a legacy [ddsonic] table and unknown content stay
// as they were, byte for byte.
func TestSettingsWriteCanonicalRootEntries(t *testing.T) {
	const initial = "# mine\ntheme = \"nord\" # dark\n\n# legacy, kept\n[ddsonic] # fork\nartwork = true # pictures\n" +
		"metadata_enrichment = true\n\n[radio]\ncountry = \"DE\"\nmystery = 1\n[lastfm]\nartwork = true\n"
	path := writeConfigFile(t, initial)
	if err := SaveArtwork(false); err != nil {
		t.Fatal(err)
	}
	if err := SaveMetadataEnrichment(false); err != nil {
		t.Fatal(err)
	}
	want := "# mine\ntheme = \"nord\" # dark\n\n# legacy, kept\nartwork = false\nmetadata_enrichment = false\n[ddsonic] # fork\n" +
		"artwork = true # pictures\nmetadata_enrichment = true\n\n[radio]\ncountry = \"DE\"\nmystery = 1\n[lastfm]\nartwork = true\n"
	if got, _ := os.ReadFile(path); string(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if d := loadText(t, want).Ddsonic; d.Artwork || d.MetadataEnrichment {
		t.Errorf("Load = artwork %v, enrichment %v; want both off", d.Artwork, d.MetadataEnrichment)
	}

	// An existing root entry is replaced where it is, its comment kept.
	path = writeConfigFile(t, "# top\nartwork = false # mine\nmetadata_enrichment = true\n[spotify]\nbitrate = 160\n")
	if err := SaveArtwork(true); err != nil {
		t.Fatal(err)
	}
	if err := SaveMetadataEnrichment(false); err != nil {
		t.Fatal(err)
	}
	if got, want := readFile(t, path), "# top\nartwork = true # mine\nmetadata_enrichment = false\n[spotify]\nbitrate = 160\n"; got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}

	// Without a file, one is created with the entry alone.
	t.Setenv("HOME", t.TempDir())
	dir := filepath.Join(t.TempDir(), "config")
	t.Setenv("DDSONIC_CONFIG_DIR", dir)
	if err := SaveMetadataEnrichment(true); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, filepath.Join(dir, "config.toml")); got != "metadata_enrichment = true\n" {
		t.Errorf("new file = %q", got)
	}
}

// A setting the file holds as a table is refused, and the file is left as
// it was.
func TestSettingsRefusalsLeaveTheFile(t *testing.T) {
	for _, tt := range []struct{ name, initial string }{
		{"an inline table", "artwork = { on = true }\nmetadata_enrichment = { on = true }\n"},
		{"a table", "[artwork]\non = true\n[metadata_enrichment]\non = true\n"},
		{"a dotted key", "artwork.on = true\nmetadata_enrichment.on = true\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := writeConfigFile(t, tt.initial)
			for name, save := range map[string]func(bool) error{"artwork": SaveArtwork, "metadata": SaveMetadataEnrichment} {
				err := save(false)
				var table *TableSettingError
				if !errors.As(err, &table) {
					t.Errorf("%s: err = %v, want the table refused", name, err)
				}
			}
			if got := readFile(t, path); got != tt.initial {
				t.Errorf("the file changed:\n%s", got)
			}
		})
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The example config documents the canonical keys with their defaults:
// each one, switched on where the example puts it, loads as the default.
func TestExampleDocumentsCanonicalDefaults(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "config.toml.example"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "\n[ddsonic]") || strings.Contains(string(data), "# [ddsonic]") {
		t.Error("the example still has a [ddsonic] table")
	}
	section := map[string]string{
		"border": "", "artwork": "", "netease_lyrics": "", "metadata_enrichment": "",
		"sleep_fade_seconds": "", "sleep_timer_presets_minutes": "", "volume_normalization": "", "album_sort": "",
		"refresh": "spotify", "directory_refresh": "radio",
	}
	root, tables := "", map[string]string{}
	current := ""
	for _, line := range strings.Split(string(data), "\n") {
		rest, ok := strings.CutPrefix(line, "# ")
		if !ok {
			continue
		}
		if strings.HasPrefix(rest, "[") && strings.HasSuffix(rest, "]") {
			current = strings.Trim(rest, "[]")
			continue
		}
		key, _, ok := strings.Cut(rest, " = ")
		want, known := section[key]
		if !ok || !known {
			continue
		}
		if current != want {
			t.Errorf("the example puts %s under [%s], want [%s]", key, current, want)
		}
		if want == "" {
			root += rest + "\n"
		} else {
			tables[want] += rest + "\n"
		}
		delete(section, key)
	}
	for key := range section {
		t.Errorf("the example does not document %s", key)
	}
	body := root
	for name, keys := range tables {
		body += "[" + name + "]\n" + keys
	}
	got := loadText(t, body).Ddsonic
	want := defaultDdsonicConfig()
	want.SleepPresets = []time.Duration{15 * time.Minute, 30 * time.Minute, 45 * time.Minute, 60 * time.Minute, 90 * time.Minute}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the example's values = %+v\nwant the defaults %+v", got, want)
	}
}
