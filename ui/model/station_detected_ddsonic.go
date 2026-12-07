package model

// ddsonic: what playback detected about the station playing (#297).
//
// The directory's codec and bitrate are what it reported (Reported …). What
// the player's own decoder read from the stream it plays is Detected …, and
// is shown only on the station that is the current playback track and whose
// address is the stream the player has open: not while a switch is still
// opening the next stream, not after Stop. The now-playing title stays the
// player's, which shows only the playing stream's (stream_title_ddsonic.go).
// Nothing is asked of the stream for this; an engine that does not report
// a detected source shows none.

import (
	"strconv"

	"github.com/bjarneo/cliamp/player"
	"github.com/bjarneo/cliamp/playlist"
)

// sourceReporter is the player's view of the stream it plays.
type sourceReporter interface {
	DetectedSource() (path string, f player.SourceFormat, ok bool)
}

// stationIsPlaying reports whether track is the station playing now.
func (m Model) stationIsPlaying(track playlist.Track) bool {
	playing, _ := m.currentPlaybackTrack()
	return m.player != nil && m.player.IsPlaying() && track.Path != "" && track.Path == playing.Path
}

// stationDetected is what the decoder read from the station playing, as
// fields; none when its stream is not the one open or nothing was read.
func (m Model) stationDetected(track playlist.Track) []metadataField {
	r, ok := m.player.(sourceReporter)
	if !ok {
		return nil
	}
	path, f, ok := r.DetectedSource()
	if !ok || path != track.Path {
		return nil
	}
	return []metadataField{
		{"Detected codec", f.Codec},
		{"Detected sample rate", detectedRate(f.SampleRate)},
		{"Detected channels", detectedChannels(f.Channels)},
		{"Detected bit depth", detectedDepth(f.BitDepth)},
	}
}

// detectedDepth is the bits per sample a source declares, "" when unknown.
func detectedDepth(bits int) string {
	if bits <= 0 {
		return ""
	}
	return strconv.Itoa(bits) + "-bit"
}

// detectedRate is a sample rate in kHz, "" when unknown.
func detectedRate(hz int) string {
	if hz <= 0 {
		return ""
	}
	return strconv.FormatFloat(float64(hz)/1000, 'f', -1, 64) + " kHz"
}

// detectedChannels names one or two channels, "" when unknown.
func detectedChannels(n int) string {
	switch {
	case n <= 0:
		return ""
	case n == 1:
		return "Mono"
	case n == 2:
		return "Stereo"
	}
	return strconv.Itoa(n)
}
