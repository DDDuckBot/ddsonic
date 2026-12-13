package player

// ddsonic (#330, Golden Ears F11): a band set flat settles before it is
// bypassed (eq.go). Before, the band switched from its filtered output to
// the dry input between two samples, a step of up to 96 times the signal's
// own largest step per sample (70 Hz at 192 kHz, from +12 dB).

import (
	"fmt"
	"math"
	"sync/atomic"
	"testing"

	"github.com/gopxl/beep/v2"
)

// eqRates are the configurable rates and those a device can report.
var eqRates = []float64{8000, 11025, 22050, 44100, 48000, 88200, 96000, 192000}

// sineBand is one band at sr over a sine at f, its gain in g.
type sineBand struct {
	b  *biquad
	g  *atomic.Uint64
	in [][2]float64 // every input frame, in order
}

func newSineBand(f, freq, sr, dB float64) *sineBand {
	s := &sineBand{g: &atomic.Uint64{}}
	s.g.Store(math.Float64bits(dB))
	src := beep.StreamerFunc(func(buf [][2]float64) (int, bool) {
		for k := range buf {
			i := float64(len(s.in))
			v := [2]float64{0.25 * math.Sin(2*math.Pi*f*i/sr+0.3), 0.25 * math.Cos(2*math.Pi*f*i/sr+0.3)}
			s.in = append(s.in, v)
			buf[k] = v
		}
		return len(buf), true
	})
	s.b = newBiquad(src, freq, 1.4, s.g, sr)
	return s
}

func (s *sineBand) pull(n, chunk int) [][2]float64 {
	var out [][2]float64
	buf := make([][2]float64, chunk)
	for len(out) < n {
		k, _ := s.b.Stream(buf[:min(chunk, n-len(out))])
		out = append(out, buf[:k]...)
	}
	return out
}

// largestStep is the largest change between consecutive frames, either
// channel, prev being the frame before s[0].
func largestStep(prev [2]float64, s [][2]float64) float64 {
	m := 0.0
	for _, f := range s {
		m = max(m, math.Abs(f[0]-prev[0]), math.Abs(f[1]-prev[1]))
		prev = f
	}
	return m
}

// A band going flat, from either extreme or a small boost, to 0 dB or a
// gain inside the bypass range, at every rate and every band below
// Nyquist: no step larger than the signal's own, the output becomes the
// input exactly and stays it, and the switch itself is below -170 dBFS.
func TestEQBandGoingFlatHasNoStep(t *testing.T) {
	worst, slowest := 0.0, 0.0
	for _, sr := range eqRates {
		for _, freq := range eqFreqs {
			if freq >= sr/2 {
				continue
			}
			for _, from := range []float64{-12, 1, 12} {
				for _, to := range []float64{0, 0.05} {
					name := fmt.Sprintf("sr=%v band=%v %+v→%+v dB", sr, freq, from, to)
					s := newSineBand(freq, freq, sr, from)
					before := s.pull(int(sr), 512)
					tail := before[len(before)-int(sr/10):]
					steady := max(largestStep(tail[0], tail[1:]), largestStep(s.in[len(before)-len(tail)], s.in[len(before)-len(tail)+1:len(before)]))

					s.g.Store(math.Float64bits(to))
					after := s.pull(int(sr/2), 512)
					in := s.in[len(before):]
					ratio := largestStep(before[len(before)-1], after) / steady
					worst = max(worst, ratio)
					if ratio > 1.01 { // the input after the change samples its peak step a little differently
						t.Errorf("%s: a step of %.3g times the signal's own", name, ratio)
					}
					exact := len(after)
					for exact > 0 && after[exact-1] == in[exact-1] {
						exact--
					}
					if exact == len(after) {
						t.Fatalf("%s: never became the input in 0.5 s", name)
					}
					slowest = max(slowest, float64(exact)/sr)
					// The switch: the last filtered frame against the input there.
					last, x := after[max(exact-1, 0)], in[max(exact-1, 0)]
					if exact == 0 {
						last = before[len(before)-1]
						x = s.in[len(before)-1]
					}
					if d := max(math.Abs(last[0]-x[0]), math.Abs(last[1]-x[1])); d > 3e-9 {
						t.Errorf("%s: the switch to bypass stepped by %g", name, d)
					}
					if more := s.pull(4096, 512); !equalFrames(more, s.in[len(s.in)-4096:]) {
						t.Errorf("%s: left bypass again", name)
					}
				}
			}
		}
	}
	t.Logf("largest step after going flat: %.6f of the signal's own; slowest settle %.1f ms", worst, slowest*1000)
}

func equalFrames(a, b [][2]float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Just below Nyquist, where a band's poles are nearest the unit circle,
// going flat still settles to the input without a step.
func TestEQBandGoingFlatNearNyquist(t *testing.T) {
	for _, edge := range []float64{0.49, 0.499} {
		for _, freq := range []float64{12000, 14000, 16000} {
			sr := freq / edge
			s := newSineBand(freq*0.9, freq, sr, 12)
			before := s.pull(int(sr), 512)
			s.g.Store(math.Float64bits(0))
			after := s.pull(int(sr/2), 512)
			in := s.in[len(before):]
			if !equalFrames(after[len(after)-1024:], in[len(in)-1024:]) {
				t.Errorf("sr=%v band=%v: not the input after 0.5 s", sr, freq)
			}
			for i, f := range after {
				if !finite(f[0]) || !finite(f[1]) || math.Abs(f[0]) > 8 || math.Abs(f[1]) > 8 {
					t.Fatalf("sr=%v band=%v: frame %d = %v", sr, freq, i, f)
				}
			}
		}
	}
}

// A discontinuity while the band is settling puts it at rest (F3), and a
// flat band at rest is the input exactly from the next frame.
func TestEQBandSettlingResetIsBypassedAtOnce(t *testing.T) {
	s := newSineBand(1000, 1000, 44100, 12)
	s.pull(44100, 512)
	s.g.Store(math.Float64bits(0))
	first := s.pull(64, 64)
	if equalFrames(first, s.in[len(s.in)-64:]) {
		t.Fatal("not settling: the band was the input at once")
	}
	s.b.reset()
	after := s.pull(512, 512)
	if !equalFrames(after, s.in[len(s.in)-512:]) {
		t.Fatal("a flat band at rest is not the input")
	}
}

// A non-finite sample while the band is settling is contained as before:
// that sample is silent, and the band is the input again after it.
func TestEQBandSettlingContainsNonFinite(t *testing.T) {
	frames := tone(4096)
	frames[2048+100][0] = math.NaN()
	var gain atomic.Uint64
	gain.Store(math.Float64bits(12))
	b := newBiquad(&framesStreamer{frames: frames}, 1000, 1.4, &gain, 44100)
	buf := make([][2]float64, 2048)
	b.Stream(buf)
	gain.Store(math.Float64bits(0))
	b.Stream(buf)
	for i, f := range buf {
		if !finite(f[0]) || !finite(f[1]) {
			t.Fatalf("frame %d = %v", 2048+i, f)
		}
	}
	if buf[100][0] != 0 {
		t.Fatalf("the non-finite sample came out as %v, want 0", buf[100][0])
	}
	if want := tone(4096)[4095]; buf[2047] != want {
		t.Fatalf("last frame %v, want the input %v", buf[2047], want)
	}
}
