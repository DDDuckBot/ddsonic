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
	// Artwork is the image the station named for Title in the same report,
	// unretrieved and unverified; zero when it named none. It changes only
	// with a new Revision, and a report without artwork clears it.
	Artwork BroadcasterArtwork
	// Album is the album the station named for Title in the same report (a
	// chained Ogg stream's ALBUM comment); "" when it named none. Like
	// Artwork, it changes only with a new Revision.
	Album string
}

// streamReport is one report of a stream's metadata: an ICY block, a chained
// Ogg stream's comments, or a now-playing poll. Title is the displayed title;
// the other fields are what the same report named for it, or zero.
type streamReport struct {
	Title   string
	Artwork BroadcasterArtwork // ICY envelope only
	Album   string             // chained Ogg ALBUM only
}

// streamTitleSlot holds the latest title one pipeline's source reported.
type streamTitleSlot struct {
	p    *Player
	id   uint64
	path string // the path its pipeline was asked for; set before it is shared

	// guarded by p.titleMu
	last       string
	art        BroadcasterArtwork
	album      string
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
		Path: s.path, Revision: s.rev, Title: s.last, Artwork: s.art, Album: s.album,
	}
}

// publishStreamTitleLocked publishes the shown slot; p.titleMu is held.
func (p *Player) publishStreamTitleLocked() {
	p.streamTitle.Store(p.titleShown.evidence())
}

// set records title as the slot's latest, and shows it when the slot is the
// one shown. It is the poller's publisher, which names nothing else, so it
// clears any artwork and album.
func (s *streamTitleSlot) set(title string) {
	s.setReport(streamReport{Title: title})
}

// setReport records one report, all its fields together; it is the ICY
// reader's and the chained Ogg streamer's callback. A change of any field is
// a new revision.
func (s *streamTitleSlot) setReport(m streamReport) {
	if s == nil {
		return
	}
	p := s.p
	p.titleMu.Lock()
	defer p.titleMu.Unlock()
	if m.Title != s.last || m.Artwork != s.art || m.Album != s.album {
		s.rev++
	}
	s.last, s.art, s.album = m.Title, m.Artwork, m.Album
	if p.titleShown == s {
		p.publishStreamTitleLocked()
	}
}

// commitStreamTitleLocked records that s's pipeline was installed under
// generation and shows it. The caller holds p.mu and has just made s's
// pipeline p.current, so the shown slot changes together with p.current:
// a superseding install or a gapless swap that takes p.current afterwards
// also shows its own slot afterwards, and nothing shows a replaced pipeline
// once its successor is installed. Lock order: lifecycleMu, speaker, p.mu,
// p.titleMu; titleMu is taken last and nothing is locked under it.
func (p *Player) commitStreamTitleLocked(s *streamTitleSlot, generation uint64) {
	p.titleMu.Lock()
	defer p.titleMu.Unlock()
	if s != nil {
		s.installed, s.generation = true, generation
	}
	p.titleShown = s
	p.publishStreamTitleLocked()
}

// testHookAfterInstall, when set by a test, runs as an install returns,
// after it has released its locks. Nothing about the title may happen there.
var testHookAfterInstall func(*trackPipeline)

// showStreamTitle makes s the slot StreamTitle reports and shows its latest
// title. A fresh slot, or nil, shows none. Only a pending start shows a slot
// this way; an installed pipeline's is shown by commitStreamTitleLocked.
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
	p.mu.Lock() // held across, so p.current cannot change before its slot is shown
	defer p.mu.Unlock()
	p.titleMu.Lock()
	defer p.titleMu.Unlock()
	if p.titleShown != pending {
		return
	}
	p.titleShown = nil
	if p.current != nil {
		p.titleShown = p.current.title
	}
	p.publishStreamTitleLocked()
}

// StreamTitleEvidence returns the shown stream title with the pipeline that
// reported it, in one read.
func (p *Player) StreamTitleEvidence() StreamTitleEvidence {
	e, _ := p.streamTitle.Load().(StreamTitleEvidence)
	return e
}
