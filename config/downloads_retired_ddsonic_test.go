package config

// ddsonic: [downloads] chose where Track Save copied tracks. Track Save was
// retired, and the setting with it: a config.toml that still has it, in any
// form TOML allows, loads with its other settings, and ddsonic neither acts
// on it nor rewrites it.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRetiredDownloadsSettingIsReadPast(t *testing.T) {
	for name, downloads := range map[string]string{
		"section":      "[downloads]\ndirectory = \"/home/you/Music/ddmus\"\n",
		"empty":        "[downloads]\ndirectory = \"\"\n",
		"relative":     "[downloads]\ndirectory = \"~/Music\"\n",
		"dotted":       "downloads.directory = \"/home/you/Music/ddmus\"\n",
		"inline table": "downloads = { directory = \"/home/you/Music/ddmus\" }\n",
		"unknown key":  "[downloads]\ndirectory = \"/x\"\nformat = 3\n",
	} {
		t.Run(name, func(t *testing.T) {
			home := withHome(t)
			dir := filepath.Join(home, ".config", "ddsonic")
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			// Top-level keys must come before any table.
			top, tables := "volume = -9\nshuffle = true\n", "\n[spotify]\nclient_id = \"abc\"\n\n[ddsonic]\nsleep_fade_seconds = 12\n"
			body := top + tables + "\n" + downloads
			if !strings.HasPrefix(downloads, "[") {
				body = top + downloads + tables
			}
			path := filepath.Join(dir, "config.toml")
			if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}

			if err := CheckSyntax(); err != nil {
				t.Fatalf("CheckSyntax: %v", err)
			}
			cfg, err := Load()
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			if cfg.Volume != -9 || !cfg.Shuffle || !cfg.Spotify.Enabled || cfg.Spotify.ClientID != "abc" || cfg.Ddsonic.SleepFade != 12*time.Second {
				t.Errorf("live settings lost: volume=%v shuffle=%v spotify=%+v fade=%v",
					cfg.Volume, cfg.Shuffle, cfg.Spotify, cfg.Ddsonic.SleepFade)
			}
			if after, _ := os.ReadFile(path); string(after) != body {
				t.Errorf("Load changed the file:\n%s", after)
			}
			if _, err := os.Stat(filepath.Join(home, "Music")); !os.IsNotExist(err) {
				t.Errorf("a Music folder appeared (stat: %v)", err)
			}

			// Saving a live setting keeps the retired one as written.
			if err := Save("volume", "-3"); err != nil {
				t.Fatalf("Save: %v", err)
			}
			after := readConfig(t, home)
			if !strings.Contains(after, downloads) {
				t.Errorf("Save rewrote the downloads setting:\n%s", after)
			}
			if cfg, err := Load(); err != nil || cfg.Volume != -3 {
				t.Errorf("after Save: volume=%v err=%v", cfg.Volume, err)
			}
		})
	}
}
