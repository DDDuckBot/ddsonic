package main

// ddsonic (#56): the running player that command-line tests talk to over the
// control socket is the TUI's own model, as main.go wires it, behind a
// loopback socket in the test's synthetic config directory. The headless
// daemon that once stood in for it was retired to Git history.

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/ipc"
	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/theme"
	"github.com/bjarneo/cliamp/ui/model"
)

// tuiTestEngine is an idle player that records what the model asks of it:
// the tracks it is told to play and its equalizer. The model reaches it only
// under tuiPlayer's lock.
type tuiTestEngine struct {
	idleEngine
	playing bool
	played  []string
	eq      [10]float64
}

func (e *tuiTestEngine) Play(path string, d time.Duration) error { return e.PlayAt(path, d, 0) }
func (e *tuiTestEngine) PlayAt(path string, _ time.Duration, _ time.Duration) error {
	e.playing = true
	e.played = append(e.played, path)
	return nil
}
func (e *tuiTestEngine) Stop()                      { e.playing = false }
func (*tuiTestEngine) SetPlaybackGeneration(uint64) {}
func (e *tuiTestEngine) IsPlaying() bool            { return e.playing }
func (e *tuiTestEngine) EQBands() [10]float64       { return e.eq }
func (e *tuiTestEngine) SetEQBand(band int, value float64) {
	if band >= 0 && band < len(e.eq) {
		e.eq[band] = value
	}
}

// tuiPlayer is the model serving the socket at ipc.DefaultSocketPath. Each
// operation reaches the model the way the running player's dispatcher sends
// it, through main.go's newTUIV2Dispatcher, one at a time; dispatched
// counts the requests that reached the runtime.
type tuiPlayer struct {
	dispatched atomic.Int32
	engine     *tuiTestEngine
	playlist   *playlist.Playlist
	saves      *themeSaves
	mu         sync.Mutex
	m          model.Model
}

// startTUIPlayer serves a model playing through engine at the socket of the
// config directory the test has already set.
func startTUIPlayer(t *testing.T, engine *tuiTestEngine) *tuiPlayer {
	t.Helper()
	p := &tuiPlayer{engine: engine, playlist: playlist.New(), saves: &themeSaves{}}
	p.m = model.New(engine, p.playlist, nil, "", nil, theme.LoadAll(), p.saves)

	srv, err := ipc.NewServer(ipc.DefaultSocketPath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	dispatcher := newTUIV2Dispatcher(func(msg tea.Msg) {
		p.do(func(m *model.Model) {
			updated, _ := m.Update(msg)
			*m = updated.(model.Model)
		})
	}, srv.JobStore())
	srv.SetV2Dispatcher(ipc.V2DispatcherFunc(func(ctx context.Context, req ipc.V2Request) (ipc.V2Result, *ipc.V2Error) {
		p.dispatched.Add(1)
		return dispatcher.DispatchV2(ctx, req)
	}))
	srv.SetOperationRegistry(ddsonicOperations())
	return p
}

// do runs f on the model, its engine and playlist, under the player's lock.
func (p *tuiPlayer) do(f func(m *model.Model)) {
	p.mu.Lock()
	defer p.mu.Unlock()
	f(&p.m)
}
