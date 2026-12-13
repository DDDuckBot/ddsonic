package player

import "github.com/gopxl/beep/v2"

// resampleSource makes s finite and converts it from 'from' to 'to' with
// beep's resampler, or passes it on when the rates match. It changes no
// level: the headroom for the resampler's overshoot is the shared bus's
// (outputReserve, headroom_ddsonic.go), applied once to every route,
// resampled or not.
// ddsonic (#330): s is made finite first (finite_ddsonic.go): native files
// and HTTP, custom sources and each chained Vorbis stream all come through
// here before the resampler and the chain's other state.
func resampleSource(quality int, from, to beep.SampleRate, s beep.Streamer) beep.Streamer {
	s = &finiteStreamer{s: s}
	if from == to {
		return s
	}
	return beep.Resample(quality, from, to, s)
}
