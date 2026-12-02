package player

// ddsonic: the play-only load of a LoadingStreamerFactory path
// (loading_factory_ddsonic.go), at the moments the ambient tests do not
// reach through a download: a Stop or newer request before the load begins,
// a load discarded after it opened and before it is installed, and the end
// of the load's context once it is over.

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gopxl/beep/v2"
	"github.com/gopxl/beep/v2/wav"
)

// loadingPlayer is a model player with a LoadingStreamerFactory for
// "loadtest:" that counts its calls, keeps the context of the last one, runs
// during before it opens, and opens a short fixture, or fails with failWith.
type loadingPlayer struct {
	*Player
	calls    atomic.Int32
	ctx      atomic.Pointer[context.Context]
	during   func()
	failWith error
}

const loadingPath = "loadtest:a"

func newLoadingPlayer(t *testing.T) *loadingPlayer {
	t.Helper()
	p, _ := newModelPlayer(t, r12BufferMs, 2, 0, false)
	lp := &loadingPlayer{Player: p}
	fixture := writeFixture(t, "a.wav", 1, 3)
	p.RegisterLoadingStreamerFactory("loadtest:", func(ctx context.Context, uri string) (beep.StreamSeekCloser, beep.Format, time.Duration, error) {
		lp.calls.Add(1)
		lp.ctx.Store(&ctx)
		if lp.during != nil {
			lp.during()
		}
		if lp.failWith != nil {
			return nil, beep.Format{}, 0, lp.failWith
		}
		f, err := os.Open(fixture)
		if err != nil {
			return nil, beep.Format{}, 0, err
		}
		s, format, err := wav.Decode(f)
		return s, format, 0, err
	})
	return lp
}

// lastCtx is the context the factory last opened under.
func (lp *loadingPlayer) lastCtx(t *testing.T) context.Context {
	t.Helper()
	c := lp.ctx.Load()
	if c == nil {
		t.Fatal("the factory was not called")
	}
	return *c
}

// A request made and then stopped, or superseded, before its goroutine gets
// to run opens nothing; a request declared afterwards opens as usual.
func TestALoadWhoseRequestWasEndedBeforeItBeganOpensNothing(t *testing.T) {
	for name, end := range map[string]func(p *Player){
		"Stop":          func(p *Player) { p.Stop() },
		"newer request": func(p *Player) { p.SetPlaybackGeneration(2) },
	} {
		t.Run(name, func(t *testing.T) {
			lp := newLoadingPlayer(t)
			lp.SetPlaybackGeneration(1) // the UI asks for the track ...
			end(lp.Player)              // ... and that request ends before it runs
			if err := lp.PlayAtForGeneration(loadingPath, 0, 0, 1); err != nil {
				t.Errorf("the ended request returned %v, want nil", err)
			}
			if n := lp.calls.Load(); n != 0 || lp.IsPlaying() {
				t.Fatalf("%d opens, playing %v; want none", n, lp.IsPlaying())
			}

			lp.SetPlaybackGeneration(3)
			if err := lp.PlayAtForGeneration(loadingPath, 0, 0, 3); err != nil {
				t.Fatal(err)
			}
			if n := lp.calls.Load(); n != 1 || !lp.IsPlaying() {
				t.Errorf("%d opens, playing %v; want 1, playing", n, lp.IsPlaying())
			}
			lp.Stop()
		})
	}
}

// A load that opened at the very moment it was discarded is not installed:
// nothing plays, and its context has ended as discarded.
func TestALoadDiscardedAfterItOpenedIsNotInstalled(t *testing.T) {
	for name, end := range map[string]func(p *Player){
		"Stop":          func(p *Player) { p.Stop() },
		"newer request": func(p *Player) { p.SetPlaybackGeneration(2) },
	} {
		t.Run(name, func(t *testing.T) {
			lp := newLoadingPlayer(t)
			lp.during = func() { end(lp.Player) } // after the load began, before it is installed
			lp.SetPlaybackGeneration(1)
			if err := lp.PlayAtForGeneration(loadingPath, 0, 0, 1); err != nil {
				t.Errorf("the discarded request returned %v, want nil", err)
			}
			lp.mu.Lock()
			current := lp.current
			lp.mu.Unlock()
			if current != nil || lp.IsPlaying() {
				t.Error("a discarded load became the playing track")
			}
			if cause := context.Cause(lp.lastCtx(t)); !errors.Is(cause, errLoadUnwanted) {
				t.Errorf("the load's context ended with %v, want %v", cause, errLoadUnwanted)
			}
			if n := len(lp.loads.pending); n != 0 {
				t.Errorf("%d loads still pending", n)
			}
		})
	}
}

// A played track's load lasts as long as the track: a newer request does
// not discard what already plays, and Stop, which closes it, ends it.
func TestAnInstalledLoadEndsWithItsTrack(t *testing.T) {
	lp := newLoadingPlayer(t)
	lp.SetPlaybackGeneration(1)
	if err := lp.PlayAtForGeneration(loadingPath, 0, 0, 1); err != nil {
		t.Fatal(err)
	}
	ctx := lp.lastCtx(t)
	lp.SetPlaybackGeneration(2)
	if err := ctx.Err(); err != nil || !lp.IsPlaying() {
		t.Fatalf("playing %v, context %v; want playing with its load", lp.IsPlaying(), err)
	}
	lp.Stop()
	if cause := context.Cause(ctx); !errors.Is(cause, errLoadOver) {
		t.Errorf("after Stop the load's context ended with %v, want %v", cause, errLoadOver)
	}
	if n := len(lp.loads.pending); n != 0 {
		t.Errorf("%d loads still pending", n)
	}
}

// A load that fails reports its own reason, with or without a generation,
// and its context then ends as over, not as discarded.
func TestALoadThatFailsReportsItsReason(t *testing.T) {
	reason := errors.New("the server answered 404 Not Found")
	for name, play := range map[string]func(p *Player) error{
		"PlayAt": func(p *Player) error { return p.PlayAt(loadingPath, 0, 0) },
		"PlayAtForGeneration": func(p *Player) error {
			p.SetPlaybackGeneration(1)
			return p.PlayAtForGeneration(loadingPath, 0, 0, 1)
		},
	} {
		t.Run(name, func(t *testing.T) {
			lp := newLoadingPlayer(t)
			lp.failWith = reason
			err := play(lp.Player)
			if !errors.Is(err, reason) || strings.Contains(err.Error(), errLoadUnwanted.Error()) {
				t.Errorf("returned %v, want %v", err, reason)
			}
			if cause := context.Cause(lp.lastCtx(t)); !errors.Is(cause, errLoadOver) {
				t.Errorf("the load's context ended with %v, want %v", cause, errLoadOver)
			}
			if lp.IsPlaying() || len(lp.loads.pending) != 0 {
				t.Errorf("playing %v, %d loads pending; want neither", lp.IsPlaying(), len(lp.loads.pending))
			}
		})
	}
}
