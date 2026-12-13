package player

import (
	"math"
	"sync/atomic"

	"github.com/gopxl/beep/v2"
)

// volumeStreamer applies dB gain and optional mono downmix to an audio stream.
// Volume and mono are read via atomic operations, eliminating mutex contention
// with the UI thread on the audio hot path.
type volumeStreamer struct {
	s          beep.Streamer
	vol        *atomic.Uint64 // dB stored as Float64bits
	mono       *atomic.Bool
	muted      *atomic.Bool // ddsonic: gain 0, apart from vol (#274); nil is never muted
	cachedDB   float64      // last dB value used to compute cachedGain; starts NaN to force first compute
	cachedGain float64      // precomputed linear gain = outputReserve × 10^(dB/20)

	fade *fadeGain // ddsonic: the sleep timer's fade-out, after the volume (fade_ddsonic.go)

	// ddsonic (#330): the gain ramp (gain_ramp_ddsonic.go). The audio
	// goroutine's own state.
	ramp   int     // samples a change takes to reach its level; 0 is at once
	gain   float64 // the gain the last sample got
	target float64 // the gain the stage is going to
	step   float64 // added per sample during a ramp
	left   int     // samples left in the ramp
	primed bool    // a sample has been processed: the first buffer is at its level
}

func (v *volumeStreamer) Stream(samples [][2]float64) (int, bool) {
	n, ok := v.s.Stream(samples)
	if n == 0 {
		return 0, ok
	}
	// ddsonic (#274): the mute before the volume. The user's commands store
	// the volume before releasing the mute (setVolumeByUser), so a buffer
	// that sees the release also sees the new level, never the old one.
	muted := v.muted != nil && v.muted.Load()
	db := math.Float64frombits(v.vol.Load())
	mono := v.mono.Load()
	// Recompute gain only when volume changes (rare) instead of every Stream() call.
	// ddsonic (#330): the common headroom is part of the gain, so every
	// route gets it once (headroom_ddsonic.go).
	if db != v.cachedDB {
		v.cachedGain = outputReserve * math.Pow(10, db/20)
		v.cachedDB = db
	}
	target := v.cachedGain
	if muted { // ddsonic: true silence, whatever the volume
		target = 0
	}
	// ddsonic (#330): a new target ramps from the last sample's gain over
	// v.ramp samples; a mute, the first buffer and a stage with no ramp
	// take it at once (gain_ramp_ddsonic.go).
	switch {
	case muted || !v.primed || v.ramp <= 0:
		v.gain, v.left, v.primed = target, 0, true
	case target != v.target:
		v.step = (target - v.gain) / float64(v.ramp)
		v.left = v.ramp
	}
	v.target = target
	for i := range n {
		if v.left > 0 {
			v.left--
			if v.left == 0 {
				v.gain = v.target // exactly the level, whatever the rounding
			} else {
				v.gain += v.step
			}
		}
		gain := v.gain
		samples[i][0] *= gain
		samples[i][1] *= gain
		if mono {
			mid := (samples[i][0] + samples[i][1]) / 2
			samples[i][0] = mid
			samples[i][1] = mid
		}
	}
	v.fade.apply(samples[:n]) // ddsonic: fade_ddsonic.go
	return n, ok
}

func (v *volumeStreamer) Err() error { return v.s.Err() }
