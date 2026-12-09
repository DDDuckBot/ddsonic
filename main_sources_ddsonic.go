package main

// ddsonic: music sources turned off in config.toml (#318), applied at
// launch only. A disabled source keeps its provider for what asks for it by
// name (the command line, IPC, a queue already playing), but the library
// lists it nowhere, Search has no tab for it, and its catalog sync and
// directory never start (openCatalog). Its settings, sign-in, favorites
// and pins are left as they are; a pin of it is hidden (library/pins.go).

import (
	"slices"

	"github.com/bjarneo/cliamp/config"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/ui/model"
)

// enabledProviders is providers without Radio's when Radio is off: the
// directory's provider and the cliamp radio channels. The player would
// otherwise start on the channels' view and fetch their list. Spotify is
// absent already; Local's provider stays, as it also keeps the playlists
// the command line and IPC load by name.
func enabledProviders(providers []model.ProviderEntry, cfg config.Config) []model.ProviderEntry {
	if cfg.SourceEnabled(config.SourceRadio) {
		return providers
	}
	return slices.DeleteFunc(slices.Clone(providers), func(p model.ProviderEntry) bool {
		return p.Key == "cliamp" || p.Key == "radio"
	})
}

// enabledSources is src without the sources cfg turns off. Spotify is
// already absent: main constructs no Spotify provider when it is off.
func enabledSources(src library.Sources, cfg config.Config) library.Sources {
	if !cfg.SourceEnabled(config.SourceLocal) {
		src.Local, src.MusicDir, src.LocalFavorites = nil, "", nil
	}
	if !cfg.SourceEnabled(config.SourceRadio) {
		src.Radio, src.Channels, src.ChannelFavorites, src.RadioDirectory, src.RecentlyPlayed = nil, nil, nil, nil, nil
	}
	return src
}

// startsLiveChannels reports whether a launch given nothing to play starts
// the cliamp radio channels on its own: Radio as the start provider, or
// the channels' view with the daemon or auto-play. Never while Radio is
// off, nor when the start provider was YouTube's, retired.
func startsLiveChannels(cfg config.Config, defaultProvider string, daemon, retiredStart bool) bool {
	if !cfg.SourceEnabled(config.SourceRadio) {
		return false
	}
	return defaultProvider == "radio" ||
		defaultProvider == "cliamp" && (daemon || cfg.AutoPlay) && !retiredStart
}

// setSourceSettings sets up Settings → Music Sources → each source's
// Enabled as this launch started it, saved by save. Spotify without a
// [spotify] section is not set up.
func setSourceSettings(m *model.Model, cfg config.Config, save func(source string, on bool) error) {
	for _, source := range config.Sources {
		on, setUp := cfg.SourceEnabled(source), true
		if source == config.SourceSpotify {
			on, setUp = cfg.Spotify.IsSet(), cfg.Spotify.Enabled
		}
		m.SetSourceEnabledSetting(source, on, setUp, save)
	}
}
