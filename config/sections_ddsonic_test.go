package config

// ddsonic: root settings come only from config.toml's root table (#318,
// audit D1). A key under any other table — an unknown or retired section,
// a subtable of a section ddsonic reads, an inline table, however it is
// spelled — is no root setting, and no setting of the section it sits
// under. The exact [ddsonic] table is still read as it is until the
// canonical root/source-section conversion retires it.

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// writeSectionsConfig writes body as config.toml in a fresh HOME and
// returns its path.
func writeSectionsConfig(t *testing.T, body string) string {
	t.Helper()
	home := withHome(t)
	path := filepath.Join(home, ".config", "ddsonic", "config.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func loadSections(t *testing.T, body string) Config {
	t.Helper()
	writeSectionsConfig(t, body)
	if err := CheckSyntax(); err != nil {
		t.Fatalf("CheckSyntax: %v", err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return cfg
}

// leak is a set of root key names with values unlike both the root values
// below and the defaults.
const leak = `theme = "Dracula"
volume = -7
shuffle = true
mono = true
provider = "leaked"
border = false
artwork = false
metadata_enrichment = true
client_id = "leaked"
country = "XX"
`

func TestNonRootTablesNeverSetRootSettings(t *testing.T) {
	const root = "theme = \"Nord\"\nvolume = -9\n"
	for name, body := range map[string]string{
		"unknown section":           root + "[lastfm]\n" + leak,
		"unknown section any case":  root + "[LastFM]\n" + leak,
		"retired youtube section":   root + "[ytmusic]\n" + leak,
		"retired ddmus section":     root + "[ddmus]\n" + leak,
		"retired omatunes section":  root + "[omatunes]\n" + leak,
		"retired provider section":  root + "[soundcloud]\n" + leak,
		"retired plugins section":   root + "[plugins.x]\n" + leak,
		"subtable of spotify":       root + "[spotify]\nclient_id = \"abc\"\n[spotify.extra]\n" + leak,
		"subtable of radio":         root + "[radio.x]\n" + leak,
		"subtable of ddsonic":       root + "[ddsonic]\nborder = true\n[ddsonic.sub]\n" + leak,
		"deep subtable of ddsonic":  root + "[ddsonic.a.b]\n" + leak,
		"quoted dotted name":        root + "[\"ddsonic.sub\"]\n" + leak,
		"quoted spotify dotted":     root + "[\"spotify.extra\"]\n" + leak,
		"quoted part of ddsonic":    root + "[ddsonic.\"theme\"]\n" + leak,
		"empty quoted section":      root + "[\"\"]\n" + leak,
		"array of tables":           root + "[[lastfm]]\n" + leak,
		"root dotted unknown":       root + "lastfm.theme = \"Dracula\"\nlastfm.volume = -7\nlastfm.shuffle = true\n",
		"root dotted ddsonic child": root + "ddsonic.sub.theme = \"Dracula\"\nddsonic.sub.border = false\n",
		"root inline unknown":       root + "misc = { theme = \"Dracula\", volume = -7, shuffle = true, mono = true }\n",
		"root inline nested":        root + "spotify = { extra = { theme = \"Dracula\", client_id = \"leaked\" } }\n",
		"inline under ddsonic":      root + "[ddsonic]\nsub = { theme = \"Dracula\", border = false, artwork = false }\n",
		"inline under unknown":      root + "[lastfm]\nx = { theme = \"Dracula\", volume = -7 }\n",
		"inline under radio":        root + "[radio]\nx = { country = \"XX\", theme = \"Dracula\" }\n",
		"root key after inline":     "misc = { theme = \"Dracula\" }\ntheme = \"Nord\"\nvolume = -9\n",
	} {
		t.Run(name, func(t *testing.T) {
			cfg := loadSections(t, body)
			def := defaultConfig()
			if cfg.Theme != "Nord" || cfg.Volume != -9 || cfg.Shuffle || cfg.Mono || cfg.Provider != def.Provider {
				t.Errorf("root settings taken from a non-root table: theme=%q volume=%v shuffle=%v mono=%v provider=%q",
					cfg.Theme, cfg.Volume, cfg.Shuffle, cfg.Mono, cfg.Provider)
			}
			if !cfg.Ddsonic.Border || !cfg.Ddsonic.Artwork || cfg.Ddsonic.MetadataEnrichment {
				t.Errorf("[ddsonic] settings taken from a child table: %+v", cfg.Ddsonic)
			}
			if cfg.Spotify.ClientID == "leaked" || cfg.Radio.Country == "XX" {
				t.Errorf("source settings taken from a child table: spotify=%q radio=%q", cfg.Spotify.ClientID, cfg.Radio.Country)
			}
		})
	}
}

func TestRetiredYouTubeSectionIsStillNoticed(t *testing.T) {
	cfg := loadSections(t, "theme = \"Nord\"\n[ytmusic]\ntheme = \"Dracula\"\n")
	if cfg.Theme != "Nord" {
		t.Errorf("theme = %q, want Nord", cfg.Theme)
	}
	if len(cfg.Ddsonic.RetiredYouTube) != 1 || cfg.Ddsonic.RetiredYouTube[0] != "[ytmusic]" {
		t.Errorf("RetiredYouTube = %q, want [[ytmusic]]", cfg.Ddsonic.RetiredYouTube)
	}
}

// The shapes ddsonic supports are read as before.
func TestSupportedTableShapesAreStillRead(t *testing.T) {
	for name, tc := range map[string]struct {
		body  string
		check func(Config) bool
	}{
		"root keys": {"theme = \"Nord\"\nvolume = -9\nshuffle = true\n",
			func(c Config) bool { return c.Theme == "Nord" && c.Volume == -9 && c.Shuffle }},
		"ddsonic section": {"[ddsonic]\nborder = false\nartwork = false\nsleep_fade_seconds = 12\n",
			func(c Config) bool {
				return !c.Ddsonic.Border && !c.Ddsonic.Artwork && c.Ddsonic.SleepFade == 12*time.Second
			}},
		"ddsonic section any case": {"[DDSONIC]\nborder = false\n",
			func(c Config) bool { return !c.Ddsonic.Border }},
		"ddsonic quoted name": {"[\"ddsonic\"]\nborder = false\n",
			func(c Config) bool { return !c.Ddsonic.Border }},
		"ddsonic dotted root key": {"ddsonic.border = false\n",
			func(c Config) bool { return !c.Ddsonic.Border }},
		"ddsonic inline table": {"ddsonic = { border = false }\n",
			func(c Config) bool { return !c.Ddsonic.Border }},
		"ddsonic after its child": {"[ddsonic.sub]\nx = 1\n[ddsonic]\nborder = false\n",
			func(c Config) bool { return !c.Ddsonic.Border }},
		"spotify after its child": {"[spotify.extra]\nx = 1\n[spotify]\nclient_id = \"abc\"\n",
			func(c Config) bool { return c.Spotify.Enabled && c.Spotify.ClientID == "abc" }},
		"spotify dotted root key": {"spotify.client_id = \"abc\"\n",
			func(c Config) bool { return c.Spotify.ClientID == "abc" }},
		"radio inline table": {"radio = { country = \"DE\" }\n",
			func(c Config) bool { return c.Radio.Country == "DE" }},
		"keys after an inline value": {"[spotify]\nx = { y = 1 }\nclient_id = \"abc\"\n",
			func(c Config) bool { return c.Spotify.ClientID == "abc" }},
	} {
		t.Run(name, func(t *testing.T) {
			if cfg := loadSections(t, tc.body); !tc.check(cfg) {
				t.Errorf("supported shape not read: %+v", cfg)
			}
		})
	}
}

// Saving a root setting is what the next start reads, and the section that
// used to shadow it is kept as written, comments included.
func TestSaveRootSettingIsNotShadowedBySection(t *testing.T) {
	const tail = "\n# my lastfm notes\n[lastfm]\ntheme = \"Dracula\" # keep\napi_key = \"abc\"\n\n[ddsonic.sub]\nborder = false\n"
	path := writeSectionsConfig(t, "theme = \"Gruvbox\"\n"+tail)
	if err := Save("theme", `"Nord"`); err != nil {
		t.Fatalf("Save: %v", err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Theme != "Nord" {
		t.Errorf("after Save, theme = %q, want Nord", cfg.Theme)
	}
	got, _ := os.ReadFile(path)
	if want := "theme = \"Nord\"\n" + tail; string(got) != want {
		t.Errorf("file after Save:\n%s\nwant:\n%s", got, want)
	}

	// A [ddsonic] write leaves its child table as written.
	if err := SaveArtwork(false); err != nil {
		t.Fatalf("SaveArtwork: %v", err)
	}
	got, _ = os.ReadFile(path)
	if want := "theme = \"Nord\"\n" + tail + "\n[ddsonic]\nartwork = false"; string(got) != want {
		t.Errorf("file after SaveArtwork:\n%s\nwant:\n%s", got, want)
	}
	if cfg, err = Load(); err != nil || cfg.Ddsonic.Artwork || !cfg.Ddsonic.Border {
		t.Errorf("after SaveArtwork: artwork=%v border=%v err=%v", cfg.Ddsonic.Artwork, cfg.Ddsonic.Border, err)
	}
}
