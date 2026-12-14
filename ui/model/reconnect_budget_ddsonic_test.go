package model

// ddsonic (#97): the reconnect budget for a station. A start that reports
// success but never produces audio (HTTP 200 with a finite body FFmpeg
// cannot decode, see player/zero_audio_start_ddsonic_test.go) must use up
// the bounded backoff of 1, 2, 4, 8 and 16 s and then stop, instead of
// reconnecting every second for as long as the station is selected. A
// station that does produce audio earns a fresh budget, so a long-lived
// stream still reconnects promptly after each drop.
//
// Time is simulated: every tick carries its own clock, timers are replaced
// by commands that return nothing, and other commands run synchronously.

import (
	"errors"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/ui"
)

// stationEngine is a playback engine whose every start succeeds. With
// silent set, the start then fails with no audio, as a decoder error or as
// a clean end; otherwise it plays until the test drops it.
type stationEngine struct {
	playbackFakeEngine
	silent  bool
	cleanly bool // a silent start ends cleanly instead of with an error
	starts  []time.Time
	clock   *time.Time
}

func (f *stationEngine) PlayAtForGeneration(path string, dur, offset time.Duration, generation uint64) error {
	if f.playGeneration != generation {
		return nil
	}
	f.starts = append(f.starts, *f.clock)
	f.position, f.streamErr, f.drained = 0, nil, false
	if f.silent {
		if f.cleanly {
			f.drained = true
		} else {
			f.streamErr = errors.New("ffmpeg decode: exit status 1")
		}
	}
	return f.PlayAt(path, dur, offset)
}

// stationRun drives a model playing one station on a simulated clock.
type stationRun struct {
	t      *testing.T
	m      Model
	engine *stationEngine
	now    time.Time
}

func newStationRun(t *testing.T) *stationRun {
	t.Helper()
	prev := teaTick
	t.Cleanup(func() { teaTick = prev })
	teaTick = func(time.Duration, func(time.Time) tea.Msg) tea.Cmd {
		return func() tea.Msg { return nil } // the test supplies its own ticks
	}
	r := &stationRun{t: t, now: time.Unix(1_800_000_000, 0)}
	r.engine = &stationEngine{clock: &r.now}
	p := playlist.New()
	p.Replace([]playlist.Track{{Title: "Synthetic Station", Path: "http://127.0.0.1:9/station", Stream: true, Realtime: true}})
	p.SetIndex(0)
	r.m = Model{player: r.engine, playlist: p, vis: ui.NewVisualizer(44100)}
	r.m.SetVisualizer("none")
	return r
}

// play is the listener choosing the station.
func (r *stationRun) play() {
	r.t.Helper()
	track, _ := r.m.playlist.Current()
	r.run(r.m.playTrack(track))
}

// run executes cmd and feeds its stream results back.
func (r *stationRun) run(cmd tea.Cmd) {
	r.t.Helper()
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			r.run(c)
		}
	case streamPlayedMsg:
		updated, next := r.m.Update(msg)
		r.m = updated.(Model)
		r.run(next)
	}
}

// advance ticks the model every 100 ms of simulated time for d.
func (r *stationRun) advance(d time.Duration) {
	r.t.Helper()
	end := r.now.Add(d)
	for r.now.Before(end) {
		r.now = r.now.Add(100 * time.Millisecond)
		updated, cmd := r.m.Update(tickMsg(r.now))
		r.m = updated.(Model)
		r.run(cmd)
	}
}

func (r *stationRun) startsSince(from time.Time) int {
	n := 0
	for _, s := range r.engine.starts {
		if !s.Before(from) {
			n++
		}
	}
	return n
}

// The RC1 observation: about one start a second for as long as the station
// stays selected. The budget allows the start and reconnects after 1, 2, 4
// and 8 s within the first 20 s, and then a bounded number more. A decoder
// error gives up when the fifth reconnect is due and shows the error (the
// existing branch in update.go that ends the retries); a clean end has its
// fifth reconnect, after 16 s, and then none.
func TestSilentStationReconnectsWithinItsBudget(t *testing.T) {
	for _, tc := range []struct {
		name    string
		cleanly bool
		starts  int
	}{
		{"decoder error", false, 5},
		{"clean end", true, 6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newStationRun(t)
			r.engine.silent, r.engine.cleanly = true, tc.cleanly
			begin := r.now
			r.play()
			r.advance(20 * time.Second)
			if n := r.startsSince(begin); n != 5 {
				t.Fatalf("%d starts in 20 s, want 5 (the start and reconnects after 1, 2, 4 and 8 s)", n)
			}
			r.advance(10 * time.Minute)
			if n := r.startsSince(begin); n != tc.starts {
				t.Fatalf("%d starts in 10 min, want %d, then none", n, tc.starts)
			}
			if !r.m.reconnect.at.IsZero() {
				t.Fatalf("a reconnect is still scheduled at %v after the budget ran out", r.m.reconnect.at)
			}
			if !tc.cleanly && r.m.err == nil {
				t.Fatal("no error shown after the decoder error ended the retries")
			}

			// Choosing the station again is a new play with a new budget.
			again := r.now
			r.play()
			r.advance(2 * time.Second)
			if n := r.startsSince(again); n != 2 {
				t.Fatalf("%d starts in 2 s after choosing the station again, want the start and one reconnect", n)
			}
		})
	}
}

// Recovery control: a station that fails once and then plays is back after
// one reconnect, and keeps playing.
func TestTransientFailureRecoversAndKeepsPlaying(t *testing.T) {
	r := newStationRun(t)
	r.engine.silent = true
	begin := r.now
	r.play()
	r.engine.silent = false // the next start plays
	r.advance(2 * time.Second)
	r.engine.position = time.Second // audio is coming out
	r.advance(time.Minute)

	if n := r.startsSince(begin); n != 2 {
		t.Fatalf("%d starts, want the start and one reconnect", n)
	}
	if r.m.err != nil || !r.m.reconnect.at.IsZero() {
		t.Fatalf("err = %v, reconnect at %v; want the recovered station playing", r.m.err, r.m.reconnect.at)
	}
}

// A long-lived station that drops after it has played reconnects after a
// second every time: audio renews the budget, however many drops there are.
func TestPlayingStationReconnectsPromptlyAfterEveryDrop(t *testing.T) {
	r := newStationRun(t)
	r.play()
	for drop := range 8 {
		r.advance(time.Second)
		r.engine.position += 30 * time.Minute // it played for a while
		r.advance(time.Second)
		r.engine.streamErr = errors.New("connection reset by peer")
		at := r.now
		r.advance(1500 * time.Millisecond)
		if n := r.startsSince(at); n != 1 {
			t.Fatalf("drop %d: %d starts within 1.5 s, want one prompt reconnect", drop+1, n)
		}
	}
}
