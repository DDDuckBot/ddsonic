package noise

// Measurement helpers for the tests. They are written independently of the
// generator (their own FFT, their own windowing) so a fault in the
// generator's spectral code cannot cancel out in the measurement.

import (
	"math"
	"math/cmplx"
	"testing"
)

// render streams seconds of audio from c at sr with seed, in buffers of
// 512 frames as an audio callback might ask for them.
func render(t *testing.T, c Color, sr int, seed uint64, seconds float64) [][2]float64 {
	t.Helper()
	g, err := New(c, sr, seed)
	if err != nil {
		t.Fatalf("New(%v): %v", c, err)
	}
	out := make([][2]float64, int(seconds*float64(sr)))
	for i := 0; i < len(out); {
		end := min(i+512, len(out))
		n, ok := g.Stream(out[i:end])
		if !ok || n != end-i {
			t.Fatalf("Stream = (%d, %v), want (%d, true)", n, ok, end-i)
		}
		i = end
	}
	return out
}

// fftTest is a plain iterative radix-2 FFT, in place, for measurement only.
func fftTest(x []complex128) {
	n := len(x)
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			x[i], x[j] = x[j], x[i]
		}
	}
	for size := 2; size <= n; size <<= 1 {
		w := cmplx.Exp(complex(0, -2*math.Pi/float64(size)))
		for start := 0; start < n; start += size {
			wk := complex(1, 0)
			for k := 0; k < size/2; k++ {
				t := wk * x[start+k+size/2]
				x[start+k+size/2] = x[start+k] - t
				x[start+k] += t
				wk *= w
			}
		}
	}
}

// rendered caches the long renders that several tests measure.
var rendered = map[Color][][2]float64{}

// long is 30 seconds of c at testSR and testSeed, rendered once.
func long(t *testing.T, c Color) [][2]float64 {
	t.Helper()
	if s, ok := rendered[c]; ok {
		return s
	}
	s := render(t, c, testSR, testSeed, 30)
	rendered[c] = s
	return s
}

// psd is a Welch estimate of one channel's power spectral density (power
// per Hz) with a Hann window, segment length seg and 50% overlap. Bin k is
// k*sr/seg Hz.
func psd(samples [][2]float64, ch, sr, seg int) []float64 {
	w := make([]float64, seg)
	var wss float64
	for i := range w {
		w[i] = 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(seg))
		wss += w[i] * w[i]
	}
	out := make([]float64, seg/2+1)
	segs := 0
	buf := make([]complex128, seg)
	for start := 0; start+seg <= len(samples); start += seg / 2 {
		for i := range buf {
			buf[i] = complex(samples[start+i][ch]*w[i], 0)
		}
		fftTest(buf)
		for k := range out {
			p := real(buf[k])*real(buf[k]) + imag(buf[k])*imag(buf[k])
			if k != 0 && k != seg/2 {
				p *= 2 // one-sided
			}
			out[k] += p
		}
		segs++
	}
	for k := range out {
		out[k] /= float64(segs) * wss * float64(sr)
	}
	return out
}

// bandDensity is the mean power density of p between lo and hi Hz.
func bandDensity(p []float64, sr, seg int, lo, hi float64) float64 {
	df := float64(sr) / float64(seg)
	var sum float64
	n := 0
	for k := range p {
		if f := float64(k) * df; f >= lo && f < hi {
			sum += p[k]
			n++
		}
	}
	return sum / float64(n)
}

// octaveDensities is the band density in dB in each octave band centred
// on the given frequencies (edges at centre/√2 and centre·√2).
func octaveDensities(p []float64, sr, seg int, centres []float64) []float64 {
	out := make([]float64, len(centres))
	for i, fc := range centres {
		out[i] = 10 * math.Log10(bandDensity(p, sr, seg, fc/math.Sqrt2, fc*math.Sqrt2))
	}
	return out
}

// slopePerOctave fits a line to dB values at octave-spaced centres and
// returns its slope in dB per octave.
func slopePerOctave(centres, db []float64) float64 {
	var sx, sy, sxx, sxy float64
	n := float64(len(db))
	for i := range db {
		x := math.Log2(centres[i])
		sx += x
		sy += db[i]
		sxx += x * x
		sxy += x * db[i]
	}
	return (n*sxy - sx*sy) / (n*sxx - sx*sx)
}

func dB(x float64) float64 { return 10 * math.Log10(x) }

func mean(s [][2]float64, ch, from, to int) float64 {
	var sum float64
	for _, x := range s[from:to] {
		sum += x[ch]
	}
	return sum / float64(to-from)
}

func meanSquare(s [][2]float64, ch, from, to int) float64 {
	var sum float64
	for _, x := range s[from:to] {
		sum += x[ch] * x[ch]
	}
	return sum / float64(to-from)
}

// biquad is one ITU-R BS.1770 K-weighting stage at 48 kHz.
type biquad struct{ b0, b1, b2, a1, a2, z1, z2 float64 }

func (q *biquad) step(x float64) float64 {
	y := q.b0*x + q.z1
	q.z1 = q.b1*x - q.a1*y + q.z2
	q.z2 = q.b2*x - q.a2*y
	return y
}

// loudness is the BS.1770 loudness (LUFS) of 48 kHz stereo s, ungated:
// noise is steady, so gating would remove nothing. The filter coefficients
// are the standard's published 48 kHz values.
func loudness(s [][2]float64) float64 {
	var sum float64
	for ch := range 2 {
		shelf := biquad{b0: 1.53512485958697, b1: -2.69169618940638, b2: 1.19839281085285, a1: -1.69065929318241, a2: 0.73248077421585}
		rlb := biquad{b0: 1, b1: -2, b2: 1, a1: -1.99004745483398, a2: 0.99007225036621}
		var ms float64
		for _, x := range s {
			y := rlb.step(shelf.step(x[ch]))
			ms += y * y
		}
		sum += ms / float64(len(s))
	}
	return -0.691 + 10*math.Log10(sum)
}
