package player

// ddsonic: a stream title belongs to the pipeline whose source reported it.
// A station being replaced keeps playing, and its ICY reader and now-playing
// poller keep reporting, until the next one is installed and the old one is
// closed; a title it reports then is not the next station's. Each pipeline
// therefore reports into its own slot, and StreamTitle shows only the slot of
// the pipeline that is playing. While a start is connecting no slot is shown,
// as before, and a start that does not happen shows the playing pipeline's
// title again.

// streamTitleSlot holds the latest title one pipeline's source reported.
type streamTitleSlot struct {
	p    *Player
	last string // guarded by p.titleMu
}

func (p *Player) newStreamTitleSlot() *streamTitleSlot {
	return &streamTitleSlot{p: p}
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
	s.last = title
	if p.titleShown == s {
		p.streamTitle.Store(title)
	}
}

// showStreamTitle makes s the slot StreamTitle reports and shows its latest
// title. A fresh slot, or nil, shows none.
func (p *Player) showStreamTitle(s *streamTitleSlot) {
	p.titleMu.Lock()
	defer p.titleMu.Unlock()
	p.titleShown = s
	title := ""
	if s != nil {
		title = s.last
	}
	p.streamTitle.Store(title)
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
	title := ""
	if current != nil {
		title = current.last
	}
	p.streamTitle.Store(title)
}
