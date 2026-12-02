package main

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/urfave/cli/v3"

	"github.com/bjarneo/cliamp/applog"
	"github.com/bjarneo/cliamp/config"
	"github.com/bjarneo/cliamp/internal/pageretired"
	"github.com/bjarneo/cliamp/internal/ytretired"
	"github.com/bjarneo/cliamp/ui/model"
)

func TestHideProvidersTurnsOffUnsupported(t *testing.T) {
	cfg := config.Config{
		Provider:       "plex",
		Navidrome:      config.NavidromeConfig{URL: "http://nav", User: "u", Password: "p"},
		Lyrion:         config.LyrionConfig{URL: "http://lms"},
		Plex:           config.PlexConfig{URL: "http://plex", Token: "t"},
		Jellyfin:       config.JellyfinConfig{URL: "http://jf", Token: "t"},
		Emby:           config.EmbyConfig{URL: "http://emby", Token: "t"},
		Audiobookshelf: config.AudiobookshelfConfig{URL: "http://abs", Token: "t"},
		Qobuz:          config.QobuzConfig{Enabled: true},
		Tidal:          config.TidalConfig{Enabled: true},
		Yandex:         config.YandexConfig{Enabled: true, Token: "t"},
		Plugins:        map[string]map[string]string{"now-playing": {"enabled": "true"}},
		Spotify:        config.SpotifyConfig{Enabled: true},
	}
	hideProviders(&cfg)

	if cfg.Navidrome.IsSet() || cfg.Lyrion.IsSet() || cfg.Plex.IsSet() || cfg.Jellyfin.IsSet() ||
		cfg.Emby.IsSet() || cfg.Audiobookshelf.IsSet() || cfg.Qobuz.IsSet() || cfg.Tidal.IsSet() ||
		cfg.Yandex.Enabled {
		t.Errorf("an unsupported provider is still configured: %+v", cfg)
	}
	if cfg.Provider != "" {
		t.Errorf("Provider = %q, want the default for an unsupported one", cfg.Provider)
	}
	if !cfg.Spotify.IsSet() {
		t.Errorf("a supported provider lost its config: spotify %+v", cfg.Spotify)
	}
}

func TestHideProvidersKeepsSupportedDefault(t *testing.T) {
	for _, p := range []string{"", "cliamp", "radio", "spotify"} {
		cfg := config.Config{Provider: p}
		if hideProviders(&cfg) || cfg.Provider != p {
			t.Errorf("Provider %q became %q, or was taken for YouTube's", p, cfg.Provider)
		}
	}
	for _, p := range []string{"local", "podcast", "yt", "youtube", "ytmusic", "navidrome", "tidal"} {
		cfg := config.Config{Provider: p, AutoPlay: true}
		retired := hideProviders(&cfg)
		if cfg.Provider != "" {
			t.Errorf("Provider %q kept, want the default", p)
		}
		// Only YouTube's is reported: run then starts no channels in its
		// place, auto_play or not.
		if want := strings.HasPrefix(p, "y"); retired != want {
			t.Errorf("Provider %q: retired start = %v, want %v", p, retired, want)
		}
	}
}

func TestSupportedOnly(t *testing.T) {
	var entries []model.ProviderEntry
	for _, k := range []string{"cliamp", "radio", "local", "podcast", "navidrome", "lyrion", "spotify", "yt", "youtube", "ytmusic"} {
		entries = append(entries, model.ProviderEntry{Key: k})
	}
	var got []string
	for _, e := range supportedOnly(entries) {
		got = append(got, e.Key)
	}
	want := []string{"cliamp", "radio", "local", "spotify"}
	if !slices.Equal(got, want) {
		t.Errorf("supportedOnly kept %v, want %v", got, want)
	}
}

func TestDdsonicOperationsDropRemoved(t *testing.T) {
	ops := ddsonicOperations()
	for _, name := range []string{"mono", "plugin.call", "plugin.commands"} {
		if _, ok := ops.Lookup(name); ok {
			t.Errorf("operation %q is still registered", name)
		}
	}
	for _, name := range []string{"shuffle", "repeat", "provider.list", "provider.load"} {
		if _, ok := ops.Lookup(name); !ok {
			t.Errorf("operation %q went missing", name)
		}
	}
}

// TestProviderFlagNarrowed runs --provider through ddsonicApp's validator and
// upstream's overridesFromFlags, as a real start does.
func TestProviderFlagNarrowed(t *testing.T) {
	parse := func(v string) (config.Overrides, error) {
		app := ddsonicApp()
		var ov config.Overrides
		app.Action = func(_ context.Context, c *cli.Command) error {
			var err error
			ov, err = overridesFromFlags(c)
			return err
		}
		err := app.Run(context.Background(), []string{"ddsonic", "--provider", v})
		return ov, err
	}
	// Every advertised value must survive the whole path, not just the validator.
	for _, v := range append(slices.Clone(startProviders), "Spotify") {
		ov, err := parse(v)
		if err != nil {
			t.Errorf("--provider %s: %v", v, err)
		} else if ov.Provider == nil || *ov.Provider != strings.ToLower(v) {
			t.Errorf("--provider %s: override %v", v, ov.Provider)
		}
	}
	for _, v := range []string{"local", "plex", "podcast", "yt", "abs", "tidal", ""} {
		if _, err := parse(v); err == nil {
			t.Errorf("--provider %q accepted", v)
		}
	}
	// YouTube's keys say why they are refused (the flag's error does not
	// wrap the validator's).
	for _, v := range []string{"yt", "youtube", "ytmusic", "YTMusic"} {
		if _, err := parse(v); err == nil || !strings.Contains(err.Error(), v) || !strings.Contains(err.Error(), ytretired.ErrRetired.Error()) {
			t.Errorf("--provider %s: err = %v, want the retirement", v, err)
		}
	}
}

// The YouTube settings config.toml still has are named once at startup, in
// the status line; a config without them says nothing.
func TestRetiredYouTubeNotice(t *testing.T) {
	applog.Drain()
	retiredYouTubeNotice(nil)
	if got := applog.Drain(); len(got) != 0 {
		t.Errorf("no retired settings, yet the status line got %q", got)
	}
	retiredYouTubeNotice([]string{"[ytmusic]", "youtube_refresh"})
	got := applog.Drain()
	if len(got) != 1 || got[0].Text != "config.toml: [ytmusic], youtube_refresh ignored: "+ytretired.ErrRetired.Error() {
		t.Errorf("status line = %q", got)
	}
}

// The retired search commands are refused by name, whatever follows them;
// anything else, including a file named like one further on, is not.
func TestRetiredSearch(t *testing.T) {
	for _, tt := range []struct {
		args []string
		want error
	}{
		{[]string{"search", "never gonna"}, ytretired.ErrRetired},
		{[]string{"search"}, ytretired.ErrRetired},
		{[]string{"search-sc", "lofi", "beats"}, pageretired.ErrRetired},
		{[]string{"search-sc"}, pageretired.ErrRetired},
	} {
		err := retiredSearch(tt.args)
		if !errors.Is(err, tt.want) || !strings.Contains(err.Error(), tt.args[0]+":") {
			t.Errorf("retiredSearch(%q) = %v, want %v naming the command", tt.args, err, tt.want)
		}
	}
	for _, args := range [][]string{nil, {"song.mp3"}, {"song.mp3", "search-sc"}, {"https://example.com/radio.mp3"}} {
		if err := retiredSearch(args); err != nil {
			t.Errorf("retiredSearch(%q) = %v, want nil", args, err)
		}
	}
}
