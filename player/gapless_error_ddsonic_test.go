package player

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/gopxl/beep/v2"
)

// failingDecoder plays a constant level for length frames, or fails after
// failAt frames with failErr, as a decoder that loses its source mid-track.
type failingDecoder struct {
	mu      sync.Mutex
	level   float64
	length  int
	failAt  int // 0: plays to length
	failErr error
	pos     int
	err     error
	closed  chan struct{}
	once    sync.Once
}

func newFailingDecoder(level float64, length int) *failingDecoder {
	return &failingDecoder{level: level, length: length, closed: make(chan struct{})}
}

func (d *failingDecoder) Stream(samples [][2]float64) (int, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	end := d.length
	if d.failAt > 0 {
		end = d.failAt
	}
	n := min(len(samples), end-d.pos)
	for i := range n {
		samples[i] = [2]float64{d.level, d.level}
	}
	d.pos += n
	if n < len(samples) && d.failAt > 0 {
		d.err = d.failErr
	}
	return n, n > 0
}

func (d *failingDecoder) Err() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.err
}
func (d *failingDecoder) Len() int { return d.length }
func (d *failingDecoder) Position() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.pos
}
func (*failingDecoder) Seek(int) error { return nil }
func (d *failingDecoder) Close() error {
	d.once.Do(func() { close(d.closed) })
	return nil
}

var failingFormat = beep.Format{SampleRate: 100, NumChannels: 2, Precision: 2}

func failingPipeline(path string, d *failingDecoder) *trackPipeline {
	return &trackPipeline{decoder: d, stream: d, format: failingFormat, path: path}
}

// startedGaplessPlayer is a Player whose chain is already built, without a real
// audio device; the test drives the gapless streamer as the audio thread would.
func startedGaplessPlayer() *Player {
	p := &Player{sr: 100, gapless: &gaplessStreamer{}, started: true, ctrl: &beep.Ctrl{}}
	p.gapless.onSwap = p.handleGaplessSwap
	return p
}

// pull reads one buffer from the gapless streamer under the speaker lock, as
// the audio thread does.
func pullGapless(p *Player, frames int) [][2]float64 {
	buf := make([][2]float64, frames)
	speaker.Lock()
	p.gapless.Stream(buf)
	speaker.Unlock()
	return buf
}

var errSourceLost = errors.New("source lost")

// The regression: the outgoing track fails mid-track while the next one is
// preloaded. The next track must still be heard without a gap, and the
// transition must report the old track's failure against that old track.
func TestGaplessTransitionKeepsOutgoingError(t *testing.T) {
	p := startedGaplessPlayer()
	p.SetPlaybackGeneration(1)
	old := newFailingDecoder(0.25, 100) // 1 s at 100 Hz
	old.failAt, old.failErr = 30, errSourceLost
	next := newFailingDecoder(0.5, 100)
	if err := p.playPipelineForGeneration(failingPipeline("/music/a.flac", old), 1); err != nil {
		t.Fatal(err)
	}
	if err := p.preloadPipeline(failingPipeline("/music/b.flac", next)); err != nil {
		t.Fatal(err)
	}

	buf := pullGapless(p, 50)
	if buf[29][0] != 0.25 || buf[30][0] != 0.5 || buf[49][0] != 0.5 {
		t.Fatalf("frames 29/30/49 = %v/%v/%v, want the old track then the preloaded one with no gap",
			buf[29][0], buf[30][0], buf[49][0])
	}

	if !p.GaplessAdvanced() {
		t.Fatal("GaplessAdvanced() = false after the transition")
	}
	got := p.LastPlayed()
	want := FinishedTrack{Path: "/music/a.flac", Elapsed: 300 * time.Millisecond, Duration: time.Second, Err: errSourceLost}
	if got != want {
		t.Fatalf("LastPlayed() = %+v, want %+v", got, want)
	}
	if err := p.StreamErr(); err != nil {
		t.Fatalf("StreamErr() = %v after the transition, want the new track's (nil)", err)
	}
	if p.GaplessAdvanced() {
		t.Fatal("the transition was reported twice")
	}
	if got := p.LastPlayed(); got != want {
		t.Fatalf("LastPlayed() = %+v after the advance was consumed, want it kept: %+v", got, want)
	}
	select {
	case <-old.closed:
	case <-time.After(time.Second):
		t.Fatal("the outgoing pipeline was not closed")
	}
	p.suspended = true
	p.Stop()
}

// A clean end keeps the normal report: full elapsed time, no error.
func TestGaplessTransitionReportsCleanEnd(t *testing.T) {
	p := startedGaplessPlayer()
	old := newFailingDecoder(0.25, 30)
	if err := p.playPipeline(failingPipeline("/music/a.flac", old)); err != nil {
		t.Fatal(err)
	}
	if err := p.preloadPipeline(failingPipeline("/music/b.flac", newFailingDecoder(0.5, 100))); err != nil {
		t.Fatal(err)
	}
	if buf := pullGapless(p, 50); buf[29][0] != 0.25 || buf[30][0] != 0.5 {
		t.Fatalf("frames 29/30 = %v/%v, want a gapless handoff", buf[29][0], buf[30][0])
	}
	if !p.GaplessAdvanced() {
		t.Fatal("GaplessAdvanced() = false after the transition")
	}
	want := FinishedTrack{Path: "/music/a.flac", Elapsed: 300 * time.Millisecond, Duration: 300 * time.Millisecond}
	if got := p.LastPlayed(); got != want {
		t.Fatalf("LastPlayed() = %+v, want %+v", got, want)
	}
	p.suspended = true
	p.Stop()
}

// A transition is reported only to the playback request it continued. A
// manual start, a Stop, or a newer request made before the UI took it
// supersedes it, so the old track's ending never lands on the new one.
func TestSupersededGaplessTransitionIsNotReported(t *testing.T) {
	cases := []struct {
		name      string
		supersede func(*testing.T, *Player)
	}{
		{"manual start", func(t *testing.T, p *Player) {
			p.SetPlaybackGeneration(2)
			if err := p.playPipelineForGeneration(failingPipeline("/music/c.flac", newFailingDecoder(0.75, 100)), 2); err != nil {
				t.Fatal(err)
			}
		}},
		{"stop", func(t *testing.T, p *Player) {
			p.suspended = true
			p.Stop()
		}},
		// A stream start still connecting: the request has moved on before
		// any pipeline replaced the transitioned one.
		{"newer request", func(t *testing.T, p *Player) { p.SetPlaybackGeneration(2) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := startedGaplessPlayer()
			p.SetPlaybackGeneration(1)
			old := newFailingDecoder(0.25, 100)
			old.failAt, old.failErr = 30, errSourceLost
			if err := p.playPipelineForGeneration(failingPipeline("/music/a.flac", old), 1); err != nil {
				t.Fatal(err)
			}
			if err := p.preloadPipeline(failingPipeline("/music/b.flac", newFailingDecoder(0.5, 100))); err != nil {
				t.Fatal(err)
			}
			pullGapless(p, 50)

			tc.supersede(t, p)
			if p.GaplessAdvanced() {
				t.Fatal("GaplessAdvanced() = true for a superseded transition")
			}
			if got := p.LastPlayed(); got != (FinishedTrack{}) {
				t.Fatalf("LastPlayed() = %+v, want nothing from the superseded transition", got)
			}
			p.suspended = true
			p.Stop()
		})
	}
}

// A late callback for a preload that was since replaced records nothing.
func TestStaleGaplessCallbackRecordsNothing(t *testing.T) {
	p := startedGaplessPlayer()
	old := newFailingDecoder(0.25, 100)
	old.failAt, old.failErr = 30, errSourceLost
	if err := p.playPipeline(failingPipeline("/music/a.flac", old)); err != nil {
		t.Fatal(err)
	}
	if err := p.preloadPipeline(failingPipeline("/music/b.flac", newFailingDecoder(0.5, 100))); err != nil {
		t.Fatal(err)
	}
	p.handleGaplessSwap(p.nextPipeline.gaplessToken + 1)
	if p.GaplessAdvanced() {
		t.Fatal("GaplessAdvanced() = true for a stale callback")
	}
	if got := p.StreamErr(); got != nil {
		t.Fatalf("StreamErr() = %v before the old track failed", got)
	}
	p.suspended = true
	p.Stop()
}

// An error just before an exact decoder length is still the track's
// terminal error, recorded with how far it really got. (#330 F2 review B1)
func TestGaplessTransitionKeepsErrorNearExactEnd(t *testing.T) {
	p := startedGaplessPlayer()
	old := newFailingDecoder(0.25, 18000) // exactly 180 s at 100 Hz
	old.failAt, old.failErr = 17910, errSourceLost
	if err := p.playPipeline(failingPipeline("/music/a.flac", old)); err != nil {
		t.Fatal(err)
	}
	if err := p.preloadPipeline(failingPipeline("/music/b.flac", newFailingDecoder(0.5, 100))); err != nil {
		t.Fatal(err)
	}
	pullGapless(p, 17950)
	if !p.GaplessAdvanced() {
		t.Fatal("GaplessAdvanced() = false after the transition")
	}
	want := FinishedTrack{Path: "/music/a.flac", Elapsed: 179100 * time.Millisecond, Duration: 180 * time.Second, Err: errSourceLost}
	if got := p.LastPlayed(); got != want {
		t.Fatalf("LastPlayed() = %+v, want %+v", got, want)
	}
	p.suspended = true
	p.Stop()
}

// unknownLengthDecoder is a finite stream whose length the decoder cannot
// tell, such as an HTTP download that never finished, so only the metadata
// hint gives a duration.
type unknownLengthDecoder struct{ *failingDecoder }

func (unknownLengthDecoder) Len() int { return 0 }

// A finite stream whose metadata understates its length fails after the hint
// has passed. The record keeps the real elapsed time past the hint and the
// error. (#330 F2 review B1)
func TestGaplessTransitionKeepsErrorPastUnderstatedHint(t *testing.T) {
	p := startedGaplessPlayer()
	old := newFailingDecoder(0.25, 6000) // really 60 s
	old.failAt, old.failErr = 3500, errSourceLost
	tp := failingPipeline("/music/episode.mp3", old)
	tp.decoder, tp.stream = unknownLengthDecoder{old}, unknownLengthDecoder{old}
	tp.knownDuration = 30 * time.Second // the hint understates it
	if err := p.playPipeline(tp); err != nil {
		t.Fatal(err)
	}
	if err := p.preloadPipeline(failingPipeline("/music/b.flac", newFailingDecoder(0.5, 100))); err != nil {
		t.Fatal(err)
	}
	pullGapless(p, 3550)
	if !p.GaplessAdvanced() {
		t.Fatal("GaplessAdvanced() = false after the transition")
	}
	want := FinishedTrack{Path: "/music/episode.mp3", Elapsed: 35 * time.Second, Duration: 30 * time.Second, Err: errSourceLost}
	if got := p.LastPlayed(); got != want {
		t.Fatalf("LastPlayed() = %+v, want %+v", got, want)
	}
	p.suspended = true
	p.Stop()
}

// A new playback request supersedes the preload armed for the old one at
// once: a transition the audio thread makes after the request moved on, but
// before the UI cleared the preload, is not credited to the new request.
// (#330 F2 review N2)
func TestGaplessSwapAfterANewerRequestIsNotReported(t *testing.T) {
	p := startedGaplessPlayer()
	p.SetPlaybackGeneration(1)
	old := newFailingDecoder(0.25, 100)
	old.failAt, old.failErr = 30, errSourceLost
	if err := p.playPipelineForGeneration(failingPipeline("/music/a.flac", old), 1); err != nil {
		t.Fatal(err)
	}
	if err := p.preloadPipeline(failingPipeline("/music/b.flac", newFailingDecoder(0.5, 100))); err != nil {
		t.Fatal(err)
	}

	p.SetPlaybackGeneration(2) // a manual selection; its start is still connecting
	pullGapless(p, 50)

	if p.GaplessAdvanced() {
		t.Fatal("GaplessAdvanced() = true for the old request's preload after a newer request")
	}
	if got := p.LastPlayed(); got != (FinishedTrack{}) {
		t.Fatalf("LastPlayed() = %+v, want nothing for the newer request", got)
	}
	p.suspended = true
	p.Stop()
}
