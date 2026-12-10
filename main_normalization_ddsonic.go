package main

// ddsonic: Volume Normalization (#261 §14), from config.toml to the player.
// The player takes the mode as a local track starts (player/replaygain_ddsonic.go).

import (
	"github.com/bjarneo/cliamp/config"
	"github.com/bjarneo/cliamp/player"
)

// playerNormalization is volume_normalization as the player's mode; an
// unknown value is Off.
func playerNormalization(mode string) player.Normalization {
	switch mode {
	case config.NormalizationTrack:
		return player.NormalizationTrack
	case config.NormalizationAlbum:
		return player.NormalizationAlbum
	}
	return player.NormalizationOff
}

// normalizationSaver is Settings → Playback → Volume Normalization's save:
// save writes volume_normalization, and then the player takes the mode for
// the next track. A failed save applies nothing.
func normalizationSaver(p interface{ SetNormalization(player.Normalization) }, save func(string) error) func(string) error {
	return func(mode string) error {
		if err := save(mode); err != nil {
			return err
		}
		p.SetNormalization(playerNormalization(mode))
		return nil
	}
}
