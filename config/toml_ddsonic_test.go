package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// writeConfigFile writes body as the config file in a scratch config
// folder (DDSONIC_CONFIG_DIR, which wins over XDG_CONFIG_HOME and HOME), under
// a scratch HOME, and returns its path.
func writeConfigFile(t *testing.T, body string) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	dir := filepath.Join(t.TempDir(), "config")
	t.Setenv("DDSONIC_CONFIG_DIR", dir)
	path := filepath.Join(dir, "config.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestLoadReadsTOML: Load reads the file as TOML says (#75): comments after
// headers and values, arrays over several lines, escapes, TOML's integers,
// dotted and quoted keys. Per-key types, ranges and defaults are unchanged.
func TestLoadReadsTOML(t *testing.T) {
	def := defaultConfig()
	for _, tt := range []struct {
		name  string
		toml  string
		check func(Config) any // got
		want  any
	}{
		{"comment after a header", "[ddsonic] # fork settings\nborder = false\n",
			func(c Config) any { return c.Ddsonic.Border }, false},
		{"comment after a float", "volume = -5 # quieter\n",
			func(c Config) any { return c.Volume }, -5.0},
		{"comment after a bool", "shuffle = true # c\n",
			func(c Config) any { return c.Shuffle }, true},
		{"comment after a string", "theme = \"nord\" # dark\n",
			func(c Config) any { return c.Theme }, "nord"},
		{"a # inside a string is no comment", "theme = \"a#b\" # c\n",
			func(c Config) any { return c.Theme }, "a#b"},
		{"comment in a provider section", "[navidrome] # server\nuser = \"me\" # c\n",
			func(c Config) any { return c.Navidrome.User }, "me"},
		{"multi-line eq", "eq = [\n  1, 2.5, # low\n  -3,\n]\n",
			func(c Config) any { return c.EQ }, [10]float64{1, 2.5, -3}},
		{"multi-line sleep presets", "[ddsonic]\nsleep_timer_presets_minutes = [\n  10, # short\n  1_440,\n]\n",
			func(c Config) any { return c.Ddsonic.SleepPresets }, []time.Duration{10 * time.Minute, 1440 * time.Minute}},
		{"multi-line plex libraries", "[plex]\nlibraries = [\n  \"Music\", # main\n  \"Jazz\",\n]\n",
			func(c Config) any { return c.Plex.Libraries }, []string{"Music", "Jazz"}},
		{"multi-line audiobookshelf libraries", "[audiobookshelf]\nlibraries = [\n  \"Books\",\n]\n",
			func(c Config) any { return c.Audiobookshelf.Libraries }, []string{"Books"}},
		{"escapes in a basic string are decoded", "[navidrome]\npassword = \"p\\\"w\\\\d\"\n",
			func(c Config) any { return c.Navidrome.Password }, `p"w\d`},
		{"a literal string is as written", "[navidrome]\npassword = 'p\\w'\n",
			func(c Config) any { return c.Navidrome.Password }, `p\w`},
		{"a quote at a string's end is kept", "theme = 'x\"'\n",
			func(c Config) any { return c.Theme }, `x"`},
		{"hex integer", "[ddsonic]\nsleep_fade_seconds = 0x10\n",
			func(c Config) any { return c.Ddsonic.SleepFade }, 16 * time.Second},
		{"plus-signed integer", "padding_horizontal = +5\n",
			func(c Config) any { return c.PaddingH }, 5},
		{"a float is no integer", "padding_horizontal = 5.0\n",
			func(c Config) any { return c.PaddingH }, def.PaddingH},
		{"a string is no number", "volume = \"-5\"\n",
			func(c Config) any { return c.Volume }, def.Volume},
		{"a string is no bool", "shuffle = \"true\"\n",
			func(c Config) any { return c.Shuffle }, false},
		{"dotted key", "ddsonic.border = false\n",
			func(c Config) any { return c.Ddsonic.Border }, false},
		{"spaces in a header", "[ ddsonic ]\nborder = false\n",
			func(c Config) any { return c.Ddsonic.Border }, false},
		{"section names ignore case", "[Navidrome]\nuser = \"me\"\n",
			func(c Config) any { return c.Navidrome.User }, "me"},
		{"a retired plugin section's keys are no settings", "[plugins.x] # c\nvolume = 5 # c\n",
			func(c Config) any { return c.Volume }, def.Volume},
		{"the device line older versions wrote", "audio_device = My Speakers\n",
			func(c Config) any { return c.AudioDevice }, "My Speakers"},
		{"a key after a dotted one is in its own table", "[ddsonic]\nx.y = 1\nborder = false\n",
			func(c Config) any { return c.Ddsonic.Border }, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			writeConfigFile(t, tt.toml)
			cfg, err := Load()
			if err != nil {
				t.Fatal(err)
			}
			if got := tt.check(cfg); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %#v, want %#v", got, tt.want)
			}
		})
	}
}

// TestLoadRefusesInvalidTOML: a file that is not TOML gives the defaults
// and a *SyntaxError, and is left as it is: nothing writes the defaults
// over it.
func TestLoadRefusesInvalidTOML(t *testing.T) {
	for _, body := range []string{
		"expanded = True\n",                      // a bool is lower case
		"[ddsonic]\nspotify_refresh = 90s\n",     // a duration is a string
		"theme = \"nord\"\n[ddsonic\nborder = 1", // an unclosed header
	} {
		path := writeConfigFile(t, body)
		cfg, err := Load()
		var syntax *SyntaxError
		if !errors.As(err, &syntax) {
			t.Errorf("%q: err = %v, want a *SyntaxError", body, err)
		}
		if !reflect.DeepEqual(cfg, defaultConfig()) {
			t.Errorf("%q: Load gave %+v, want the defaults", body, cfg)
		}
		if got, _ := os.ReadFile(path); string(got) != body {
			t.Errorf("%q: the file became %q", body, got)
		}
	}
}

// TestWritersReplaceTOMLStatements: Save and saveSectionValue replace a
// key's whole statement, a value over several lines included, and keep every
// other byte: unrelated and unknown keys, comments, a comment after a
// replaced one-line value (#75). A file the parser refuses is still edited
// line by line, never replaced by the defaults.
func TestWritersReplaceTOMLStatements(t *testing.T) {
	tests := []struct {
		name, initial string
		save          func() error
		want          string
	}{
		{"one-line value keeps its comment",
			"volume = 1 # loud\ntheme = \"x\" # mine\nmystery = 7\n",
			func() error { return Save("volume", "-3") },
			"volume = -3 # loud\ntheme = \"x\" # mine\nmystery = 7\n"},
		{"a string over several lines is not scanned as lines",
			"notes = \"\"\"\n[not a header]\nvolume = 9\n\"\"\"\nvolume = 1\n[ddsonic]\n",
			func() error { return Save("volume", "-3") },
			"notes = \"\"\"\n[not a header]\nvolume = 9\n\"\"\"\nvolume = -3\n[ddsonic]\n"},
		{"a new key goes above a header with a comment",
			"volume = 1\n[ddsonic] # mine\nborder = 1\n",
			func() error { return Save("theme", `"nord"`) },
			"volume = 1\ntheme = \"nord\"\n[ddsonic] # mine\nborder = 1\n"},
		{"a section's value over several lines is replaced whole",
			"# top\n[mixcloud] # mine\nstyles = [\n  \"a\", # first\n  \"b\",\n]\nother = 1 # keep\n\n[radio]\ncountry = \"US\"\n",
			func() error { return saveSectionValue("mixcloud", "styles", `["c"]`) },
			"# top\n[mixcloud] # mine\nstyles = [\"c\"]\nother = 1 # keep\n\n[radio]\ncountry = \"US\"\n"},
		{"a section's one-line value keeps its comment",
			"[radio]\ncountry = \"US\" # home\n",
			func() error { return SaveRadioCountry("DE") },
			"[radio]\ncountry = \"DE\" # home\n"},
		{"a new key goes at the end of its section",
			"[radio] # mine\nlist = [\n  1,\n]\n\n[ddsonic]\n",
			func() error { return SaveRadioCountry("DE") },
			"[radio] # mine\nlist = [\n  1,\n]\n\ncountry = \"DE\"\n[ddsonic]\n"},
		{"a quoted dotted name is not the section",
			"[\"radio.x\"]\ncountry = \"US\"\n\"a.b\" = 2\n",
			func() error { return SaveRadioCountry("DE") },
			"[\"radio.x\"]\ncountry = \"US\"\n\"a.b\" = 2\n\n[radio]\ncountry = \"DE\""},
		{"a quoted dotted name is not that dotted table",
			"[\"a.b\"]\nk = 1\n[a.b]\nk = 2\n",
			func() error { return saveSectionValue("a.b", "k", "3") },
			"[\"a.b\"]\nk = 1\n[a.b]\nk = 3\n"},
		{"a quoted dotted key is not the key",
			"\"volume.x\" = 1\nvolume = 2\n",
			func() error { return Save("volume", "-3") },
			"\"volume.x\" = 1\nvolume = -3\n"},
		{"a broken file is edited line by line",
			"volume = 1\n[[[ broken\n",
			func() error { return Save("volume", "-3") },
			"volume = -3\n[[[ broken\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := writeConfigFile(t, tt.initial)
			if err := tt.save(); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Errorf("got\n%s\nwant\n%s", got, tt.want)
			}
			if checkSyntax(path, []byte(tt.initial)) == nil {
				if err := checkSyntax(path, got); err != nil {
					t.Errorf("a valid file became invalid: %v", err)
				}
			}
		})
	}
}

// TestSaveRadioCountryDottedKey: a top-level radio.country, however TOML
// lets it be spelled, is the [radio] country, so saving replaces it where it
// is, keeping its spelling, its comment and the other settings (#210). A
// quoted key holding a dot, or the same spelling under another table, is not
// it.
func TestSaveRadioCountryDottedKey(t *testing.T) {
	tests := []struct {
		name, initial, before, want string
	}{
		{"dotted key",
			"volume = 1\nradio.country = \"US\" # home\n[ddsonic]\nborder = 1\n", "US",
			"volume = 1\nradio.country = \"DE\" # home\n[ddsonic]\nborder = 1\n"},
		{"dotted key with spaces around the dot",
			"radio . country = \"US\"\nmystery = 7\n", "US",
			"radio . country = \"DE\"\nmystery = 7\n"},
		{"dotted key with quoted parts",
			"'radio'.\"country\" = \"US\"\n", "US",
			"'radio'.\"country\" = \"DE\"\n"},
		{"a quoted key with a dot is not radio.country",
			"\"radio.country\" = \"US\"\n", "",
			"\"radio.country\" = \"US\"\n\n[radio]\ncountry = \"DE\""},
		{"the dotted spelling under another table is not radio.country",
			"[ddsonic]\nradio.country = \"US\"\n", "",
			"[ddsonic]\nradio.country = \"US\"\n\n[radio]\ncountry = \"DE\""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := writeConfigFile(t, tt.initial)
			if cfg, err := Load(); err != nil || cfg.Radio.Country != tt.before {
				t.Fatalf("before saving, Load = country %q, err %v; want %q", cfg.Radio.Country, err, tt.before)
			}
			if err := SaveRadioCountry("DE"); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Errorf("got\n%s\nwant\n%s", got, tt.want)
			}
			if cfg, err := Load(); err != nil || cfg.Radio.Country != "DE" {
				t.Errorf("after saving, Load = country %q, err %v; want DE", cfg.Radio.Country, err)
			}
		})
	}
}

// TestSaveRadioCountryRefusesInlineTable: a top-level inline table is the
// section too, however it is spelled; saving into it would need the table
// rewritten, so the save is refused, the file is left as it was, and the
// error says how to move the entries (#210). An inline table of another
// name, or under another table, is no reason to refuse.
func TestSaveRadioCountryRefusesInlineTable(t *testing.T) {
	for _, tt := range []struct{ name, initial, key string }{
		{"inline table", "volume = 1\nradio = { country = \"US\" } # home\n[ddsonic]\nborder = 1\n", "radio"},
		{"another case", "Radio = { country = \"US\" }\n", "Radio"},
		{"quoted name", "\"radio\" = { country = \"US\" }\n", "\"radio\""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := writeConfigFile(t, tt.initial)
			err := SaveRadioCountry("DE")
			line := strings.Count(tt.initial[:strings.Index(tt.initial, tt.key+" =")], "\n") + 1
			var refused *InlineTableError
			if !errors.As(err, &refused) || refused.Path != path || refused.Line != line || refused.Key != tt.key ||
				!strings.Contains(err.Error(), fmt.Sprintf("[%s] section", tt.key)) {
				t.Errorf("err = %v; want guidance to move entries into [%s]", err, tt.key)
			}
			if got, _ := os.ReadFile(path); string(got) != tt.initial {
				t.Errorf("the file changed:\n%s", got)
			}
			if cfg, err := Load(); err != nil || cfg.Radio.Country != "US" {
				t.Errorf("Load = country %q, err %v; want US", cfg.Radio.Country, err)
			}
		})
	}
	for _, tt := range []struct{ name, initial, want string }{
		{"another provider's inline table",
			"spotify = { bitrate = 160 }\n[radio]\ncountry = \"US\"\n",
			"spotify = { bitrate = 160 }\n[radio]\ncountry = \"DE\"\n"},
		{"an inline table under another table",
			"[ddsonic]\nradio = { country = \"US\" }\n",
			"[ddsonic]\nradio = { country = \"US\" }\n\n[radio]\ncountry = \"DE\""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := writeConfigFile(t, tt.initial)
			if err := SaveRadioCountry("DE"); err != nil {
				t.Fatal(err)
			}
			if got, _ := os.ReadFile(path); string(got) != tt.want {
				t.Errorf("got\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}

// TestSaveRefusesTableShapedSetting: a top-level setting that config.toml
// holds as a table, however the table is written, is not replaced with a
// single value: the save is refused, the file keeps every byte and still
// reads. A table of another name, or a key of that name in a section, is
// no reason to refuse.
func TestSaveRefusesTableShapedSetting(t *testing.T) {
	for _, tt := range []struct{ name, initial, key, value string }{
		{"section", "volume = 1\n\n[theme]\nvariant = \"custom\"\n", "theme", `""`},
		{"section with a comment", "[theme] # note\nvariant = \"custom\"\n", "theme", `"nord"`},
		{"inline table", "theme = { variant = \"custom\" } # mine\n[ddsonic]\nborder = 1\n", "theme", `""`},
		{"dotted key", "theme.variant = \"custom\"\n", "theme", `""`},
		{"array of tables", "[[theme]]\nname = \"a\"\n", "theme", `""`},
		{"inline array of tables", "theme = [{ variant = \"custom\" }]\n", "theme", `""`},
		{"a list onto a section", "# eq\n[eq]\nbass = 3\n", "eq", "[1, 2, 3]"},
		{"a list onto a nested table", "eq = [[{ bass = 3 }]]\n", "eq", "[1, 2, 3]"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := writeConfigFile(t, tt.initial)
			err := Save(tt.key, tt.value)
			var refused *TableSettingError
			if !errors.As(err, &refused) || refused.Path != path || refused.Key != tt.key ||
				!strings.Contains(err.Error(), "unchanged") {
				t.Errorf("err = %v; want a refusal naming %s", err, tt.key)
			}
			if got, _ := os.ReadFile(path); string(got) != tt.initial {
				t.Errorf("the file changed:\n%s", got)
			}
			if err := CheckSyntax(); err != nil {
				t.Errorf("CheckSyntax = %v", err)
			}
		})
	}
	for _, tt := range []struct{ name, initial, key, value, want string }{
		{"another table", "# mine\ntheme = \"nord\" # pick\n[themes]\na = 1\n", "theme", `""`,
			"# mine\ntheme = \"\" # pick\n[themes]\na = 1\n"},
		{"the key in a section", "[ddsonic]\ntheme = { a = 1 }\n", "theme", `"nord"`,
			"theme = \"nord\"\n[ddsonic]\ntheme = { a = 1 }\n"},
		{"a list over a list", "eq = [\n  0, # flat\n]\n[spotify]\nbitrate = 320\n", "eq", "[1, 2]",
			"eq = [1, 2]\n[spotify]\nbitrate = 320\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := writeConfigFile(t, tt.initial)
			if err := Save(tt.key, tt.value); err != nil {
				t.Fatal(err)
			}
			if got, _ := os.ReadFile(path); string(got) != tt.want {
				t.Errorf("got\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}
