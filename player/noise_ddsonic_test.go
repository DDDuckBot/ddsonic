package player

// ddsonic: generated noise (#47) plays through the ordinary pipeline, as one
// source among others: a track that replaces it is heard alone from its
// first frame, and Stop silences it.

import (
	"math"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/internal/noise"
)

func TestNoisePlaysAndHandsOff(t *testing.T) {
	p, m := newModelPlayer(t, r12BufferMs, 2, 0, false)
	p.RegisterStreamerFactory(noise.Scheme, noise.Factory(fixtureRate))
	b := writeFixture(t, "b.wav", -1, 3)

	if err := p.PlayAt(noise.URI(noise.Pink), 0, 0); err != nil {
		t.Fatal(err)
	}
	m.steps(40)
	heard := m.out[len(m.out)/2:] // past the start
	var sum, peak float64
	for _, f := range heard {
		sum += f[0]*f[0] + f[1]*f[1]
		peak = math.Max(peak, math.Max(math.Abs(f[0]), math.Abs(f[1])))
	}
	if rms := 10 * math.Log10(sum/float64(2*len(heard))); !(rms > -40 && rms < -18) || !(peak < 0.5) {
		t.Fatalf("noise heard at %.1f dBFS RMS, peak %.2f; want a steady, unclipped level", rms, peak)
	}
	if p.Duration() != 0 || !p.IsPlaying() {
		t.Errorf("Duration %v, playing %v; want no length, playing", p.Duration(), p.IsPlaying())
	}

	// Playing a track from the library (Stop, then play, as
	// libraryPlayTracks does) replaces the noise: once the device has
	// played out what it held, the track is heard alone from its first
	// frame, unmixed (its frames are bit-exact).
	p.Stop()
	m.drain(2 * r12BufferMs * time.Millisecond)
	m.mark("playB")
	at := len(m.out)
	if err := p.PlayAt(b, 0, 0); err != nil {
		t.Fatal(err)
	}
	m.steps(8)
	onlyFromStart(t, m, at, 'B', 1)

	// Noise replaces the track the same way; Stop then ends it, and once
	// the device has drained nothing more is heard.
	p.Stop()
	m.drain(2 * r12BufferMs * time.Millisecond)
	if err := p.PlayAt(noise.URI(noise.Brown), 0, 0); err != nil {
		t.Fatal(err)
	}
	m.steps(8)
	if m.out[len(m.out)-1] == ([2]float64{}) {
		t.Error("brown noise is silent")
	}
	p.Stop()
	m.drain(2 * r12BufferMs * time.Millisecond)
	stopped := len(m.out)
	m.steps(8)
	for i, f := range m.out[stopped:] {
		if f != ([2]float64{}) {
			t.Fatalf("frame %d after Stop drained is %v, want silence", i, f)
		}
	}
}
