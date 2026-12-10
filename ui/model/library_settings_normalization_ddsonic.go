package model

// ddsonic: Settings → Playback → Volume Normalization (#261 §14). It is the
// root volume_normalization: Enter steps through Off, Track and Album and
// saves the choice through main, which also hands it to the player
// (main_ddsonic.go). The player takes the mode as a local track starts, so
// a change applies from the next track; the one playing keeps its level.
// Nothing is sent and no file but config.toml is written.

import "github.com/bjarneo/cliamp/config"

// normalizationChoices are Volume Normalization's values, in the order
// Enter steps through them.
var normalizationChoices = []string{config.NormalizationOff, config.NormalizationTrack, config.NormalizationAlbum}

// libNormalizationSetting is Volume Normalization: the saved mode.
type libNormalizationSetting struct {
	// mode is volume_normalization as loaded, then as last saved; empty is
	// Off.
	mode string
	// save persists and applies a new mode; nil does neither.
	save func(string) error
}

// SetNormalizationSetting sets up Volume Normalization: mode as loaded
// (config.Normalization*), and save what persists a change made in
// Settings and applies it to the player.
func (m *Model) SetNormalizationSetting(mode string, save func(string) error) {
	m.lib.normalization = libNormalizationSetting{mode: mode, save: save}
}

// normalizationLabel is a mode as Volume Normalization shows it.
func normalizationLabel(mode string) string {
	switch mode {
	case config.NormalizationTrack:
		return "Track"
	case config.NormalizationAlbum:
		return "Album"
	}
	return "Off"
}

// libToggleNormalization saves Volume Normalization's next value. A
// failed save keeps the value it had.
func (m *Model) libToggleNormalization() {
	s := &m.lib.normalization
	next := config.NormalizationTrack
	for i, c := range normalizationChoices {
		if c == s.mode {
			next = normalizationChoices[(i+1)%len(normalizationChoices)]
		}
	}
	if s.save != nil {
		if err := s.save(next); err != nil {
			m.status.Errorf(statusTTLDefault, "Volume Normalization not changed: %s", err)
			return
		}
	}
	s.mode = next
	m.libShowSettingValues()
	m.status.Showf(statusTTLMedium, "Volume Normalization: %s from the next track", normalizationLabel(next))
}
