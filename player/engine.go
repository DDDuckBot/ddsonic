package player

import "time"

// Engine is the interface used by the TUI model to control audio playback.
// It is satisfied by *Player and can be replaced with a mock for testing.
type Engine interface {
	// Playback control
	Play(path string, knownDuration time.Duration) error
	PlayAt(path string, knownDuration, offset time.Duration) error
	SetPlaybackGeneration(generation uint64)
	PlayAtForGeneration(path string, knownDuration, offset time.Duration, generation uint64) error
	Preload(path string, knownDuration time.Duration) error
	BeginPreload() uint64
	PreloadForGeneration(path string, knownDuration time.Duration, generation uint64) error
	ClearPreload()
	Stop()
	Close()
	TogglePause()

	// Seeking
	Seek(d time.Duration) error

	// State queries
	IsPlaying() bool
	IsPaused() bool
	Drained() bool
	HasPreload() bool
	Seekable() bool
	IsStreamSeek() bool
	GaplessAdvanced() bool
	LastPlayed() FinishedTrack // ddsonic: the track the consumed GaplessAdvanced left (#330)

	// Position and duration
	Position() time.Duration
	Duration() time.Duration
	PositionAndDuration() (time.Duration, time.Duration)

	// Volume
	SetVolume(db float64)
	Volume() float64
	SetMuted(on bool) // ddsonic: #274
	Muted() bool

	// Speed
	SetSpeed(ratio float64)
	Speed() float64

	// Mono
	ToggleMono()
	Mono() bool

	// EQ
	SetEQBand(band int, dB float64)
	EQBands() [10]float64

	// Stream info
	StreamErr() error
	StreamTitle() string
	StreamTitleEvidence() StreamTitleEvidence // ddsonic: stream_title_ddsonic.go
	StreamBytes() (downloaded, total int64)

	// Audio samples for visualizer
	SamplesInto(dst []float64) int
	WaveformSamplesInto(dst []float64) int
	StereoSamplesInto(dst [][2]float64) int
	SampleRate() int
}

// Compile-time check that *Player satisfies Engine.
var _ Engine = (*Player)(nil)
