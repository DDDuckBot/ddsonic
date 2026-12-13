package player

import (
	"math"

	"github.com/gopxl/beep/v2"
)

// ddsonic (#330): a source's non-finite sample (NaN or an infinity) would
// live on in every stateful stage after it: the resampler, speed and EQ hold
// history, and one such value turns that history into noise or silence for
// good. Sources are made finite before any of them, value by value, so a
// bad value on one channel leaves the other untouched. The output's own
// conversion guard (speaker.go) is the last line, not this.

// finiteValue is v, or 0 when v is not finite.
func finiteValue(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

// finiteStreamer silences the non-finite values its source produced. It
// reads exactly what it is asked for and passes the source's count, end
// and error through unchanged.
type finiteStreamer struct{ s beep.Streamer }

func (f *finiteStreamer) Stream(samples [][2]float64) (int, bool) {
	n, ok := f.s.Stream(samples)
	for i := range samples[:n] {
		samples[i][0] = finiteValue(samples[i][0])
		samples[i][1] = finiteValue(samples[i][1])
	}
	return n, ok
}

func (f *finiteStreamer) Err() error { return f.s.Err() }
