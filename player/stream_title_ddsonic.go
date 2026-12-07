package player

import "sync/atomic"

// ddsonic: a stream title belongs to the pipeline whose source reported it.
// A station being replaced keeps playing, and its ICY reader and now-playing
// poller keep reporting, until the next one is installed and the old one is
// closed; a title it reports then is not the next station's. Each pipeline
// therefore reports into its own slot, and StreamTitle shows only the slot of
// the pipeline that is playing. While a start is connecting no slot is shown,
// as before, and a start that does not happen shows the playing pipeline's
// title again.
//
// The shown slot is published as one StreamTitleEvidence value, so a reader
// gets the title together with the pipeline that reported it, never a title
// from one pipeline with the identity of another.

// StreamTitleEvidence is the shown stream title with where it came from. The
// player publishes it in one store and StreamTitleEvidence reads it in one
// load; its fields are never assembled from separate reads.
type StreamTitleEvidence struct {
	// Pipeline identifies the pipeline, or pending start, whose slot is
	// shown; 0 when none is. Every pipeline has its own, never reused.
	Pipeline uint64
	// Installed reports that Pipeline was installed to play. A pending
	// start, and a pipeline only preloaded, is not.
	Installed bool
	// Generation is the playback generation Pipeline was installed under
	// (SetPlaybackGeneration). 0 when it was installed outside any, as a
	// gapless swap is: the UI names that track's generation only afterwards.
	Generation uint64
	// Path is the path Pipeline was started for.
	Path string
	// Revision counts the changes of Pipeline's title; 0 before its first.
	Revision uint64
	// Title is Pipeline's latest title; "" when it has reported none.
	Title string
}

// streamTitleSlot holds the latest title one pipeline's source reported.
type streamTitleSlot struct {
	p    *Player
	id   uint64
	path string // the path its pipeline was asked for; set before it is shared

	// guarded by p.titleMu
	last       string
	rev        uint64
	installed  bool
	generation uint64
}

var streamTitleSlots atomic.Uint64 // the last slot id handed out

func (p *Player) newStreamTitleSlot() *streamTitleSlot {
	return &streamTitleSlot{p: p, id: streamTitleSlots.Add(1)}
}

// newStreamTitleSlotFor is a slot for the pipeline built for path, the path
// as asked for and not any address a source resolver turns it into.
func (p *Player) newStreamTitleSlotFor(path string) *streamTitleSlot {
	s := p.newStreamTitleSlot()
	s.path = path
	return s
}

// evidence is what s publishes when shown; p.titleMu is held.
func (s *streamTitleSlot) evidence() StreamTitleEvidence {
	if s == nil {
		return StreamTitleEvidence{}
	}
	return StreamTitleEvidence{
		Pipeline: s.id, Installed: s.installed, Generation: s.generation,
		Path: s.path, Revision: s.rev, Title: s.last,
	}
}

// publishStreamTitleLocked publishes the shown slot; p.titleMu is held.
func (p *Player) publishStreamTitleLocked() {
	p.streamTitle.Store(p.titleShown.evidence())
}

// set records title as the slot's latest, and shows it when the slot is the
// one shown. It is the ICY reader's callback and the poller's publisher.
func (s *streamTitleSlot) set(title string) {
	if s == nil {
		return
	}
	p := s.p
	p.titleMu.Lock()
	defer p.titleMu.Unlock()
	if title != s.last {
		s.rev++
	}
	s.last = title
	if p.titleShown == s {
		p.publishStreamTitleLocked()
	}
}

// installStreamTitle records that s's pipeline was installed under
// generation. It is called once, as the pipeline is installed.
func (p *Player) installStreamTitle(s *streamTitleSlot, generation uint64) {
	if s == nil {
		return
	}
	p.titleMu.Lock()
	defer p.titleMu.Unlock()
	s.installed, s.generation = true, generation
	if p.titleShown == s {
		p.publishStreamTitleLocked()
	}
}

// showStreamTitle makes s the slot StreamTitle reports and shows its latest
// title. A fresh slot, or nil, shows none.
func (p *Player) showStreamTitle(s *streamTitleSlot) {
	p.titleMu.Lock()
	defer p.titleMu.Unlock()
	p.titleShown = s
	p.publishStreamTitleLocked()
}

// releaseStreamTitle ends a start that showed pending while it connected. If
// pending is still shown, the start installed nothing, and the playing
// pipeline's title is shown again; otherwise a pipeline or a newer start has
// taken over and nothing changes.
func (p *Player) releaseStreamTitle(pending *streamTitleSlot) {
	p.mu.Lock()
	var current *streamTitleSlot
	if p.current != nil {
		current = p.current.title
	}
	p.mu.Unlock()
	p.titleMu.Lock()
	defer p.titleMu.Unlock()
	if p.titleShown != pending {
		return
	}
	p.titleShown = current
	p.publishStreamTitleLocked()
}

// StreamTitleEvidence returns the shown stream title with the pipeline that
// reported it, in one read.
func (p *Player) StreamTitleEvidence() StreamTitleEvidence {
	e, _ := p.streamTitle.Load().(StreamTitleEvidence)
	return e
}
