package player

// ddsonic: a source whose track takes a while to open, because it is
// downloaded first, as an ambient recording is on its first play (#47). Its
// factory opens the track under the context of a load, which ends when the
// track is no longer wanted, so the download stops. It is never preloaded,
// so it downloads only when it plays. Once open, it plays as what a
// StreamerFactory opened does.
//
// A load is a play request still opening. The player keeps the pending
// ones under lifecycleMu, the lock that Stop, SetPlaybackGeneration and the
// install of a pipeline already hold, and discards them when they become
// unwanted: Stop discards them all, and so does a newer playback request.
// Four things keep this exact:
//
//   - A load registers only if it is still wanted at that moment
//     (beginLoad): a request with a generation is wanted while that
//     generation is current and no Stop has come since it was declared. A
//     Stop that came before the request's goroutine got to run is therefore
//     not missed.
//   - A load is pending until its pipeline is installed. Installing takes it
//     out of the pending ones in the same step (claimLoadLocked), and refuses
//     a pipeline whose load was discarded after it opened, so what is
//     playing is never discarded as a load, and a discarded load never plays.
//   - A load that did not become a pipeline is ended when its request
//     returns (endLoad); an installed one, when its pipeline is closed.
//   - A context ends for two reasons, and they are told apart: the load was
//     discarded, or it is over. Only the first makes a load unwanted; a load
//     that failed keeps its own error.

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/gopxl/beep/v2"
)

// LoadingStreamerFactory is a StreamerFactory that may take a while: it
// opens uri under ctx, which ends when the track is no longer wanted. What
// it returns must not depend on ctx, which ends at the latest when the
// track stops.
//
// Such a track opens only to be played, never to be preloaded: what may take
// a while is a download, and a preload is speculative, made for a track
// that may never play. A preload of it fails at once with
// errOpensOnlyToPlay, before anything is requested; the queue then reaches
// it as a track whose preload failed, by an ordinary play, which opens it.
type LoadingStreamerFactory func(ctx context.Context, uri string) (beep.StreamSeekCloser, beep.Format, time.Duration, error)

// RegisterLoadingStreamerFactory registers f for paths that start with
// scheme.
func (p *Player) RegisterLoadingStreamerFactory(scheme string, f LoadingStreamerFactory) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.loadingFactories == nil {
		p.loadingFactories = make(map[string]LoadingStreamerFactory)
	}
	p.loadingFactories[scheme] = f
}

// errOpensOnlyToPlay is what a preload of a LoadingStreamerFactory path
// returns.
var errOpensOnlyToPlay = errors.New("not preloaded: it opens only when it plays")

func (p *Player) matchLoadingFactory(path string) LoadingStreamerFactory {
	p.mu.Lock()
	defer p.mu.Unlock()
	for scheme, f := range p.loadingFactories {
		if strings.HasPrefix(path, scheme) {
			return f
		}
	}
	return nil
}

// buildPreloadPipeline is buildPipeline for a preload. A path a
// LoadingStreamerFactory opens is refused (errOpensOnlyToPlay) before
// anything is requested.
func (p *Player) buildPreloadPipeline(path string) (*trackPipeline, error) {
	if p.matchLoadingFactory(path) != nil {
		return nil, errOpensOnlyToPlay
	}
	return p.buildPipeline(path)
}

// buildPlayPipeline is buildPipeline for a play. A path a
// LoadingStreamerFactory opens gets a load, which the pipeline carries until
// it is installed; the caller ends the load (endLoad) when it returns. A load
// discarded meanwhile gives no pipeline, and the error loadResult decides:
// nil for a request with a generation. Any other path builds as before, with
// no load.
func (p *Player) buildPlayPipeline(path string, generation uint64, requireCurrent bool) (*trackPipeline, *trackLoad, error) {
	f := p.matchLoadingFactory(path)
	if f == nil {
		tp, err := p.buildPipeline(path)
		return tp, nil, err
	}
	load := p.beginLoad(generation, requireCurrent)
	if load.unwanted() {
		return nil, load, loadResult(load, requireCurrent, nil)
	}
	decoder, format, dur, err := f(load.ctx, path)
	if err != nil {
		return nil, load, loadResult(load, requireCurrent, err)
	}
	tp := p.customPipeline(decoder, format, dur)
	tp.load = load
	tp.title = p.newStreamTitleSlotFor(path) // it reports none (stream_title_ddsonic.go)
	return tp, load, nil
}

// errLoadUnwanted is the cause a load's context ends with when it was
// discarded because nobody wants its track any more, and what a request
// without a generation then returns.
var errLoadUnwanted = errors.New("the track stopped loading: it is no longer wanted")

// errLoadOver is the cause a load's context ends with when the load is
// finished with, whether it failed or its pipeline was closed.
var errLoadOver = errors.New("the load is over")

// trackLoad is one play of a LoadingStreamerFactory path being opened.
type trackLoad struct {
	// ctx ends when the load is discarded, and at the latest when the
	// pipeline it became is closed. The factory runs on it.
	ctx         context.Context
	cancelCause context.CancelCauseFunc
}

// discard ends the load because its track is no longer wanted.
func (l *trackLoad) discard() { l.cancelCause(errLoadUnwanted) }

// end ends the load's context because the load is over. A load that was
// discarded stays discarded: the first cause is the one that counts.
func (l *trackLoad) end() { l.cancelCause(errLoadOver) }

// unwanted reports whether the load was discarded. A nil load, which the
// pipelines of other sources have, never is; neither is one that only ended.
func (l *trackLoad) unwanted() bool {
	return l != nil && errors.Is(context.Cause(l.ctx), errLoadUnwanted)
}

// trackLoads is a player's pending loads, and what is needed to tell whether
// a load about to register is still wanted. lifecycleMu guards it.
type trackLoads struct {
	pending map[*trackLoad]struct{}
	// stops counts the player's Stops. playStops is its value when the
	// current playback generation was declared: a load of that generation
	// is wanted only while the two are equal.
	stops, playStops uint64
}

// beginLoad starts a load. With requireCurrent, it is discarded before it
// begins unless its generation is still the player's and no Stop has come
// since that generation was declared: its request was superseded or stopped
// before its goroutine got here. A request without a generation is made by
// the call itself and is always wanted.
func (p *Player) beginLoad(generation uint64, requireCurrent bool) *trackLoad {
	ctx, cancel := context.WithCancelCause(context.Background())
	l := &trackLoad{ctx: ctx, cancelCause: cancel}
	p.lifecycleMu.Lock()
	defer p.lifecycleMu.Unlock()
	if requireCurrent && (generation != p.playGen.Load() || p.loads.stops != p.loads.playStops) {
		l.discard()
		return l
	}
	if p.loads.pending == nil {
		p.loads.pending = make(map[*trackLoad]struct{})
	}
	p.loads.pending[l] = struct{}{}
	return l
}

// endLoad takes a load that did not become a pipeline out of the pending
// ones and ends its context. A load that was installed has left the pending
// ones already and is not ended here: its pipeline ends it when it is
// closed. A nil load, of another source, has nothing to end.
func (p *Player) endLoad(l *trackLoad) {
	if l == nil {
		return
	}
	p.lifecycleMu.Lock()
	_, pending := p.loads.pending[l]
	delete(p.loads.pending, l)
	p.lifecycleMu.Unlock()
	if pending {
		l.end()
	}
}

// discardLoadsLocked discards every pending load. It only ends their
// contexts: it does not wait for anything. The caller holds lifecycleMu.
func (p *Player) discardLoadsLocked() {
	for l := range p.loads.pending {
		l.discard()
	}
	clear(p.loads.pending)
}

// declarePlaybackLocked is for SetPlaybackGeneration: the loads of the
// requests before the new one are discarded, and the new generation is
// wanted until the next Stop. The caller holds lifecycleMu.
func (p *Player) declarePlaybackLocked() {
	p.loads.playStops = p.loads.stops
	p.discardLoadsLocked()
}

// stopLoadsLocked is for Stop: every pending load is discarded, and so is
// every load of a request made before this that has yet to register. The
// caller holds lifecycleMu.
func (p *Player) stopLoadsLocked() {
	p.loads.stops++
	p.discardLoadsLocked()
}

// claimLoadLocked makes tp's load the pipeline's own, or reports false when
// the load was discarded and tp must not be installed (the caller closes
// it). The caller holds lifecycleMu, under which it installs tp. A claimed
// load has left the pending ones in the same step, so nothing discards it as
// a load any more: from here it is stopped as what is playing. A pipeline of
// another source has no load and is always claimed.
func (p *Player) claimLoadLocked(tp *trackPipeline) bool {
	if tp.load == nil {
		return true
	}
	if tp.load.unwanted() {
		return false
	}
	delete(p.loads.pending, tp.load)
	return true
}

// loadResult is what a load that did not become a pipeline returns, decided
// before the load is ended. A discarded request with a generation returns
// nil, as it does when its pipeline is refused at the install: the caller's
// own generation check drops its result. A discarded request without a
// generation returns errLoadUnwanted, and a load that failed the reason it
// failed.
func loadResult(l *trackLoad, requireCurrent bool, why error) error {
	switch {
	case !l.unwanted():
		return why
	case requireCurrent:
		return nil
	default:
		return errLoadUnwanted
	}
}
