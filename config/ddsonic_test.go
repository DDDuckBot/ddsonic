// ddsonic: tests for ddsonic's own settings: root keys, [spotify] refresh
// and [radio] directory_refresh (#318). canonical_ddsonic_test.go has the
// layout's own tests.

package config

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// TestLoadRecordsRetiredYouTube: the YouTube settings a config.toml still
// has are read past and named, so startup can say they are ignored; the
// rest of the file is read as before, and the file itself is not written.
func TestLoadRecordsRetiredYouTube(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	path := filepath.Join(os.Getenv("HOME"), ".config", "ddsonic", "config.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	const file = "provider = \"ytmusic\"\n\n[ytmusic]\nenabled = true\ncookies_from = \"firefox\"\nexpand_playlist = false\n\n" +
		"[spotify]\nbitrate = 160\nrefresh = \"3h\"\n\n[YouTube]\nclient_id = \"id\"\n\n[ddsonic]\nyoutube_refresh = \"6h\"\n" +
		"youtube_playlists = [\"PLa\"]\n"
	if err := os.WriteFile(path, []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	// The retired [ddsonic] table's YouTube keys are read past with it.
	want := []string{`provider = "ytmusic"`, "[ytmusic]", "[youtube]"}
	if !slices.Equal(cfg.Ddsonic.RetiredYouTube, want) {
		t.Errorf("RetiredYouTube = %q, want %q", cfg.Ddsonic.RetiredYouTube, want)
	}
	if cfg.Spotify.Bitrate != 160 || cfg.Ddsonic.SpotifyRefresh != 3*time.Hour {
		t.Errorf("the other settings were not read: spotify %+v, ddsonic %+v", cfg.Spotify, cfg.Ddsonic)
	}
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != file || !after.ModTime().Equal(before.ModTime()) || after.Mode() != before.Mode() {
		t.Errorf("Load changed config.toml:\n%s", got)
	}

	// A file without them names none.
	if err := os.WriteFile(path, []byte("[spotify]\nbitrate = 160\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if cfg, err := Load(); err != nil || cfg.Ddsonic.RetiredYouTube != nil {
		t.Errorf("RetiredYouTube = %q (err %v), want none", cfg.Ddsonic.RetiredYouTube, err)
	}
}

// border and artwork are both on by default and read the same way.
// TestLoadReadsPastRetiredPageProviders: a config.toml written for the
// SoundCloud, Mixcloud or NetEase providers, which were retired with yt-dlp,
// still loads. Their sections are read past like any section ddsonic does
// not use, the rest of the file is read as before, and the file is not
// written.
func TestLoadReadsPastRetiredPageProviders(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	path := filepath.Join(os.Getenv("HOME"), ".config", "ddsonic", "config.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	const file = "[soundcloud]\nenabled = true\nuser = \"me\"\ncookies_from = \"firefox\"\n\n" +
		"[mixcloud]\nenabled = true\nstyles = [\n  \"house\",\n]\nmax_items = 40\n\n" +
		"[netease]\nenabled = true\ncookies_from = \"chrome\"\nuser_id = \"1\"\n\n" +
		"[spotify]\nbitrate = 160\nrefresh = \"3h\"\n"
	if err := os.WriteFile(path, []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Spotify.Bitrate != 160 || cfg.Ddsonic.SpotifyRefresh != 3*time.Hour || cfg.Ddsonic.RetiredYouTube != nil {
		t.Errorf("spotify %+v, ddsonic %+v", cfg.Spotify, cfg.Ddsonic)
	}
	if got, _ := os.ReadFile(path); string(got) != file {
		t.Errorf("Load changed config.toml:\n%s", got)
	}
}

func TestLoadDdsonicBooleans(t *testing.T) {
	for _, key := range []string{"border", "artwork"} {
		for _, tt := range []struct {
			name string
			val  string // "" leaves the key out
			want bool
		}{
			{"on by default", "", true},
			{"off", "false", false},
			{"on", "true", true},
			{"invalid keeps the default", `"maybe"`, true},
		} {
			t.Run(key+"/"+tt.name, func(t *testing.T) {
				t.Setenv("HOME", t.TempDir())
				path := filepath.Join(os.Getenv("HOME"), ".config", "ddsonic", "config.toml")
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				toml := ""
				if tt.val != "" {
					toml = key + " = " + tt.val + "\n"
				}
				if err := os.WriteFile(path, []byte(toml), 0o644); err != nil {
					t.Fatal(err)
				}
				cfg, err := Load()
				if err != nil {
					t.Fatal(err)
				}
				got := map[string]bool{"border": cfg.Ddsonic.Border, "artwork": cfg.Ddsonic.Artwork}[key]
				if got != tt.want {
					t.Errorf("%s = %v, want %v", key, got, tt.want)
				}
			})
		}
	}
}

// TestLoadIgnoresOldDdmusSection: the section was [ddmus] up to v1.0.0-rc.1.
// ddsonic has no alias for it (docs/ddsonic/files.md says to rename the
// header by hand), so its keys must not reach the config.
func TestLoadIgnoresOldDdmusSection(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	path := filepath.Join(os.Getenv("HOME"), ".config", "ddsonic", "config.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	old := "[ddmus]\nspotify_refresh = \"45m\"\nyoutube_refresh = \"6h\"\nyoutube_playlists = [\"PLabc\"]\nborder = false\nartwork = false\n"
	if err := os.WriteFile(path, []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	want := defaultDdsonicConfig()
	got := cfg.Ddsonic
	if got.SpotifyRefresh != want.SpotifyRefresh || len(got.RetiredYouTube) != 0 ||
		got.Border != want.Border || got.Artwork != want.Artwork {
		t.Errorf("a [ddmus] section changed the config: got %+v, want the defaults %+v", got, want)
	}
}

// netease_lyrics is off by default and on only when set to true (#136).
func TestLoadNetEaseLyrics(t *testing.T) {
	for _, tt := range []struct {
		name string
		toml string
		want bool
	}{
		{"off by default", "", false},
		{"off without the key", "border = true\n", false},
		{"on", "netease_lyrics = true\n", true},
		{"off", "netease_lyrics = false\n", false},
		{"invalid keeps it off", "netease_lyrics = \"yes\"\n", false},
		{"not from another section", "[lyrics]\nnetease_lyrics = true\n", false},
		{"not from the retired [ddsonic]", "[ddsonic]\nnetease_lyrics = true\n", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			path := filepath.Join(os.Getenv("HOME"), ".config", "ddsonic", "config.toml")
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(tt.toml), 0o644); err != nil {
				t.Fatal(err)
			}
			cfg, err := Load()
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Ddsonic.NetEaseLyrics != tt.want {
				t.Errorf("NetEaseLyrics = %v, want %v", cfg.Ddsonic.NetEaseLyrics, tt.want)
			}
		})
	}
}

// metadata_enrichment is off by default and on only when set to true; an
// invalid value keeps it off. Off, main builds no lookup service
// (main_metadata_ddsonic_test.go).
func TestLoadMetadataEnrichment(t *testing.T) {
	for _, tt := range []struct {
		name string
		toml string
		want bool
	}{
		{"off by default", "", false},
		{"off without the key", "artwork = true\n", false},
		{"on", "metadata_enrichment = true\n", true},
		{"off", "metadata_enrichment = false\n", false},
		{"invalid keeps it off", "metadata_enrichment = \"yes\"\n", false},
		{"not from another section", "[spotify]\nmetadata_enrichment = true\n", false},
		{"not from the retired [ddsonic]", "[ddsonic]\nmetadata_enrichment = true\n", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			path := filepath.Join(os.Getenv("HOME"), ".config", "ddsonic", "config.toml")
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(tt.toml), 0o644); err != nil {
				t.Fatal(err)
			}
			cfg, err := Load()
			if err != nil {
				t.Fatal(err)
			}
			if cfg.Ddsonic.MetadataEnrichment != tt.want {
				t.Errorf("MetadataEnrichment = %v, want %v", cfg.Ddsonic.MetadataEnrichment, tt.want)
			}
		})
	}
}
