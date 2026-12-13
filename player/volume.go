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
	gain := v.cachedGain
	if muted { // ddsonic: true silence, whatever the volume
		gain = 0
	}
	for i := range n {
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
