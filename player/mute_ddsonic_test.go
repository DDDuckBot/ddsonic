package player

// ddsonic (#274 §12): the volume range is fixed at -50..+6 dB, and mute is
// silence in the shared gain stage, apart from the volume.

import (
	"math"
	"testing"
	"time"
)

// The range is fixed: the floor is -50 dB whatever was set before.
func TestVolumeRangeIsFixed(t *testing.T) {
	p := &Player{}
	for _, tt := range []struct{ in, want float64 }{
		{-90, MinVolume}, {-51, MinVolume}, {-50, -50}, {-12, -12}, {6, 6}, {7, MaxVolume},
	} {
		p.SetVolume(tt.in)
		if got := p.Volume(); got != tt.want {
			t.Errorf("SetVolume(%v): Volume() = %v, want %v", tt.in, got, tt.want)
		}
	}
	if MinVolume != -50 || MaxVolume != 6 {
		t.Errorf("range = %v..%v, want -50..+6", MinVolume, MaxVolume)
	}
}

// Muted, the volume stage outputs exact zeros, at any volume, the +6 dB
// ceiling included, and the volume stays the pre-mute level; unmuting
// restores that level's gain.
func TestMuteIsSilenceAndUnmuteRestores(t *testing.T) {
	for _, db := range []float64{MinVolume, -12, 0, MaxVolume} {
		r := newFadeRig(t)
		r.p.SetVolume(db)
		r.p.SetMuted(true)
		for i, got := range r.play(200, 64) {
			if got != 0 {
				t.Fatalf("%v dB muted: sample %d = %v, want 0", db, i, got)
			}
		}
		if !r.p.Muted() || r.p.Volume() != db {
			t.Fatalf("%v dB muted: Muted %v, Volume %v; want true, %v", db, r.p.Muted(), r.p.Volume(), db)
		}
		r.p.SetMuted(false)
		want := math.Pow(10, db/20)
		for i, got := range r.play(64, 64) {
			if got != want {
				t.Fatalf("%v dB unmuted: sample %d = %v, want %v", db, i, got, want)
			}
		}
	}
}

// Mute and the sleep fade compose: muted is silent through a fade, its
// cancel and its restore, and neither the fade nor the volume unmutes.
func TestMuteComposesWithTheFade(t *testing.T) {
	r := newFadeRig(t)
	r.p.SetVolume(-6)
	r.p.SetMuted(true)
	r.p.FadeOutUntil(fadeT0.Add(100 * time.Millisecond))
	r.play(50, 16)
	r.p.CancelFade()
	r.play(200, 16)
	r.p.ResetFade()
	r.p.SetVolume(-3) // an internal volume change: mute is the caller's
	for i, got := range r.play(64, 16) {
		if got != 0 {
			t.Fatalf("sample %d = %v, want 0", i, got)
		}
	}
	for i, got := range r.out {
		if got != 0 {
			t.Fatalf("output %d = %v, want 0", i, got)
		}
	}
	if !r.p.Muted() {
		t.Error("the fade or SetVolume unmuted")
	}
}
