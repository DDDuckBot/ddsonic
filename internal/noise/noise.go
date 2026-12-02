// Package noise is ddsonic's generated noise: white, pink, brown and gray
// noise as an endless stereo stream for the player's existing pipeline.
//
// Every color comes from one method. Each block of samples is drawn in the
// frequency domain: every frequency bin gets an independent complex
// Gaussian value scaled to the color's target spectrum, and an inverse FFT
// turns the block into time-domain noise. The real and imaginary parts of
// the result are two independent noise signals, the left and right
// channels. Blocks overlap by half under a sine window, whose squares sum
// to one, so the noise's power is the same at every sample and blocks join
// without a seam. The spectrum is set directly, bin by bin, so each color's
// slope, its band limits and the absence of DC are exact by construction
// rather than approximated by recursive filters, and nothing can drift.
//
// See docs/ddsonic/sounds.md for the spectra, the gray weighting and the
// output level.
package noise

import (
	"fmt"
	"math"
	"math/cmplx"
	"math/rand/v2"

	"github.com/gopxl/beep/v2"
)

// Color is a noise color.
type Color string

const (
	White Color = "white"
	Pink  Color = "pink"
	Brown Color = "brown"
	Gray  Color = "gray"
)

// Band limits shared by every color: a 6th-order Butterworth high-pass,
// 3 dB down at bandLow, and a cosine taper over the top 5% of the band that
// reaches silence at bandHigh (or at 45% of the sample rate when that is
// lower).
const (
	bandLow  = 20.0
	bandHigh = 20000.0
)

// fadeIn is the raised-cosine ramp at the start of a stream, so noise never
// starts with a step.
const fadeIn = 0.05 // seconds

// Generator is an endless noise stream. It implements beep.StreamSeekCloser
// for the player: Len is 0 (no end), Position counts the frames streamed,
// and Seek is accepted and ignored, as there is nothing to seek to.
type Generator struct {
	sr    int
	fft   *inverseFFT
	amp   []float64    // bin amplitudes, symmetric: amp[k] == amp[n-k]
	win   []float64    // sine window
	buf   []complex128 // one block
	tail  [][2]float64 // the previous block's second half, windowed
	out   [][2]float64 // the current hop of finished samples
	next  int          // next sample of out to stream
	rng   *rand.Rand
	pos   int // frames streamed
	fade  int // frames in the start ramp
	ready bool
}

// New returns a generator of color c at sample rate sr, its randomness
// seeded with seed (the same seed gives the same samples).
func New(c Color, sr int, seed uint64) (*Generator, error) {
	shape, ok := shapes[c]
	if !ok {
		return nil, fmt.Errorf("noise: unknown color %q", c)
	}
	if sr < 8000 || sr > 384000 {
		return nil, fmt.Errorf("noise: unsupported sample rate %d", sr)
	}
	n := blockSize(sr)
	g := &Generator{
		sr:   sr,
		fft:  newInverseFFT(n),
		amp:  make([]float64, n),
		win:  make([]float64, n),
		buf:  make([]complex128, n),
		tail: make([][2]float64, n/2),
		out:  make([][2]float64, n/2),
		rng:  rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15)),
		fade: int(fadeIn * float64(sr)),
	}
	for i := range g.win {
		g.win[i] = math.Sin(math.Pi * (float64(i) + 0.5) / float64(n))
	}
	hi := math.Min(bandHigh, 0.45*float64(sr))
	var weighted float64
	// Bin 0 (DC) stays zero: no color has any.
	for k := 1; k <= n/2; k++ {
		f := float64(k) * float64(sr) / float64(n)
		s := shape(f) * band(f, hi)
		g.amp[k], g.amp[n-k] = s, s
		w := s * kWeighting(f)
		if k < n/2 {
			w *= 2 // bins k and n-k
		}
		weighted += w
	}
	// Per channel, the variance of a sample is the sum over all bins of
	// amp², and its K-weighted power the same sum weighted by K at each
	// bin's frequency. Scale so the two channels together are at
	// loudnessTarget.
	scale := math.Sqrt(math.Pow(10, (loudnessTarget+0.691)/10) / 2 / weighted)
	for k, s := range g.amp {
		g.amp[k] = math.Sqrt(s) * scale
	}
	return g, nil
}

// loudnessTarget is every color's loudness in LUFS (ITU-R BS.1770): the
// EBU R 128 programme level, well below typical music, so noise starts at
// a conservative level and the volume control sets it from there.
const loudnessTarget = -23.0

// kWeighting is the power response at f of the BS.1770 K-weighting filter
// (its published 48 kHz coefficients, a high shelf then a high-pass). It is
// used only below 24 kHz.
func kWeighting(f float64) float64 {
	z := cmplx.Exp(complex(0, -2*math.Pi*f/48000)) // z⁻¹
	stage := func(b0, b1, b2, a1, a2 float64) float64 {
		h := (complex(b0, 0) + complex(b1, 0)*z + complex(b2, 0)*z*z) /
			(1 + complex(a1, 0)*z + complex(a2, 0)*z*z)
		return real(h)*real(h) + imag(h)*imag(h)
	}
	return stage(1.53512485958697, -2.69169618940638, 1.19839281085285, -1.69065929318241, 0.73248077421585) *
		stage(1, -2, 1, -1.99004745483398, 0.99007225036621)
}

// blockSize is the FFT size for sr: the smallest power of two whose bins
// are at most 3 Hz apart, so the low end of the spectrum is resolved.
func blockSize(sr int) int {
	n := 1024
	for float64(sr)/float64(n) > 3 && n < 1<<16 {
		n <<= 1
	}
	return n
}

// band is the power response of the shared band limits at f.
func band(f, hi float64) float64 {
	l := math.Pow(f/bandLow, 12)
	hp := l / (1 + l)
	switch lo := 0.95 * hi; {
	case f >= hi:
		return 0
	case f > lo:
		return hp * (0.5 + 0.5*math.Cos(math.Pi*(f-lo)/(hi-lo)))
	}
	return hp
}

// shapes are the colors' power densities relative to 1 kHz.
var shapes = map[Color]func(f float64) float64{
	White: func(float64) float64 { return 1 },
	Pink:  func(f float64) float64 { return 1000 / f },
	Brown: func(f float64) float64 { return 1e6 / (f * f) },
	Gray:  grayShape,
}

// block draws the next block of noise into out and tail.
func (g *Generator) block() {
	for k, a := range g.amp {
		g.buf[k] = complex(a*g.rng.NormFloat64(), a*g.rng.NormFloat64())
	}
	g.fft.transform(g.buf)
	h := len(g.out)
	for i := range h {
		w1, w2 := g.win[i], g.win[i+h]
		x1, x2 := g.buf[i], g.buf[i+h]
		g.out[i] = [2]float64{g.tail[i][0] + real(x1)*w1, g.tail[i][1] + imag(x1)*w1}
		g.tail[i] = [2]float64{real(x2) * w2, imag(x2) * w2}
	}
	g.next = 0
}

// Stream fills samples with noise. It always fills them all.
func (g *Generator) Stream(samples [][2]float64) (int, bool) {
	if !g.ready {
		// Prime the overlap so the first output already has full power.
		g.block()
		g.ready = true
		g.block()
	}
	for i := range samples {
		if g.next == len(g.out) {
			g.block()
		}
		s := g.out[g.next]
		g.next++
		if g.pos < g.fade {
			gain := 0.5 - 0.5*math.Cos(math.Pi*float64(g.pos)/float64(g.fade))
			s[0], s[1] = s[0]*gain, s[1]*gain
		}
		g.pos++
		samples[i] = s
	}
	return len(samples), true
}

// Err is always nil.
func (g *Generator) Err() error { return nil }

// Len is 0: noise has no end.
func (g *Generator) Len() int { return 0 }

// Position is the number of frames streamed.
func (g *Generator) Position() int { return g.pos }

// Seek does nothing: noise has no timeline to move along.
func (g *Generator) Seek(int) error { return nil }

// Close is a no-op; the generator holds no outside resources.
func (g *Generator) Close() error { return nil }

// Format is the stream's format at the generator's sample rate.
func (g *Generator) Format() beep.Format {
	return beep.Format{SampleRate: beep.SampleRate(g.sr), NumChannels: 2, Precision: 4}
}
