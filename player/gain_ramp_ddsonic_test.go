package player

// ddsonic (#330, Golden Ears F11): the volume stage's gain ramp
// (gain_ramp_ddsonic.go). The tests drive the stage the Player builds,
// through the Player's own commands, with a source of ones, so every
// output sample is the stage's gain.

import (
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/gopxl/beep/v2"
)

// rampRates are the configurable output rates (config.clampSampleRate)
// and two a detected device can have besides.
var rampRates = []beep.SampleRate{8000, 22050, 44100, 48000, 88200, 96000, 192000}

// gainOf is the stage's gain at db: the volume with the common headroom.
func gainOf(db float64) float64 { return reserve * math.Pow(10, db/20) }

// rampRig is the Player's volume stage at rate sr over ones. Its clock
// keeps the time a device playing the samples would.
type rampRig struct {
	t   *testing.T
	now time.Time
	p   *Player
	v   *volumeStreamer
	n   int // the ramp, in samples
}

func newRampRig(t *testing.T, sr beep.SampleRate) *rampRig {
	t.Helper()
	r := &rampRig{t: t, now: fadeT0, p: &Player{sr: sr}}
	r.p.fade.now = func() time.Time { return r.now }
	r.v = r.p.newVolumeStage(ones)
	r.n = gainRampFrames(sr)
	return r
}

// play processes n samples in buffers of buf and returns the left channel.
func (r *rampRig) play(n, buf int) []float64 {
	var got []float64
	for len(got) < n {
		k := min(buf, n-len(got))
		samples := make([][2]float64, k)
		m, _ := r.v.Stream(samples)
		for i := range m {
			if samples[i][0] != samples[i][1] {
				r.t.Fatalf("channels differ: %v", samples[i])
			}
			got = append(got, samples[i][0])
		}
		r.now = r.now.Add(r.p.sr.D(m))
	}
	return got
}

// checkRamp verifies a ramp from `from` to `to` in out: sample i is
// from + (to−from)(i+1)/n, the n-th sample is exactly `to`, and every
// sample after it is too.
func checkRamp(t *testing.T, what string, out []float64, from, to float64, n int) {
	t.Helper()
	if len(out) < n {
		t.Fatalf("%s: only %d samples for a ramp of %d", what, len(out), n)
	}
	tol := 1e-12 * math.Max(1, math.Abs(to-from))
	for i := range n - 1 {
		want := from + (to-from)*float64(i+1)/float64(n)
		if math.Abs(out[i]-want) > tol {
			t.Fatalf("%s: ramp sample %d = %v, want %v", what, i, out[i], want)
		}
	}
	for i := n - 1; i < len(out); i++ {
		if out[i] != to {
			t.Fatalf("%s: sample %d = %v, want exactly %v (ramp of %d)", what, i, out[i], to, n)
		}
	}
}

// maxStep is the largest difference between consecutive samples of s,
// prev being the sample before s[0].
func maxStep(prev float64, s []float64) float64 {
	m := 0.0
	for _, x := range s {
		m = math.Max(m, math.Abs(x-prev))
		prev = x
	}
	return m
}

// The ramp is 3–10 ms at every rate, counted in samples at that rate.
// An unmute rises from silence: its first sample is 1/n of the level,
// its n-th is the level exactly, and no step is larger than 1/n of it.
func TestUnmuteRampsAtEveryRate(t *testing.T) {
	for _, sr := range rampRates {
		t.Run(fmt.Sprint(sr), func(t *testing.T) {
			r := newRampRig(t, sr)
			if ms := float64(r.n) / float64(sr) * 1000; ms < 3 || ms > 10 {
				t.Fatalf("ramp is %d samples, %.3f ms at %d Hz: outside 3–10 ms", r.n, ms, sr)
			}
			r.p.SetVolume(MaxVolume)
			r.p.SetMuted(true)
			for i, x := range r.play(3*r.n, 64) {
				if x != 0 {
					t.Fatalf("muted: sample %d = %v", i, x)
				}
			}
			r.p.SetMuted(false)
			to := gainOf(MaxVolume)
			out := r.play(3*r.n, 64)
			checkRamp(t, "unmute", out, 0, to, r.n)
			if s, bound := maxStep(0, out), to/float64(r.n); s > bound*(1+1e-9) {
				t.Errorf("largest step %v, more than %v", s, bound)
			}
			t.Logf("%d Hz: %d samples (%.3f ms); first sample %.6g of %.6g; largest step %.3g (%.3f%% of the level)",
				sr, r.n, float64(r.n)/float64(sr)*1000, out[0], to, maxStep(0, out), 100/float64(r.n))
		})
	}
}

// A volume change ramps, up and down, across the whole range, from the
// level it was at to the new one, and holds it exactly.
func TestVolumeChangeRampsBothWays(t *testing.T) {
	for _, sr := range rampRates {
		r := newRampRig(t, sr)
		r.p.SetVolume(MinVolume)
		r.play(2*r.n, 64)
		r.p.SetVolume(MaxVolume)
		checkRamp(t, fmt.Sprintf("%d Hz up", sr), r.play(3*r.n, 64), gainOf(MinVolume), gainOf(MaxVolume), r.n)
		r.p.SetVolume(MinVolume)
		checkRamp(t, fmt.Sprintf("%d Hz down", sr), r.play(3*r.n, 64), gainOf(MaxVolume), gainOf(MinVolume), r.n)
	}
}

// The first sample the stage ever processes is at its level: starting
// playback is not a fade-in. Muted from the start, it is silent.
func TestFirstBufferIsAtItsLevel(t *testing.T) {
	r := newRampRig(t, 48000)
	r.p.SetVolume(-12)
	for i, x := range r.play(4*r.n, 64) {
		if x != gainOf(-12) {
			t.Fatalf("sample %d = %v, want %v", i, x, gainOf(-12))
		}
	}
	r = newRampRig(t, 48000)
	r.p.SetMuted(true)
	for i, x := range r.play(4*r.n, 64) {
		if x != 0 {
			t.Fatalf("muted from the start: sample %d = %v", i, x)
		}
	}
}

// Mute is immediate, mid-ramp too: the first sample of the next buffer is
// silent, and every one after it until the release.
func TestMuteIsImmediateMidRamp(t *testing.T) {
	for _, sr := range rampRates {
		r := newRampRig(t, sr)
		r.p.SetVolume(MinVolume)
		r.play(r.n, 64)
		r.p.SetVolume(MaxVolume)
		mid := r.play(r.n/2, 64)
		if mid[len(mid)-1] <= gainOf(MinVolume) {
			t.Fatalf("%d Hz: not mid-ramp: %v", sr, mid[len(mid)-1])
		}
		r.p.SetMuted(true)
		for i, x := range r.play(10*r.n, 7) {
			if x != 0 {
				t.Fatalf("%d Hz: sample %d after the mute = %v, want 0", sr, i, x)
			}
		}
		r.p.SetMuted(false)
		checkRamp(t, fmt.Sprintf("%d Hz release", sr), r.play(2*r.n, 64), 0, gainOf(MaxVolume), r.n)
	}
}

// Volume() and Muted() are the targets at once, while the samples ramp.
func TestPublicTargetsAreImmediate(t *testing.T) {
	r := newRampRig(t, 44100)
	r.p.SetVolume(-30)
	r.play(r.n, 64)
	r.p.SetVolume(0)
	if got := r.p.Volume(); got != 0 {
		t.Fatalf("Volume() = %v, want 0 before any sample", got)
	}
	out := r.play(r.n/2, 64)
	if got := r.p.Volume(); got != 0 || out[len(out)-1] == gainOf(0) {
		t.Fatalf("mid-ramp: Volume() = %v, sample %v; want 0 and a sample short of the level", got, out[len(out)-1])
	}
	r.p.SetMuted(true)
	if !r.p.Muted() {
		t.Fatal("Muted() = false right after SetMuted(true)")
	}
	r.p.SetMuted(false)
	if r.p.Muted() || r.p.Volume() != 0 {
		t.Fatalf("after the release: Muted %v, Volume %v", r.p.Muted(), r.p.Volume())
	}
}

// A new target mid-ramp starts its own ramp from the gain the last sample
// had: no step larger than the full range over the ramp, and it reaches
// the last target exactly. Retargets every few samples (a held key, a
// scrolled MPRIS slider) between the extremes never step more either.
func TestRetargetMidRampStartsWhereItIs(t *testing.T) {
	for _, sr := range rampRates {
		r := newRampRig(t, sr)
		r.p.SetVolume(MinVolume)
		r.play(r.n, 64)
		bound := (gainOf(MaxVolume) - gainOf(MinVolume)) / float64(r.n) * (1 + 1e-9)

		r.p.SetVolume(MaxVolume)
		a := r.play(r.n/3, 64)
		last := a[len(a)-1]
		r.p.SetVolume(-20)
		b := r.play(3*r.n, 64)
		checkRamp(t, fmt.Sprintf("%d Hz retarget", sr), b, last, gainOf(-20), r.n)

		prev := b[len(b)-1]
		var all []float64
		for i := range 40 {
			db := MinVolume
			if i%2 == 0 {
				db = MaxVolume
			}
			r.p.SetVolume(db)
			all = append(all, r.play(max(1, r.n/5), 3)...)
		}
		r.p.SetVolume(-6)
		all = append(all, r.play(2*r.n, 64)...)
		if s := maxStep(prev, all); s > bound {
			t.Errorf("%d Hz: rapid retargets stepped %v, more than %v", sr, s, bound)
		}
		for i := len(all) - r.n; i < len(all); i++ {
			if all[i] != gainOf(-6) {
				t.Fatalf("%d Hz: did not converge: sample %v, want %v", sr, all[i], gainOf(-6))
			}
		}
	}
}

// The ramp is in samples, not buffers: the same commands give the same
// samples whatever the device's buffer size.
func TestRampIsTheSameInAnyBufferSize(t *testing.T) {
	run := func(buf int) []float64 {
		r := newRampRig(t, 44100)
		r.p.SetVolume(-40)
		out := r.play(500, buf)
		r.p.SetVolume(3)
		out = append(out, r.play(97, buf)...)
		r.p.SetVolume(-10)
		out = append(out, r.play(400, buf)...)
		r.p.SetMuted(true)
		out = append(out, r.play(50, buf)...)
		r.p.SetMuted(false)
		return append(out, r.play(400, buf)...)
	}
	want := run(1)
	for _, buf := range []int{1, 2, 7, 64, 441, 4096} {
		got := run(buf)
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("buffer %d: sample %d = %v, want %v as in buffers of 1", buf, i, got[i], want[i])
			}
		}
	}
}

// The sleep fade multiplies the ramp: a volume change mid-fade gives the
// ramp's gain times the fade's, sample by sample, and the fade still ends
// in silence at its instant.
func TestRampComposesWithTheSleepFade(t *testing.T) {
	const sr = 1000 // 1 ms a sample: the fade's own tests' clock
	steps := func(fade, change bool) []float64 {
		r := newRampRig(t, sr)
		r.p.SetVolume(-20)
		out := r.play(10, 4)
		if fade {
			r.p.FadeOutUntil(r.now.Add(60 * time.Millisecond))
		}
		out = append(out, r.play(20, 4)...)
		if change {
			r.p.SetVolume(0)
		}
		return append(out, r.play(60, 4)...)
	}
	ramp, fade, both := steps(false, true), steps(true, false), steps(true, true)
	for i := range both {
		want := ramp[i] * fade[i] / gainOf(-20)
		if math.Abs(both[i]-want) > 1e-12 {
			t.Fatalf("sample %d = %v, want ramp %v × fade %v = %v", i, both[i], ramp[i], fade[i]/gainOf(-20), want)
		}
	}
	for i := 70; i < len(both); i++ {
		if both[i] != 0 {
			t.Fatalf("sample %d after the fade's end = %v, want 0", i, both[i])
		}
	}
}

// constant is a finite source of n samples of v.
func constant(v float64, n int) beep.Streamer {
	return beep.Take(n, beep.StreamerFunc(func(s [][2]float64) (int, bool) {
		for i := range s {
			s[i] = [2]float64{v, v}
		}
		return len(s), true
	}))
}

// A gapless advance mid-ramp does not interrupt it: the stage is after the
// gapless streamer, and the samples are the same as with no boundary.
func TestRampContinuesAcrossAGaplessAdvance(t *testing.T) {
	run := func(boundary bool) []float64 {
		p := &Player{sr: 44100}
		g := &gaplessStreamer{}
		if boundary {
			g.Replace(constant(1, 300))
			g.SetNext(constant(1, 10000))
		} else {
			g.Replace(constant(1, 10300))
		}
		v := p.newVolumeStage(g)
		p.SetVolume(-30)
		var out []float64
		pull := func(n int) {
			s := make([][2]float64, n)
			v.Stream(s)
			for _, f := range s {
				out = append(out, f[0])
			}
		}
		pull(200)
		p.SetVolume(0) // 220 samples from 200: the boundary at 300 is mid-ramp
		pull(64)
		pull(64)
		pull(64)
		pull(400)
		return out
	}
	with, without := run(true), run(false)
	for i := range without {
		if with[i] != without[i] {
			t.Fatalf("sample %d = %v across the boundary, want %v as without it", i, with[i], without[i])
		}
	}
	checkRamp(t, "across the boundary", with[200:], gainOf(-30), gainOf(0), gainRampFrames(44100))
}

// Paused, the device does not pull the stage, so the ramp waits: a change
// made while paused ramps from the level before the pause when playback
// resumes, and a ramp interrupted by a pause continues where it was.
func TestRampWaitsThroughAPause(t *testing.T) {
	r := newRampRig(t, 48000)
	ctrl := &beep.Ctrl{Streamer: r.v}
	pull := func(n int) []float64 {
		s := make([][2]float64, n)
		ctrl.Stream(s)
		out := make([]float64, n)
		for i := range s {
			out[i] = s[i][0]
		}
		return out
	}
	r.p.SetVolume(-24)
	pull(500)
	r.p.SetVolume(0)
	a := pull(r.n / 2)
	ctrl.Paused = true
	r.p.SetVolume(-6)
	for i, x := range pull(1000) {
		if x != 0 {
			t.Fatalf("paused: sample %d = %v", i, x)
		}
	}
	ctrl.Paused = false
	checkRamp(t, "after the pause", pull(3*r.n), a[len(a)-1], gainOf(-6), r.n)

	r.p.SetMuted(true)
	for i, x := range pull(10) {
		if x != 0 {
			t.Fatalf("muted: sample %d = %v", i, x)
		}
	}
	ctrl.Paused = true
	pull(100)
	r.p.SetMuted(false) // released while paused
	ctrl.Paused = false
	checkRamp(t, "released while paused", pull(3*r.n), 0, gainOf(-6), r.n)
}

// The ramp's state is the audio goroutine's and costs no allocation.
func TestGainRampDoesNotAllocate(t *testing.T) {
	r := newRampRig(t, 48000)
	buf := make([][2]float64, 512)
	db := 0.0
	if n := testing.AllocsPerRun(200, func() {
		db = -db - 1
		r.p.SetVolume(db)
		r.v.Stream(buf)
	}); n != 0 {
		t.Errorf("%v allocations per buffer, want 0", n)
	}
}

// Through the whole chain, from a decoded file to a modelled device: a
// mute holds through Stop, a new PlayAt, a seek and a pause, every frame
// silent; the release then ramps up from silence to the level.
func TestRampThroughThePlayerLifecycle(t *testing.T) {
	p, m := newModelPlayer(t, r12BufferMs, 2, 0, false)
	n := gainRampFrames(fixtureRate)
	dc := writeDCFixture(t, 30)
	p.SetVolume(-6)
	p.SetMuted(true)
	if err := p.PlayAt(dc, 0, 0); err != nil {
		t.Fatal(err)
	}
	m.steps(8)
	p.Stop()
	if err := p.PlayAt(dc, 0, time.Second); err != nil {
		t.Fatal(err)
	}
	m.steps(8)
	if err := p.Seek(2 * time.Second); err != nil {
		t.Fatal(err)
	}
	m.steps(8)
	p.TogglePause()
	m.drain(2 * r12BufferMs * time.Millisecond)
	p.TogglePause()
	m.steps(8)
	for i, f := range m.out {
		if f != [2]float64{} {
			t.Fatalf("muted: frame %d = %v", i, f)
		}
	}

	p.SetMuted(false)
	at := len(m.out)
	m.drain(2 * r12BufferMs * time.Millisecond)
	heard := m.out[at:]
	i := 0
	for i < len(heard) && heard[i][0] == 0 {
		i++ // what the device held from before the release
	}
	want := level(-6, false)
	if i+n > len(heard) {
		t.Fatalf("the release never arrived in %d frames", len(heard))
	}
	got := make([]float64, n+100)
	for j := range got {
		got[j] = heard[i+j][0] / 0.25
	}
	checkRamp(t, "release through the chain", got, 0, want/0.25, n)

}

// A discontinuity (switch, seek, Stop) resets the chain's history before
// the volume stage (F3, resetDSPHistory) and leaves the ramp alone: a
// ramp it falls in continues where it was, neither restarted nor cut.
func TestDiscontinuityLeavesTheRampAlone(t *testing.T) {
	run := func(reset bool) []float64 {
		r := newRampRig(t, 44100)
		r.p.SetVolume(-30)
		out := r.play(300, 64)
		r.p.SetVolume(0)
		out = append(out, r.play(100, 64)...)
		if reset {
			r.p.resetDSPHistory()
		}
		return append(out, r.play(400, 64)...)
	}
	with, without := run(true), run(false)
	for i := range without {
		if with[i] != without[i] {
			t.Fatalf("sample %d = %v after the reset, want %v", i, with[i], without[i])
		}
	}
	checkRamp(t, "through the reset", with[300:], gainOf(-30), gainOf(0), gainRampFrames(44100))
}
