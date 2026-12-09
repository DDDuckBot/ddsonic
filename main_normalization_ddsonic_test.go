package main

// ddsonic (#261 §14): Volume Normalization from config.toml to the player.

import (
	"errors"
	"testing"

	"github.com/bjarneo/cliamp/config"
	"github.com/bjarneo/cliamp/player"
)

type fakeNormalizer struct{ set []player.Normalization }

func (f *fakeNormalizer) SetNormalization(n player.Normalization) { f.set = append(f.set, n) }

// Each configured mode reaches the player as its own; anything else is Off.
func TestNormalizationModeForThePlayer(t *testing.T) {
	for mode, want := range map[string]player.Normalization{
		config.NormalizationOff:   player.NormalizationOff,
		config.NormalizationTrack: player.NormalizationTrack,
		config.NormalizationAlbum: player.NormalizationAlbum,
		"":                        player.NormalizationOff,
		"loud":                    player.NormalizationOff,
	} {
		if got := playerNormalization(mode); got != want {
			t.Errorf("%q: %v, want %v", mode, got, want)
		}
	}
}

// The saver writes first and applies only what it wrote: a failed save
// leaves the player as it was.
func TestNormalizationSaverAppliesWhatItSaved(t *testing.T) {
	p := &fakeNormalizer{}
	var wrote []string
	save := normalizationSaver(p, func(mode string) error {
		if mode == config.NormalizationTrack {
			return errors.New("disk full")
		}
		wrote = append(wrote, mode)
		return nil
	})
	if err := save(config.NormalizationAlbum); err != nil {
		t.Fatal(err)
	}
	if err := save(config.NormalizationTrack); err == nil {
		t.Fatal("a failed save reported success")
	}
	if len(wrote) != 1 || len(p.set) != 1 || p.set[0] != player.NormalizationAlbum {
		t.Errorf("wrote %q, set %v; want album written and applied, track neither", wrote, p.set)
	}
}
