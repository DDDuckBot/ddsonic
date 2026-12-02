package player

import (
	"fmt"
	"math"
	"testing"
	"time"
)

// #214: at a speed other than 1.0x the speed stage holds source and output
// frames (speed.go). A track switch, a seek or a Stop must not leave them to
// be played before the new track or position. Measured on the output model
// of r12_output_ddsonic_test.go with the real Player chain. The frames the
// device already holds at the action are the output's latency (#83), not
// this stage's, so the check starts after them: everything the device reads
// from the chain after the action.

var speedResetSpeeds = []float64{0.5, 0.75, 1.0, 1.25, 1.5, 2.0}

// chainStart is where in the record the frames read from the chain after now
// begin: the device's player buffer was read before.
func chainStart(m *otoModel) int { return len(m.out) + len(m.queue) }

// firstAfter checks that the record from at on starts with track's frame
// first and has no frame of the other track.
func firstAfter(t *testing.T, m *otoModel, at int, track byte, first int) {
	t.Helper()
	if at >= len(m.out) {
		t.Fatalf("nothing recorded after frame %d", at)
	}
	tr, c := frameOf(m.out[at])
	if tr != track || c != first {
		t.Errorf("first frame from the chain is %c@%d, want %c@%d; heard:%s", tr, c, track, first, describe(m))
	}
	for i, f := range m.out[at:] {
		if tr, _ := frameOf(f); tr != track && tr != '0' {
			t.Errorf("frame %d after the action is from track %c; heard:%s", i, tr, describe(m))
			return
		}
	}
}

func TestSpeedSwitchPlaysNoOldTrack(t *testing.T) {
	for _, speed := range speedResetSpeeds {
		t.Run(fmt.Sprintf("%.2fx", speed), func(t *testing.T) {
			p, m := newModelPlayer(t, r12BufferMs, 2, 0, false)
			a := writeFixture(t, "a.wav", 1, 3)
			b := writeFixture(t, "b.wav", -1, 3)
			p.SetSpeed(speed)
			if err := p.PlayAt(a, 0, 0); err != nil {
				t.Fatal(err)
			}
			m.steps(7)
			at := chainStart(m)
			m.mark("playB")
			if err := p.PlayAt(b, 0, 0); err != nil {
				t.Fatal(err)
			}
			m.steps(12)
			firstAfter(t, m, at, 'B', 1)
		})
	}
}

func TestSpeedStopThenPlayPlaysNoOldTrack(t *testing.T) {
	for _, speed := range speedResetSpeeds {
		t.Run(fmt.Sprintf("%.2fx", speed), func(t *testing.T) {
			p, m := newModelPlayer(t, r12BufferMs, 2, 0, false)
			a := writeFixture(t, "a.wav", 1, 3)
			b := writeFixture(t, "b.wav", -1, 3)
			p.SetSpeed(speed)
			if err := p.PlayAt(a, 0, 0); err != nil {
				t.Fatal(err)
			}
			m.steps(7)
			p.Stop()
			m.drain(2 * r12BufferMs * time.Millisecond)
			at := chainStart(m)
			m.mark("playB")
			if err := p.PlayAt(b, 0, 0); err != nil {
				t.Fatal(err)
			}
			m.steps(12)
			firstAfter(t, m, at, 'B', 1)
		})
	}
}

func TestSpeedSeekPlaysNoOldPosition(t *testing.T) {
	for _, speed := range speedResetSpeeds {
		t.Run(fmt.Sprintf("%.2fx", speed), func(t *testing.T) {
			p, m := newModelPlayer(t, r12BufferMs, 2, 0, false)
			a := writeFixture(t, "a.wav", 1, 3)
			p.SetSpeed(speed)
			if err := p.PlayAt(a, 0, 0); err != nil {
				t.Fatal(err)
			}
			m.steps(7)
			at := chainStart(m)
			m.mark("seek")
			if err := p.Seek(time.Second); err != nil {
				t.Fatal(err)
			}
			speaker.Lock()
			want := p.current.decoder.Position()%counterWrap + 1
			speaker.Unlock()
			m.steps(12)
			firstAfter(t, m, at, 'A', want)
		})
	}
}

// The reset keeps a speed's time-stretching: after a switch, the new track
// still plays at the speed (source consumed at about speed times the frames
// heard), not passed through.
func TestSpeedSwitchKeepsTheSpeed(t *testing.T) {
	p, m := newModelPlayer(t, r12BufferMs, 2, 0, false)
	a := writeFixture(t, "a.wav", 1, 3)
	b := writeFixture(t, "b.wav", -1, 3)
	p.SetSpeed(1.5)
	if err := p.PlayAt(a, 0, 0); err != nil {
		t.Fatal(err)
	}
	m.steps(7)
	at := chainStart(m)
	if err := p.PlayAt(b, 0, 0); err != nil {
		t.Fatal(err)
	}
	m.steps(20)
	heard := chainStart(m) - at // frames read from the chain since the switch
	speaker.Lock()
	read := p.current.decoder.Position()
	speaker.Unlock()
	// read includes the stage's look-ahead (at most a window and a search).
	if got := float64(read) / float64(heard); math.Abs(got-1.5) > float64(tsWin+tsSearch)/float64(heard)+0.05 {
		t.Errorf("read %d source frames for %d output (%.2fx), want about 1.5x", read, heard, got)
	}
}
