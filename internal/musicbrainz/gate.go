package musicbrainz

import (
	"context"
	"sync"
	"time"
)

// Gate spaces requests to one service so that, however many goroutines or
// Clients share it, requests start at least interval apart. It is the
// package's rate coordination point.
type Gate struct {
	mu       sync.Mutex
	interval time.Duration
	next     time.Time // earliest start of the next request
}

// NewGate returns a Gate that admits one request per interval.
func NewGate(interval time.Duration) *Gate { return &Gate{interval: interval} }

// Wait reserves the next slot and blocks until it arrives or ctx ends. A
// cancelled wait still uses its slot, which errs on the side of fewer requests.
func (g *Gate) Wait(ctx context.Context) error {
	g.mu.Lock()
	now := time.Now()
	start := g.next
	if start.Before(now) {
		start = now
	}
	g.next = start.Add(g.interval)
	g.mu.Unlock()

	d := time.Until(start)
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Defer holds every later request back until at least now+d, as the service
// asks with a 503 or 429 and Retry-After.
func (g *Gate) Defer(now time.Time, d time.Duration) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if until := now.Add(d); until.After(g.next) {
		g.next = until
	}
}
