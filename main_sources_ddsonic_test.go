package main

// ddsonic: a music source turned off in config.toml (#318) starts with no
// library entry, no search tab and no catalog sync of its own; Settings is
// still there with every source off, and a source's saved pins stay.

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/config"
	"github.com/bjarneo/cliamp/external/radio"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/ui/model"
)

// sourceHome is an isolated home with a music folder Local would index.
func sourceHome(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("DDSONIC_CONFIG_DIR", filepath.Join(home, "config"))
	music := filepath.Join(home, "Music")
	if err := os.MkdirAll(music, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_MUSIC_DIR", music)
}

// rootTitles are the titles of root's rows.
func rootTitles(t *testing.T, root library.Level) []string {
	t.Helper()
	rows, err := root.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range rows {
		out = append(out, e.Title)
	}
	return out
}

// startupLibrary builds the library as run does for cfg, from a Radio and a
// Local that are both constructed, and returns its root and the catalog's
// synced providers.
func startupLibrary(t *testing.T, cfg config.Config, pins []string) (library.Level, []string) {
	t.Helper()
	rp := radio.New(radio.Options{Favorites: radio.LoadFavorites(), Country: radio.CountryDeclined})
	providers := []model.ProviderEntry{
		{Key: "cliamp", Provider: radio.NewChannels()},
		{Key: "radio", Provider: rp},
		{Key: "local", Provider: fakePlayer{"Local"}},
	}
	rt := openCatalog(nil, rp, cfg)
	t.Cleanup(rt.close)
	var synced []string
	for p := range rt.providers {
		synced = append(synced, p)
	}
	slices.Sort(synced)
	src := librarySources(providers, "", rt)
	src.RadioDirectory = rt.radioDirectory()
	src.Pins = libraryPins(pins)
	return library.Root(enabledSources(src, cfg)), synced
}

func TestDisabledSourcesStartHidden(t *testing.T) {
	sourceHome(t)
	root, synced := startupLibrary(t, config.Config{}, nil)
	if got := rootTitles(t, root); !slices.Contains(got, "Local") || !slices.Contains(got, "Radio") {
		t.Fatalf("enabled sources: root %v, want Local and Radio", got)
	}
	if !slices.Equal(synced, []string{catalog.Local, catalog.Radio}) {
		t.Fatalf("enabled sources sync %v", synced)
	}

	var off config.Config
	off.Local.Disabled, off.Radio.Disabled, off.Spotify.Disabled = true, true, true
	pins := []string{"radio", "local"}
	root, synced = startupLibrary(t, off, pins)
	got := rootTitles(t, root)
	for _, hidden := range []string{"Local", "Radio", "Pinned"} {
		if slices.Contains(got, hidden) {
			t.Errorf("every source off: root %v lists %s", got, hidden)
		}
	}
	if !slices.Contains(got, "Settings") {
		t.Errorf("every source off: root %v, want Settings", got)
	}
	if len(synced) != 0 {
		t.Errorf("every source off still syncs %v", synced)
	}
	if p := libraryPins(pins); len(p.List()) != 2 {
		t.Errorf("pins of disabled sources were dropped: %v", p.List())
	}

	// Search offers no tab of a disabled source.
	rows, _ := root.Load(context.Background())
	for _, e := range rows {
		if e.Title != "Search" || e.Open == nil {
			continue
		}
		sl, ok := e.Open.(interface{ Sources() []string })
		if !ok {
			t.Fatal("Search lists no sources")
		}
		for _, s := range sl.Sources() {
			if s == catalog.Local || s == catalog.Radio || s == catalog.Spotify {
				t.Errorf("Search offers %s, turned off", s)
			}
		}
	}
}

// Radio off never starts the cliamp radio channels on its own.
func TestDisabledRadioStartsNoChannels(t *testing.T) {
	var cfg config.Config
	cfg.AutoPlay = true
	if !startsLiveChannels(cfg, "cliamp", false, false) {
		t.Fatal("auto-play on the channels: want them started")
	}
	cfg.Radio.Disabled = true
	for _, p := range []string{"cliamp", "radio"} {
		if startsLiveChannels(cfg, p, false, true) || startsLiveChannels(cfg, p, true, false) {
			t.Errorf("Radio off, start provider %s: channels started", p)
		}
	}
}

// With Radio off, the player is handed neither Radio nor the cliamp radio
// channels: the start view would otherwise list the channels, fetching
// them, as its first provider.
func TestDisabledRadioLeavesTheProviders(t *testing.T) {
	providers := []model.ProviderEntry{{Key: "cliamp"}, {Key: "radio"}, {Key: "local"}, {Key: "spotify"}}
	keys := func(ps []model.ProviderEntry) (out []string) {
		for _, p := range ps {
			out = append(out, p.Key)
		}
		return out
	}
	if got := keys(enabledProviders(providers, config.Config{})); !slices.Equal(got, []string{"cliamp", "radio", "local", "spotify"}) {
		t.Errorf("all on: %v", got)
	}
	var off config.Config
	off.Radio.Disabled, off.Local.Disabled = true, true
	// Local's provider stays: it also keeps the playlists the command line
	// and IPC load by name.
	if got := keys(enabledProviders(providers, off)); !slices.Equal(got, []string{"local", "spotify"}) {
		t.Errorf("Radio off: %v, want [local spotify]", got)
	}
}
