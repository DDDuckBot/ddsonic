//go:build memprobe && linux

package spotify

import (
	"fmt"
	"runtime"
	"testing"
	"time"

	"github.com/gopxl/beep/v2"
)

// amnFatalTB stands in for the probe's *testing.T inside amnPull: Fatalf
// reports the message and ends the pulling goroutine, as t.Fatalf would.
type amnFatalTB struct {
	testing.TB
	msg chan<- string
}

func (f amnFatalTB) Fatalf(format string, args ...any) {
	f.msg <- fmt.Sprintf(format, args...)
	runtime.Goexit()
}

// amnPullFor runs amnPull on s at the given pace and stall limit, and says
// how it ended: its failure message, or "" when it returned.
func amnPullFor(t *testing.T, s beep.Streamer, pace float64, stall, wait time.Duration) (msg string, finished bool) {
	t.Helper()
	oldPace, oldStall := amnPace, amnStall
	amnPace, amnStall = pace, stall
	t.Cleanup(func() { amnPace, amnStall = oldPace, oldStall })
	fail := make(chan string, 1)
	done := make(chan struct{})
	go func() {
		amnPull(amnFatalTB{TB: t, msg: fail}, s, 0)
		close(done)
	}()
	select {
	case m := <-fail:
		return m, true
	case <-done:
		return "", true
	case <-time.After(wait):
		return "", false
	}
}

// A paced pull whose stream never says anything audible fails once the
// stall limit has passed, instead of pulling silence forever.
func TestAmnPullPacedFailsWithoutAudibleProgress(t *testing.T) {
	silent := beep.StreamerFunc(func(s [][2]float64) (int, bool) {
		clear(s)
		return len(s), true
	})
	msg, finished := amnPullFor(t, silent, 1, 300*time.Millisecond, 5*time.Second)
	if !finished {
		t.Fatal("a paced pull of a silent stream was still running after 5 s; want it to fail after the 300 ms stall limit")
	}
	if msg == "" {
		t.Fatal("a paced pull of a silent stream returned; want it to fail")
	}
}

// A paced pull that keeps getting audible pairs plays on past the stall
// limit to the stream's end: the limit is time since the last audible pull,
// not the track's length.
func TestAmnPullPacedPlaysPastStallLimit(t *testing.T) {
	left := spotifySampleRate // one second at real time
	tone := beep.StreamerFunc(func(s [][2]float64) (int, bool) {
		if left <= 0 {
			return 0, false
		}
		n := min(len(s), left)
		for i := range n {
			s[i] = [2]float64{0.1, -0.1}
		}
		left -= n
		return n, true
	})
	msg, finished := amnPullFor(t, tone, 1, 300*time.Millisecond, 10*time.Second)
	if !finished || msg != "" {
		t.Fatalf("a paced 1 s audible stream: finished %v, failure %q; want it played to its end", finished, msg)
	}
}
