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

// A paced pull whose stream goes quiet for gaps shorter than the stall
// limit, between audible stretches, plays on past the limit to the stream's
// end: the limit is time since the last audible pull, not the track's
// length. The quiet pulls after the first limit has passed are what fail if
// an audible pull stops renewing the limit.
func TestAmnPullPacedPlaysPastStallLimit(t *testing.T) {
	const (
		period  = spotifySampleRate / 4       // 250 ms at real time
		audible = spotifySampleRate * 8 / 100 // 80 ms of tone, then 170 ms quiet
		total   = spotifySampleRate * 3 / 2   // 1.5 s: five limits long
		stall   = 300 * time.Millisecond      // each quiet gap is well under it
	)
	pos := 0
	tone := beep.StreamerFunc(func(s [][2]float64) (int, bool) {
		if pos >= total {
			return 0, false
		}
		n := min(len(s), total-pos)
		for i := range n {
			if (pos+i)%period < audible {
				s[i] = [2]float64{0.1, -0.1}
			} else {
				s[i] = [2]float64{}
			}
		}
		pos += n
		return n, true
	})
	msg, finished := amnPullFor(t, tone, 1, stall, 10*time.Second)
	if !finished || msg != "" {
		t.Fatalf("a paced 1.5 s stream, audible 80 ms in every 250 ms: finished %v, failure %q; want it played to its end", finished, msg)
	}
}
