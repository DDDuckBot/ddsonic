package config

import "time"

// Overrides holds CLI flag values. Nil pointers mean "not set".
type Overrides struct {
	Volume          *float64
	Shuffle         *bool
	Repeat          *string
	Provider        *string
	Theme           *string
	Visualizer      *string
	EQPreset        *string
	SampleRate      *int
	BufferMs        *int
	ResampleQuality *int
	BitDepth        *int
	Play            *bool
	Simplified      *bool
	HideHelpBar     *bool
	Expanded        *bool
	AudioDevice     *string
	Playlist        *string
	LogLevel        *string
	LowPower        *bool
	// ddsonic: --sleep, the sleep timer's startup duration. It is not a
	// setting: Apply leaves the config alone, and nothing saves it.
	Sleep *time.Duration
}

// Apply merges non-nil overrides into cfg and clamps the result.
func (o Overrides) Apply(cfg *Config) {
	if o.Volume != nil {
		cfg.Volume = *o.Volume
	}
	if o.Shuffle != nil {
		cfg.Shuffle = *o.Shuffle
	}
	if o.Repeat != nil {
		cfg.Repeat = *o.Repeat
	}
	if o.Provider != nil {
		cfg.Provider = *o.Provider
	}
	if o.Theme != nil {
		cfg.Theme = *o.Theme
	}
	if o.Visualizer != nil {
		cfg.Visualizer = *o.Visualizer
	}
	if o.EQPreset != nil {
		cfg.EQPreset = *o.EQPreset
	}
	if o.SampleRate != nil {
		cfg.SampleRate = *o.SampleRate
	}
	if o.BufferMs != nil {
		cfg.BufferMs = *o.BufferMs
	}
	if o.ResampleQuality != nil {
		cfg.ResampleQuality = *o.ResampleQuality
	}
	if o.BitDepth != nil {
		cfg.BitDepth = *o.BitDepth
	}
	if o.Simplified != nil {
		cfg.Simplified = *o.Simplified
	}
	if o.HideHelpBar != nil {
		cfg.HideHelpBar = *o.HideHelpBar
		cfg.Ddsonic.KeyHints = "" // ddsonic (#50): the flag decides over key_hints
	}
	if o.Expanded != nil {
		cfg.Expanded = *o.Expanded
	}
	if o.Play != nil {
		cfg.AutoPlay = *o.Play
	}
	if o.AudioDevice != nil {
		cfg.AudioDevice = *o.AudioDevice
	}
	if o.Playlist != nil {
		cfg.Playlist = *o.Playlist
	}
	if o.LogLevel != nil {
		cfg.LogLevel = *o.LogLevel
	}
	if o.LowPower != nil {
		cfg.LowPower = *o.LowPower
	}
	cfg.clamp()
}
