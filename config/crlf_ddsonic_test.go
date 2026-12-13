package config

import (
	"os"
	"strings"
	"testing"
)

// A root setting saved into a config.toml written with Windows line endings
// goes to the root, before the first table, and the next start reads it.
// The file keeps its CRLF line endings (#302).
func TestSaveNewRootSettingIntoCRLFConfigWithTable(t *testing.T) {
	path := writeSectionsConfig(t, "volume = 0\r\n[spotify]\r\nbitrate = 160\r\n")
	if err := Save("theme", `"Nord"`); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, _ := os.ReadFile(path)
	if want := "volume = 0\r\ntheme = \"Nord\"\r\n[spotify]\r\nbitrate = 160\r\n"; string(got) != want {
		t.Errorf("file after Save:\n%q\nwant:\n%q", got, want)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Theme != "Nord" {
		t.Errorf("after Save, theme = %q, want Nord", cfg.Theme)
	}
}

// Replacing a root setting in a CRLF config.toml rewrites that statement
// only: its comment and CRLF line end stay, and so do the tables after it.
func TestSaveExistingRootSettingInCRLFConfig(t *testing.T) {
	const tail = "volume = -3\r\n\r\n# Spotify\r\n[spotify]\r\nbitrate = 160 # kbps\r\n"
	path := writeSectionsConfig(t, "theme = \"Gruvbox\" # mine\r\n"+tail)
	if err := Save("theme", `"Nord"`); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, _ := os.ReadFile(path)
	if want := "theme = \"Nord\" # mine\r\n" + tail; string(got) != want {
		t.Errorf("file after Save:\n%q\nwant:\n%q", got, want)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Theme != "Nord" || cfg.Volume != -3 || cfg.Spotify.Bitrate != 160 {
		t.Errorf("after Save: theme=%q volume=%v bitrate=%d", cfg.Theme, cfg.Volume, cfg.Spotify.Bitrate)
	}
}

// A new root setting goes before the first table, after the comment above
// it, the same in a CRLF config.toml as in an LF one; every other byte,
// a root value over several lines and the tables after it included, stays.
func TestSaveNewRootSettingKeepsLineEndsAndTables(t *testing.T) {
	const root = "# root\r\nvolume = -3\r\nyoutube_playlists = [\r\n  \"PLaaa\", # mine\r\n]\r\n\r\n# Spotify notes\r\n"
	const tables = "[spotify] # on\r\nbitrate = 160\r\n\r\n[radio]\r\ncountry = \"DE\"\r\n"
	const want = root + "theme = \"Nord\"\r\n" + tables
	for name, eol := range map[string]string{"CRLF": "\r\n", "LF": "\n"} {
		t.Run(name, func(t *testing.T) {
			lf := func(s string) string { return strings.ReplaceAll(s, "\r\n", eol) }
			path := writeSectionsConfig(t, lf(root+tables))
			if err := Save("theme", `"Nord"`); err != nil {
				t.Fatalf("Save: %v", err)
			}
			got, _ := os.ReadFile(path)
			if string(got) != lf(want) {
				t.Errorf("file after Save:\n%q\nwant:\n%q", got, lf(want))
			}
			cfg, err := Load()
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if cfg.Theme != "Nord" || cfg.Volume != -3 || cfg.Spotify.Bitrate != 160 {
				t.Errorf("after Save: theme=%q volume=%v bitrate=%d", cfg.Theme, cfg.Volume, cfg.Spotify.Bitrate)
			}
		})
	}
}
