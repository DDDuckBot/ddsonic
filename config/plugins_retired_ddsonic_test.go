package config

// ddsonic: Lua plugins were retired, and their [plugins] and [plugins.*]
// settings with them: a config.toml that still has them, in any form TOML
// allows, loads with its other settings, none of their keys is taken for a
// player setting, and ddsonic neither acts on them nor rewrites them.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRetiredPluginSettingsAreReadPast(t *testing.T) {
	for name, plugins := range map[string]string{
		"allowlist":        "[plugins]\nenabled = [\"now-playing\"]\n",
		"plugin section":   "[plugins.lastfm]\napi_key = \"abc\"\n",
		"player key names": "[plugins.x]\nvolume = 7\nshuffle = false\ntheme = \"nord\"\n",
		"unset variable":   "[plugins.lastfm]\napi_key = \"${DDSONIC_TEST_UNSET_PLUGIN_KEY}\"\n",
		"dotted":           "plugins.lastfm.api_key = \"abc\"\n",
		"inline table":     "plugins = { lastfm = { api_key = \"abc\" } }\n",
	} {
		t.Run(name, func(t *testing.T) {
			home := withHome(t)
			dir := filepath.Join(home, ".config", "ddsonic")
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			// Top-level keys must come before any table.
			top, tables := "volume = -9\nshuffle = true\n", "\n[spotify]\nclient_id = \"abc\"\n\n[ddsonic]\nsleep_fade_seconds = 12\n"
			body := top + tables + "\n" + plugins
			if !strings.HasPrefix(plugins, "[") {
				body = top + plugins + tables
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
			if cfg.Volume != -9 || !cfg.Shuffle || cfg.Theme != "" || !cfg.Spotify.Enabled || cfg.Spotify.ClientID != "abc" || cfg.Ddsonic.SleepFade != 12*time.Second {
				t.Errorf("live settings changed: volume=%v shuffle=%v theme=%q spotify=%+v fade=%v",
					cfg.Volume, cfg.Shuffle, cfg.Theme, cfg.Spotify, cfg.Ddsonic.SleepFade)
			}
			if after, _ := os.ReadFile(path); string(after) != body {
				t.Errorf("Load changed the file:\n%s", after)
			}

			// Saving a live setting keeps the plugin settings as written.
			if err := Save("volume", "-3"); err != nil {
				t.Fatalf("Save: %v", err)
			}
			after := readConfig(t, home)
			if !strings.Contains(after, plugins) {
				t.Errorf("Save rewrote the plugin settings:\n%s", after)
			}
			if cfg, err := Load(); err != nil || cfg.Volume != -3 {
				t.Errorf("after Save: volume=%v err=%v", cfg.Volume, err)
			}
		})
	}
}
