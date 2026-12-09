package main

// ddsonic: #319. The Library's pins come from config.toml's library_pins
// and are saved back there.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/config"
	"github.com/bjarneo/cliamp/library"
)

func TestLibraryPinsLoadFromAndSaveToConfig(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DDSONIC_CONFIG_DIR", dir)
	path := filepath.Join(dir, "config.toml")
	// An unknown destination and a repeat are dropped; the rest keep their order.
	if err := os.WriteFile(path, []byte(`library_pins = ["radio/recently-played", "local/playlists/mine", "sounds", "radio/discover/trending-stations", "local/discover/genres/rock", "radio/recently-played"]`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	pins := libraryPins(cfg.Ddsonic.LibraryPins)
	want := []library.Pin{{Source: catalog.Radio, Dest: library.DestRecentlyPlayed}, {Source: library.SoundsSource}, {Source: catalog.Radio, Dest: "discover/trending-stations"}}
	if got := pins.List(); !slices.Equal(got, want) {
		t.Fatalf("pins = %v, want %v", got, want)
	}

	if err := saveLibraryPins([]library.Pin{{Source: library.SoundsSource}, {Source: catalog.Local, Dest: library.DestAlbums}, {Source: library.SoundsSource, Dest: library.DestGeneratedNoise}}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(data)); got != `library_pins = ["sounds", "local/albums", "sounds/generated-noise"]` {
		t.Errorf("config.toml = %q", got)
	}
}
