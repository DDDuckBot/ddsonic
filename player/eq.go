package player

import (
	"math"
	"sync/atomic"

	"github.com/gopxl/beep/v2"
)

// eqFreqs are the center frequencies for the 10-band parametric equalizer.
var eqFreqs = [10]float64{70, 180, 320, 600, 1000, 3000, 6000, 12000, 14000, 16000}

// biquad implements a second-order IIR peaking equalizer per the Audio EQ Cookbook.
// Each filter reads its gain from a shared pointer, so EQ changes take
// effect on the next Stream() call without rebuilding the pipeline.
type biquad struct {
	s    beep.Streamer
	freq float64
	q    float64
	gain *atomic.Uint64 // points to Player.eqBands[i], stores Float64bits
	sr   float64
	// Per-channel filter state
	x1, x2 [2]float64
	y1, y2 [2]float64
	// Cached coefficients
	lastGain           float64
	b0, b1, b2, a1, a2 float64
	inited             bool
	// ddsonic (#330): the band filtered the last block. Off while the gain
	// is within the bypass range, so the next active block starts at rest.
	active bool
}

func newBiquad(s beep.Streamer, freq, q float64, gain *atomic.Uint64, sr float64) *biquad {
	return &biquad{s: s, freq: freq, q: q, gain: gain, sr: sr}
}

func (b *biquad) calcCoeffs(dB float64) {
	if b.inited && dB == b.lastGain {
		return
	}
	b.lastGain = dB
	b.inited = true

	a := math.Pow(10, dB/40)
	w0 := 2 * math.Pi * b.freq / b.sr
	sinW0 := math.Sin(w0)
	cosW0 := math.Cos(w0)
	alpha := sinW0 / (2 * b.q)

	b0 := 1 + alpha*a
	b1 := -2 * cosW0
	b2 := 1 - alpha*a
	a0 := 1 + alpha/a
	a1 := -2 * cosW0
	a2 := 1 - alpha/a

	b.b0 = b0 / a0
	b.b1 = b1 / a0
	b.b2 = b2 / a0
	b.a1 = a1 / a0
	b.a2 = a2 / a0
}

func (b *biquad) Stream(samples [][2]float64) (int, bool) {
	n, ok := b.s.Stream(samples)

	// A band at or above Nyquist cannot be represented at this output rate;
	// its coefficients would be unstable, so it leaves audio untouched.
	if b.freq >= b.sr/2 {
		return n, ok
	}

	dB := math.Float64frombits(b.gain.Load())

	// Skip processing when gain is effectively zero
	// ddsonic (#330, F11): once the band has settled (below).
	flat := dB > -0.1 && dB < 0.1
	if flat && !b.active {
		return n, ok
	}

	// ddsonic (#330): leaving bypass is not a gain change. The history is
	// from before the band was bypassed, not the audio that passed it by,
	// so the band starts at rest. A change between two active gains keeps
	// its history and steps the coefficients: measured on sines at every
	// band and rate, that never steps more than the signal's own largest
	// step per sample (F11).
	if !b.active {
		b.reset()
		b.active = true
	}

	// ddsonic (#330, F11): a band set flat goes on filtering at exactly
	// 0 dB, where its numerator equals its denominator: its output less its
	// input then obeys the band's own stable recursion, whatever the input,
	// and decays to nothing. The band is bypassed from the first frame after
	// that difference is below eqSettled on both channels, so the switch
	// from the filter to the input is a step of at most 3·eqSettled. Before,
	// a band went from its filtered output to the input between two frames.
	if flat {
		dB = 0
	}
	b.calcCoeffs(dB)

	for i := range n {
		if flat && b.settled() {
			b.active = false
			break // the rest of the buffer passes untouched
		}
		for ch := range 2 {
			x := samples[i][ch]
			y := b.b0*x + b.b1*b.x1[ch] + b.b2*b.x2[ch] - b.a1*b.y1[ch] - b.a2*b.y2[ch]
			// ddsonic (#330): a non-finite input, or a result too large to
			// represent, would stay in this channel's history for good. The
			// channel goes back to rest and the sample is silent; the
			// other channel keeps its own history.
			if math.IsNaN(y) || math.IsInf(y, 0) {
				b.x1[ch], b.x2[ch], b.y1[ch], b.y2[ch] = 0, 0, 0, 0
				samples[i][ch] = 0
				continue
			}
			b.x2[ch] = b.x1[ch]
			b.x1[ch] = x
			b.y2[ch] = b.y1[ch]
			b.y1[ch] = y
			samples[i][ch] = y
		}
	}
	return n, ok
}

func (b *biquad) Err() error { return b.s.Err() }

// eqSettled is how far a flat band's output may still differ from its
// input when it is bypassed: about -180 dBFS.
const eqSettled = 1e-9

// settled reports whether both channels' last two outputs are within
// eqSettled of their inputs. Run at 0 dB, the band's next output then
// differs from its input by at most |a1|+|a2| < 3 times that, and the
// difference only decays after.
func (b *biquad) settled() bool {
	for ch := range 2 {
		if math.Abs(b.y1[ch]-b.x1[ch]) >= eqSettled || math.Abs(b.y2[ch]-b.x2[ch]) >= eqSettled {
			return false
		}
	}
	return true
}

// reset puts both channels' history at rest. ddsonic (#330): the speaker
// lock owns the history; Stream runs under it on the device's pull, and the
// player resets under it (resetDSPHistory).
func (b *biquad) reset() {
	if b == nil {
		return
	}
	b.x1, b.x2, b.y1, b.y2 = [2]float64{}, [2]float64{}, [2]float64{}, [2]float64{}
}
