package main

// ddsonic: the providers ddsonic 1.0 supports. The rest are cliamp's, and the
// owner removed their entry points for 1.0 (docs/ddsonic/cli-audit.md): their
// sections stay in config.toml untouched, but ddsonic constructs none of them,
// and neither the library, --provider, IPC nor a hotkey reaches them. Lua
// plugins were retired outright. main.go calls in through tagged lines.

import (
	"fmt"
	"slices"
	"strings"

	"github.com/bjarneo/cliamp/applog"
	"github.com/bjarneo/cliamp/config"
	"github.com/bjarneo/cliamp/internal/pageretired"
	"github.com/bjarneo/cliamp/internal/ytretired"
	"github.com/bjarneo/cliamp/ipc"
	"github.com/bjarneo/cliamp/ui/model"
)

// supportedProviders are the provider keys ddsonic ships; "cliamp" is cliamp
// radio's channels, which ddsonic keeps. YouTube Music ("ytmusic") was
// retired, with its code (docs/ddsonic/youtube.md).
var supportedProviders = []string{"cliamp", "radio", "local", "spotify"}

// startProviders are the supported providers ddsonic can start in (--provider,
// provider = in config.toml): upstream never offered Local as one.
var startProviders = []string{"cliamp", "radio", "spotify"}

// hideProviders turns the unsupported providers off in cfg, in memory, so
// main constructs none of them. A start provider ddsonic doesn't offer falls
// back to the default. It reports whether that start provider was YouTube's,
// retired: ddsonic then opens its start view but plays nothing on its own,
// so that no other provider's content takes YouTube's place.
func hideProviders(cfg *config.Config) (retiredStart bool) {
	cfg.Navidrome = config.NavidromeConfig{}
	cfg.Lyrion = config.LyrionConfig{}
	cfg.Plex = config.PlexConfig{}
	cfg.Jellyfin = config.JellyfinConfig{}
	cfg.Emby = config.EmbyConfig{}
	cfg.Audiobookshelf = config.AudiobookshelfConfig{}
	cfg.Qobuz = config.QobuzConfig{}
	cfg.Tidal = config.TidalConfig{}
	cfg.Yandex = config.YandexConfig{}
	if !slices.Contains(startProviders, cfg.Provider) {
		retiredStart = retiredProvider(cfg.Provider)
		cfg.Provider = ""
	}
	return retiredStart
}

// retiredProvider reports whether v names YouTube's start provider.
func retiredProvider(v string) bool {
	switch strings.ToLower(v) {
	case "yt", "youtube", "ytmusic":
		return true
	}
	return false
}

// supportedOnly drops any provider main builds that ddsonic does not ship.
// The podcast directory is no longer built, and NAVIDROME_* and LYRION_*
// build nothing (#302).
func supportedOnly(providers []model.ProviderEntry) []model.ProviderEntry {
	return slices.DeleteFunc(providers, func(p model.ProviderEntry) bool {
		return !slices.Contains(supportedProviders, p.Key)
	})
}

// ddsonicOperations is the IPC registry without what 1.0 removed: mono (the
// UI dropped it in M8). The plugin operations left with Lua plugins. It adds
// the sleep timer, which only the TUI has.
func ddsonicOperations() *ipc.OperationRegistry {
	ops := ipc.DefaultOperationRegistry()
	ops.Unregister("mono")
	ops.Register(sleepOperation) // the sleep timer (sleep_cli_ddsonic.go)
	return ops
}

// validProvider is --provider's validator: only the start providers.
func validProvider(v string) error {
	if slices.Contains(startProviders, strings.ToLower(v)) {
		return nil
	}
	if retiredProvider(v) {
		return ytretired.ErrRetired // the flag's own error names the value
	}
	return fmt.Errorf("--provider must be %s (got %q)", strings.Join(startProviders, ", "), v)
}

// retiredYouTubeNotice says, once at startup, that the YouTube settings
// config.toml still has are ignored. The file is left as it is: removing
// them is up to you.
func retiredYouTubeNotice(settings []string) {
	if len(settings) == 0 {
		return
	}
	msg := fmt.Sprintf("config.toml: %s ignored: %v", strings.Join(settings, ", "), ytretired.ErrRetired)
	applog.Info("%s", msg)
	applog.Status("%s", msg)
}

// retiredSearch refuses the retired search commands given as the first
// positional argument: "search" searched YouTube, and "search-sc"
// SoundCloud through yt-dlp. Nothing is searched or played in their place.
func retiredSearch(positional []string) error {
	if len(positional) == 0 {
		return nil
	}
	switch positional[0] {
	case "search":
		return fmt.Errorf("search: %w", ytretired.ErrRetired)
	case "search-sc":
		return fmt.Errorf("search-sc: %w", pageretired.ErrRetired)
	}
	return nil
}
