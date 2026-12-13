package player

// Homeward §7–8: the decoded samples a device is handed through mute, the
// volume keys while muted, MPRIS Volume 0, an explicit level and the
// restore. A constant WAV, decoded by the player, through the whole chain
// to a modelled device (no audio device, no system mixer): every frame is
// exactly 0.25 times the gain of the state it was produced in.

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// writeDCFixture writes a 16-bit stereo WAV whose every sample is 0.25.
func writeDCFixture(t *testing.T, seconds float64) string {
	t.Helper()
	n := int(seconds * fixtureRate)
	data := make([]byte, 0, n*4)
	for range 2 * n {
		data = binary.LittleEndian.AppendUint16(data, 8192) // 8192/32768
	}
	var h []byte
	h = append(h, "RIFF"...)
	h = binary.LittleEndian.AppendUint32(h, uint32(36+len(data)))
	h = append(h, "WAVEfmt "...)
	h = binary.LittleEndian.AppendUint32(h, 16)
	h = binary.LittleEndian.AppendUint16(h, 1)
	h = binary.LittleEndian.AppendUint16(h, 2)
	h = binary.LittleEndian.AppendUint32(h, fixtureRate)
	h = binary.LittleEndian.AppendUint32(h, fixtureRate*4)
	h = binary.LittleEndian.AppendUint16(h, 4)
	h = binary.LittleEndian.AppendUint16(h, 16)
	h = append(h, "data"...)
	h = binary.LittleEndian.AppendUint32(h, uint32(len(data)))
	path := filepath.Join(t.TempDir(), "dc.wav")
	if err := os.WriteFile(path, append(h, data...), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// level is the sample value heard at db, or 0 muted: the source's 0.25
// through the volume stage's gain, the common headroom included (#330).
func level(db float64, muted bool) float64 {
	if muted {
		return 0
	}
	return 0.25 * (reserve * math.Pow(10, db/20))
}

func TestDecodedSamplesThroughMuteAndRestore(t *testing.T) {
	p, m := newModelPlayer(t, r12BufferMs, 2, 0, false)
	if err := p.PlayAt(writeDCFixture(t, 30), 0, 0); err != nil {
		t.Fatal(err)
	}
	// The order the commands store in (ui/model, daemon.go): a level, then
	// the release; mute alone; a key that keeps the mute stores nothing.
	userLevel := func(db float64) func() { return func() { p.SetVolume(db); p.SetMuted(false) } }
	mute := func() { p.SetMuted(true) }
	unmute := func() { p.SetMuted(false) }

	p.SetVolume(MaxVolume)
	m.steps(16)
	prev := level(MaxVolume, false)
	ramped := 0 // #330 (F11): ramp frames heard over all the steps
	if got := m.out[len(m.out)-1][0]; got != prev {
		t.Fatalf("playing at +6 dB: sample %v, want %v", got, prev)
	}

	for _, s := range []struct {
		name string
		do   func()
		want float64
	}{
		{"M mutes at the ceiling", mute, level(0, true)},
		{"- keeps the mute", func() {}, level(0, true)},
		{"+ unmutes at the floor", userLevel(MinVolume), level(MinVolume, false)},
		{"M mutes at the floor", mute, level(0, true)},
		{"M restores the floor", unmute, level(MinVolume, false)},
		{"a level", userLevel(-12), level(-12, false)},
		{"MPRIS 0 mutes", mute, level(0, true)},
		{"- keeps the mute again", func() {}, level(0, true)},
		{"M restores -12", unmute, level(-12, false)},
		{"MPRIS 0 again", mute, level(0, true)},
		{"MPRIS positive unmutes at its level", userLevel(-40), level(-40, false)},
		{"M mutes", mute, level(0, true)},
		{"explicit -3 unmutes at it", userLevel(-3), level(-3, false)},
		{"M mutes at -3", mute, level(0, true)},
		{"+ at the floor, not -2", userLevel(MinVolume), level(MinVolume, false)},
	} {
		at := len(m.out)
		s.do()
		m.drain(2 * r12BufferMs * time.Millisecond)
		heard := m.out[at:]
		// The device plays out what it held, at the state before, then the
		// new state alone: never a third level, nor the old one again.
		// #330 (F11): a level reached from a lower or higher one ramps to
		// it over at most the ramp's samples, each strictly between the
		// two and on the way; a mute has no ramp.
		i := 0
		for i < len(heard) && heard[i][0] == prev && heard[i][1] == prev {
			i++
		}
		if i == len(heard) && prev != s.want {
			t.Fatalf("%s: the new level %v never arrived", s.name, s.want)
		}
		ramp := 0
		for last := prev; s.want != 0 && i < len(heard) && heard[i][0] != s.want; i++ {
			f := heard[i]
			between := (f[0]-prev)*(s.want-f[0]) > 0 && (f[0]-last)*(s.want-prev) > 0
			if f[1] != f[0] || !between {
				t.Fatalf("%s: frame %d = %v, not on the way from %v to %v", s.name, i, f, last, s.want)
			}
			last = f[0]
			ramp++
		}
		ramped += ramp
		if ramp >= gainRampFrames(fixtureRate) {
			t.Fatalf("%s: %d ramp frames, the ramp is %d", s.name, ramp, gainRampFrames(fixtureRate))
		}
		for j, f := range heard[i:] {
			if f[0] != s.want || f[1] != s.want {
				t.Fatalf("%s: frame %d = %v, want %v after %d frames at %v", s.name, i+j, f, s.want, i, prev)
			}
		}
		prev = s.want
	}
	if ramped == 0 {
		t.Error("no ramp frame was heard: the chain did not ramp")
	}
}
