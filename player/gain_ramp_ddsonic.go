package player

// ddsonic (#330, Golden Ears F11): the volume stage's gain ramp. A new
// volume, or the release of a mute, reaches its level over gainRamp of
// samples instead of in one step from one sample to the next, so a level
// change does not click. Mute stays immediate: the first sample a buffer
// processes after the mute is silent. The ramp is counted in samples at
// the output rate, so it is the same length in time at every rate, and it
// is the audio's own: a buffer read ahead, a pause or a stall neither
// shortens nor stretches it.
//
// Volume() and Muted() are the targets the user set, at once; only the
// samples approach them. The ramp lives in the stage after the gapless
// streamer, so a track boundary does not interrupt it, and the sleep
// fade multiplies whatever the ramp gives (fade_ddsonic.go).

import (
	"math"
	"time"

	"github.com/gopxl/beep/v2"
)

// gainRamp is how long a volume change or an unmute takes to reach its
// level: inside the 3–10 ms the owner approved for the trial (#330).
const gainRamp = 5 * time.Millisecond

// gainRampFrames is gainRamp in samples at the output rate sr, at least one
// sample. An unknown rate has no ramp.
func gainRampFrames(sr beep.SampleRate) int {
	if sr <= 0 {
		return 0
	}
	return max(1, sr.N(gainRamp))
}

// newVolumeStage is the chain's volume stage over s: the user's volume,
// mono, mute, the gain ramp and the sleep fade.
func (p *Player) newVolumeStage(s beep.Streamer) *volumeStreamer {
	return &volumeStreamer{
		s:        s,
		vol:      &p.volume,
		mono:     &p.mono,
		muted:    &p.muted,
		cachedDB: math.NaN(),
		fade:     &p.fade,
		ramp:     gainRampFrames(p.sr),
	}
}
