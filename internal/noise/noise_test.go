package noise

import (
	"math"
	"testing"
)

const (
	testSR   = 48000
	testSeg  = 8192
	testSeed = 0x5eed
)

var octaveCentres = []float64{125, 250, 500, 1000, 2000, 4000, 8000}

// White, pink and brown have the textbook slopes of their power density
// across the audible band: 0, −3 and −6 dB per octave.
func TestColorSlopes(t *testing.T) {
	for _, tc := range []struct {
		c     Color
		slope float64
	}{{White, 0}, {Pink, -10 * math.Log10(2)}, {Brown, -20 * math.Log10(2)}} {
		t.Run(string(tc.c), func(t *testing.T) {
			s := long(t, tc.c)
			for ch := range 2 {
				p := psd(s, ch, testSR, testSeg)
				db := octaveDensities(p, testSR, testSeg, octaveCentres)
				if got := slopePerOctave(octaveCentres, db); !(math.Abs(got-tc.slope) <= 0.25) {
					t.Errorf("channel %d slope = %.2f dB/octave, want %.2f (bands %v)", ch, got, tc.slope, db)
				}
			}
		})
	}
}

// Every color keeps to the audible band: almost no power below 15 Hz or
// above 21 kHz, no DC offset, and a level that holds steady from one
// stretch to the next rather than drifting.
func TestBandDCAndDrift(t *testing.T) {
	for _, c := range []Color{White, Pink, Brown, Gray} {
		t.Run(string(c), func(t *testing.T) {
			s := long(t, c)
			for ch := range 2 {
				// Fine bins, so the measurement's own leakage stays small.
				const seg = 1 << 16
				p := psd(s, ch, testSR, seg)
				total := bandDensity(p, testSR, seg, 0, testSR/2) * testSR / 2
				infra := bandDensity(p, testSR, seg, 0, 15) * 15
				ultra := bandDensity(p, testSR, seg, 21000, testSR/2) * (testSR/2 - 21000)
				if frac := infra / total; !(frac < 0.01) {
					t.Errorf("channel %d: %.2g of the power is below 15 Hz", ch, frac)
				}
				if frac := ultra / total; !(frac < 0.001) {
					t.Errorf("channel %d: %.2g of the power is above 21 kHz", ch, frac)
				}
				rms := math.Sqrt(meanSquare(s, ch, 0, len(s)))
				if m := mean(s, ch, 0, len(s)); !(math.Abs(m) < 0.01*rms) {
					t.Errorf("channel %d: mean %.3g with RMS %.3g", ch, m, rms)
				}
				// Five-second windows: brown's power is mostly below 50 Hz,
				// so a shorter window varies by chance alone.
				const win = 5 * testSR
				for start := 0; start+win <= len(s); start += win {
					w := math.Sqrt(meanSquare(s, ch, start, start+win))
					if d := 20 * math.Log10(w/rms); !(math.Abs(d) < 1) {
						t.Errorf("channel %d: seconds %d–%d are %.2f dB from the mean level", ch, start/testSR, (start+win)/testSR, d)
					}
					if m := mean(s, ch, start, start+win); !(math.Abs(m) < 0.05*rms) {
						t.Errorf("channel %d: seconds %d–%d have mean %.3g with RMS %.3g", ch, start/testSR, (start+win)/testSR, m, rms)
					}
				}
			}
		})
	}
}

// Gray follows the ISO 226:2003 equal-loudness contour at 60 phon: its
// power density at each frequency, relative to 1 kHz, is the sound pressure
// level the contour needs there minus 60 dB, with the low-frequency boost
// held at +20 dB. The expected levels are the standard's published 60-phon
// values.
func TestGrayFollowsEqualLoudness(t *testing.T) {
	s := long(t, Gray)
	for ch := range 2 {
		p := psd(s, ch, testSR, testSeg)
		at := func(f float64) float64 {
			return dB(bandDensity(p, testSR, testSeg, f*math.Pow(2, -1.0/12), f*math.Pow(2, 1.0/12)))
		}
		ref := at(1000)
		for _, tc := range []struct{ f, want float64 }{
			{40, 20},     // 94.2 dB at 60 phon, boost held at +20 dB
			{63, 20},     // 85.9 dB, held
			{125, 15.6},  // 75.6 dB
			{250, 7.5},   // 67.5 dB
			{500, 2.1},   // 62.1 dB
			{2000, 0.0},  // 60.0 dB
			{4000, -2.4}, // 57.6 dB
			{8000, 11.7}, // 71.7 dB
			{12500, 8.6}, // 68.6 dB
		} {
			if got := at(tc.f) - ref; !(math.Abs(got-tc.want) <= 1) {
				t.Errorf("channel %d: %g Hz is %+.1f dB from 1 kHz, want %+.1f", ch, tc.f, got, tc.want)
			}
		}
	}
}

// Every color plays at the same conservative loudness, −23 LUFS (BS.1770),
// so switching colors does not jump in level, with its RMS at or below
// −18 dBFS and its peaks at or below −6 dBFS: room for the EQ and
// resampling downstream without clipping.
func TestLevelAndHeadroom(t *testing.T) {
	for _, c := range []Color{White, Pink, Brown, Gray} {
		t.Run(string(c), func(t *testing.T) {
			s := long(t, c)
			if l := loudness(s); !(math.Abs(l-(-23)) <= 0.5) {
				t.Errorf("loudness %.2f LUFS, want −23 ± 0.5", l)
			}
			for ch := range 2 {
				if rms := dB(meanSquare(s, ch, 0, len(s))); !(rms <= -18) {
					t.Errorf("channel %d RMS %.1f dBFS, want ≤ −18", ch, rms)
				}
				var peak float64
				for _, x := range s {
					peak = math.Max(peak, math.Abs(x[ch]))
				}
				if p := 20 * math.Log10(peak); !(p <= -6) {
					t.Errorf("channel %d peak %.1f dBFS, want ≤ −6", ch, p)
				}
			}
		})
	}
}

// The same seed gives the same samples; another seed different ones. The
// channels are independent noise, not one signal twice.
func TestSeedAndStereo(t *testing.T) {
	a := render(t, Pink, testSR, testSeed, 2)
	b := render(t, Pink, testSR, testSeed, 2)
	c := render(t, Pink, testSR, testSeed+1, 2)
	same, differ := true, 0
	for i := range a {
		same = same && a[i] == b[i]
		if a[i] != c[i] {
			differ++
		}
	}
	if !same {
		t.Error("the same seed gave different samples")
	}
	if differ < len(a)*9/10 {
		t.Errorf("another seed changed only %d of %d frames", differ, len(a))
	}
	s := render(t, White, testSR, testSeed, 10)
	var lr float64
	for _, x := range s {
		lr += x[0] * x[1]
	}
	corr := lr / float64(len(s)) / math.Sqrt(meanSquare(s, 0, 0, len(s))*meanSquare(s, 1, 0, len(s)))
	if !(math.Abs(corr) < 0.02) {
		t.Errorf("left/right correlation %.3f, want about 0", corr)
	}
}

// Noise fades in over its first 50 ms rather than starting with a step. The
// level is the mean over many seeds, so it is the stream's envelope rather
// than the chance variation of one stretch of noise.
func TestStartsWithoutAStep(t *testing.T) {
	const seeds = 128
	win := testSR / 200 // 5 ms
	for _, c := range []Color{White, Pink, Brown, Gray} {
		level := make([]float64, testSR/5/win) // per 5 ms window, 200 ms
		for seed := range uint64(seeds) {
			s := render(t, c, testSR, seed, 0.2)
			if s[0] != [2]float64{} {
				t.Errorf("%s: first frame %v, want silence", c, s[0])
			}
			for i := range level {
				level[i] += (meanSquare(s, 0, i*win, (i+1)*win) + meanSquare(s, 1, i*win, (i+1)*win)) / (2 * seeds)
			}
		}
		var steady float64
		for _, l := range level[len(level)/2:] {
			steady += l / float64(len(level)-len(level)/2)
		}
		// The first 5 ms are at least 20 dB below the steady level; the
		// level then rises, never past the steady level, and has arrived
		// from 50 ms.
		if l := dB(level[0] / steady); !(l < -20) {
			t.Errorf("%s: 0–5 ms at %+.1f dB of the steady level", c, l)
		}
		for i := 1; i < len(level); i++ {
			l := dB(level[i] / steady)
			switch {
			case i < 10 && !(level[i] > level[i-1] && l < 0.5):
				t.Errorf("%s: %d–%d ms at %+.1f dB, after %+.1f", c, i*5, i*5+5, l, dB(level[i-1]/steady))
			case i >= 10 && !(math.Abs(l) < 0.75):
				t.Errorf("%s: %d–%d ms at %+.1f dB of the steady level", c, i*5, i*5+5, l)
			}
		}
	}
}

// Noise never ends: it has no length, every read is filled, seeking is
// accepted and changes nothing, and steady streaming does not allocate.
func TestEndlessStream(t *testing.T) {
	g, err := New(Brown, testSR, testSeed)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([][2]float64, 4096)
	for range 100 {
		if n, ok := g.Stream(buf); n != len(buf) || !ok {
			t.Fatalf("Stream = (%d, %v)", n, ok)
		}
	}
	if g.Len() != 0 || g.Err() != nil {
		t.Errorf("Len %d, Err %v; want 0 and nil", g.Len(), g.Err())
	}
	if pos := g.Position(); pos != 100*len(buf) {
		t.Errorf("Position %d, want %d", pos, 100*len(buf))
	}
	if err := g.Seek(0); err != nil || g.Position() != 100*len(buf) {
		t.Errorf("Seek(0) = %v, Position %d; want nil and unchanged", err, g.Position())
	}
	if allocs := testing.AllocsPerRun(50, func() { g.Stream(buf) }); allocs != 0 {
		t.Errorf("Stream allocates %.0f times per call", allocs)
	}
	if err := g.Close(); err != nil {
		t.Errorf("Close: %v", err)
	}
}

// Other output rates keep the shape: the player asks for the device's
// rate, often 44.1 kHz, sometimes 96 or 192 kHz.
func TestOtherSampleRates(t *testing.T) {
	for _, sr := range []int{44100, 96000, 192000} {
		s := render(t, Pink, sr, testSeed, 5)
		p := psd(s, 0, sr, testSeg)
		db := octaveDensities(p, sr, testSeg, octaveCentres)
		if got := slopePerOctave(octaveCentres, db); !(math.Abs(got+10*math.Log10(2)) <= 0.4) {
			t.Errorf("%d Hz: pink slope %.2f dB/octave", sr, got)
		}
		if g, _ := New(Pink, sr, 1); g.Format().SampleRate.N(1e9) != sr {
			t.Errorf("%d Hz: format rate %v", sr, g.Format().SampleRate)
		}
	}
	if _, err := New(Color("blue"), testSR, 1); err == nil {
		t.Error("New(blue) succeeded")
	}
}

// BenchmarkSecond measures generating one second of 48 kHz stereo noise,
// in 512-frame reads.
func BenchmarkSecond(b *testing.B) {
	g, err := New(Gray, testSR, testSeed)
	if err != nil {
		b.Fatal(err)
	}
	buf := make([][2]float64, 512)
	b.ReportAllocs()
	for b.Loop() {
		for range testSR / len(buf) {
			g.Stream(buf)
		}
	}
}
