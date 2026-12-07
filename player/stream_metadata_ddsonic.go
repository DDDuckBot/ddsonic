package player

import (
	"context"
	"time"
)

// ddsonic: the now-playing poller (NTS, FIP) belongs to the pipeline that is
// p.current. It is started, replaced and cancelled in the same p.mu section
// that changes p.current: by an install, a gapless swap and Stop. A start
// that installed and was then superseded or stopped therefore never starts
// its poller afterwards, and never cancels its successor's. A poller that is
// cancelled discards what it fetches, and its slot is no longer shown.

// streamMetadataFeed is a resolved now-playing feed, not yet polled.
type streamMetadataFeed struct {
	fetch    func(ctx context.Context) (string, error)
	interval time.Duration
}

// resolveStreamMetadata returns the feed of the stream at streamURL, or nil
// when it has none: no resolver is registered, streamURL is not a URL, or
// the resolver does not recognize it (ICY streams and local files). The
// caller does not hold p.mu; the resolver runs without any player lock held
// other than the caller's lifecycleMu.
func (p *Player) resolveStreamMetadata(streamURL string) *streamMetadataFeed {
	p.mu.Lock()
	resolver := p.streamMetaResolver
	p.mu.Unlock()
	if resolver == nil || streamURL == "" || !isURL(streamURL) {
		return nil
	}
	fetch, interval, ok := resolver(streamURL)
	if !ok || fetch == nil {
		return nil
	}
	if interval <= 0 {
		interval = 15 * time.Second
	}
	return &streamMetadataFeed{fetch: fetch, interval: interval}
}

// replaceStreamMetadataLocked cancels the poller of the pipeline leaving
// p.current and, for a feed, starts polling it into title, the slot of the
// pipeline becoming p.current. The caller holds p.mu and changes p.current in
// the same section. Neither step blocks: the cancel only signals the old
// poller, and the new one runs in its own goroutine.
func (p *Player) replaceStreamMetadataLocked(feed *streamMetadataFeed, title *streamTitleSlot) {
	if p.metaCancel != nil {
		p.metaCancel()
		p.metaCancel = nil
	}
	if feed == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.metaCancel = cancel
	go pollStreamMetadata(ctx, feed.fetch, feed.interval, title)
}
