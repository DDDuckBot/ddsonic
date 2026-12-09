package mediactl

import (
	"math"
	"testing"

	"github.com/bjarneo/cliamp/internal/playback"
)

// Homeward §8: MPRIS Volume keeps its amplitude law, 1.0 at the +6 dB
// ceiling, across the whole fixed range: every level from -50 dB reads
// positive, and only mute reads 0.
func TestVolumeConversionCoversTheFixedRange(t *testing.T) {
	for _, tt := range []struct{ db, want float64 }{
		{6, 1},
		{0, 0.5011872336272722},     // 10^(-6/20)
		{-30, 0.015848931924611134}, // 10^(-36/20): unchanged from before
		{-50, 0.001584893192461114}, // 10^(-56/20): no longer 0
		{-90, 0.001584893192461114}, // below the range: the floor
		{20, 1},
	} {
		if got := dbToLinear(tt.db); math.Abs(got-tt.want) > 1e-15 {
			t.Errorf("dbToLinear(%v) = %v, want %v", tt.db, got, tt.want)
		}
	}
	for _, tt := range []struct{ v, want float64 }{
		{1, 6},
		{2, 6},
		{0.5011872336272722, 0},
		{0.001584893192461114, -50},
		{1e-9, -50}, // the least positive volume is the floor, not silence
	} {
		if got := linearToDb(tt.v); math.Abs(got-tt.want) > 1e-9 {
			t.Errorf("linearToDb(%v) = %v, want %v", tt.v, got, tt.want)
		}
	}
}

// The mapping is strictly monotonic with no step across -50..+6, and a
// value read back and written again lands on the same level: no jump.
func TestVolumeConversionIsMonotonicAndRoundTrips(t *testing.T) {
	prev := 0.0
	for db := -50.0; db <= 6; db += 0.25 {
		v := dbToLinear(db)
		if v <= prev {
			t.Fatalf("dbToLinear(%v) = %v, not above %v", db, v, prev)
		}
		prev = v
		if got := linearToDb(v); math.Abs(got-db) > 1e-9 {
			t.Fatalf("linearToDb(dbToLinear(%v)) = %v", db, got)
		}
	}
}

// MPRIS reports 0 while muted, whatever the level, and the level once
// unmuted, the -50 dB floor included.
func TestMPRISVolumeIsZeroOnlyWhileMuted(t *testing.T) {
	for _, db := range []float64{-50, -40, -12, 0, 6} {
		if got := mprisVolume(playback.State{VolumeDB: db, Muted: true}); got != 0 {
			t.Errorf("muted at %v dB: Volume = %v, want 0", db, got)
		}
		if got := mprisVolume(playback.State{VolumeDB: db}); got <= 0 {
			t.Errorf("unmuted at %v dB: Volume = %v, want above 0", db, got)
		}
	}
}

// A Volume write: 0 or below is mute, keeping the level; a positive value
// sets the mapped level (the command unmutes); NaN changes nothing.
func TestMPRISVolumeWrite(t *testing.T) {
	for _, tt := range []struct {
		v    float64
		want any
	}{
		{0, playback.MuteMsg{}},
		{-0.5, playback.MuteMsg{}},
		{math.Inf(-1), playback.MuteMsg{}},
		{1e-9, playback.SetVolumeMsg{VolumeDB: -50}},
		{1, playback.SetVolumeMsg{VolumeDB: 6}},
		{1.5, playback.SetVolumeMsg{VolumeDB: 6}},
		{math.Inf(1), playback.SetVolumeMsg{VolumeDB: 6}},
		{math.NaN(), nil},
	} {
		got, ok := volumeWrite(tt.v)
		if tt.want == nil {
			if ok {
				t.Errorf("volumeWrite(%v) = %#v, want nothing", tt.v, got)
			}
			continue
		}
		if !ok || got != tt.want {
			t.Errorf("volumeWrite(%v) = %#v, %v; want %#v", tt.v, got, ok, tt.want)
		}
	}
}
