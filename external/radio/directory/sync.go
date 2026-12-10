package directory

import (
	"context"
	"errors"
	"sync"
	"time"
)

// Schedule. The period between checks is the caller's (a week by
// default, config.DefaultRadioDirectoryRefresh). A failed refresh is
// retried after MinBackoff, doubling with each further failure up to
// MaxBackoff; the count is kept in the database, so restarting does not
// retry sooner.
const (
	MinBackoff = 15 * time.Minute
	MaxBackoff = 24 * time.Hour
	// DefaultStartupDelay keeps a refresh off the first moments after start.
	DefaultStartupDelay = time.Minute
	// maxJitter caps the per-install offset (Jitter).
	maxJitter = 24 * time.Hour
)

// Backoff is how long to wait after the given number of consecutive
// failures: MinBackoff after the first, doubling up to MaxBackoff.
func Backoff(failures int) time.Duration {
	d := MinBackoff
	for i := 1; i < failures && d < MaxBackoff; i++ {
		d *= 2
	}
	return min(d, MaxBackoff)
}

// Jitter is this install's stable offset added to each period: under a
// tenth of the period, and at most a day, chosen by seed (Status.Seed), so
// installs that checked at the same moment do not all check again together.
func Jitter(seed int64, period time.Duration) time.Duration {
	span := int64(min(period/10, maxJitter) / time.Second)
	if span <= 0 || seed <= 0 {
		return 0
	}
	return time.Duration(seed%span) * time.Second // whole seconds, as stored times are milliseconds
}

// NextAttempt is when the automatic schedule next refreshes, for a period
// greater than zero: the zero time (now) before the first import; else a
// period and the install's jitter after the last check, whether it
// confirmed the directory or held a contraction (Status.HeldAt). A failure defers it
// to its backoff after the failure, and the server's Retry-After further
// still.
func NextAttempt(st Status, period time.Duration) time.Time {
	var due time.Time
	if st.Generation > 0 {
		due = later(st.CheckedAt, st.HeldAt).Add(period + Jitter(st.Seed, period))
	}
	if st.Failures > 0 {
		due = later(due, st.FailedAt.Add(Backoff(st.Failures)))
	}
	return later(due, st.RetryAt)
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// RetryLaterError is a requested refresh not sent because the server asked,
// with Retry-After, not to be contacted before At.
type RetryLaterError struct{ At time.Time }

func (e *RetryLaterError) Error() string {
	return "radio directory: the server asked not to be contacted before " + e.At.Local().Format(time.DateTime)
}

// SyncEvent reports a refresh to the Syncer's Notify: Started when a refresh
// begins, then one with Started false and its error when it ends. A refresh
// cancelled by Close reports no end.
type SyncEvent struct {
	Started bool
	Err     error
}

// Timer is a pending call armed by SyncerOptions.AfterFunc.
type Timer interface{ Stop() bool }

// SyncerOptions configure a Syncer. Zero fields take defaults.
type SyncerOptions struct {
	Fetcher *Fetcher
	// TempDir receives downloads; it should be on the database's
	// filesystem.
	TempDir string
	// Period is the time between automatic checks; 0 turns automatic
	// refreshing off, leaving Request. SetPeriod changes it later.
	Period time.Duration
	// StartupDelay is the least time from Start to its first refresh;
	// DefaultStartupDelay when 0.
	StartupDelay time.Duration
	Now          func() time.Time
	AfterFunc    func(time.Duration, func()) Timer
	// Notify receives SyncEvents on the refreshing goroutine; it must not
	// block.
	Notify func(SyncEvent)
}

// Syncer keeps a Store current in the background, one refresh at a time:
// automatically on its schedule (NextAttempt), and when asked (Request).
// The schedule is computed from the Store's Status each time, so it
// survives restarts.
type Syncer struct {
	store  *Store
	opts   SyncerOptions
	ctx    context.Context
	cancel context.CancelFunc

	mu      sync.Mutex
	wg      sync.WaitGroup
	running bool
	// ended is set once the running refresh's end is being reported; a
	// Request then is owed one run (owed), after it.
	ended  bool
	owed   bool
	closed bool
	timer  Timer
	// period is the schedule's period: opts.Period, then SetPeriod's.
	// Guarded by mu.
	period time.Duration
}

// NewSyncer returns a Syncer for s. Nothing runs until Start or Request.
func NewSyncer(s *Store, o SyncerOptions) *Syncer {
	if o.Fetcher == nil {
		o.Fetcher = &Fetcher{}
	}
	if o.StartupDelay <= 0 {
		o.StartupDelay = DefaultStartupDelay
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.AfterFunc == nil {
		o.AfterFunc = func(d time.Duration, f func()) Timer { return time.AfterFunc(d, f) }
	}
	if o.Notify == nil {
		o.Notify = func(SyncEvent) {}
	}
	y := &Syncer{store: s, opts: o, period: o.Period}
	y.ctx, y.cancel = context.WithCancel(context.Background())
	return y
}

// Start schedules the automatic refresh, no sooner than StartupDelay from
// now. It does not block.
func (y *Syncer) Start() {
	y.mu.Lock()
	defer y.mu.Unlock()
	if y.closed {
		return
	}
	y.wg.Add(1)
	go func() {
		defer y.wg.Done()
		y.schedule(y.opts.StartupDelay)
	}()
}

// Request refreshes now, as "r" asks: a refresh already running serves it,
// unless its end has been reported, when one more refresh follows it
// (requests then share that one). The backoff after a failure does not
// delay it, but the server's Retry-After does (the refresh ends at once
// with a RetryLaterError). It does not block.
func (y *Syncer) Request() { y.trigger(true) }

// SetPeriod changes the automatic schedule's period from now on, as Period
// does at the start; 0 turns automatic refreshing off, leaving Request. It
// sends nothing itself: the schedule is re-armed for the new period's due
// time (NextAttempt, so a failure's backoff and the server's Retry-After
// still hold), but no sooner than MinBackoff from now, so a change to an
// already due period waits that long and stepping through periods sends
// nothing. A refresh in progress is not interrupted and serves the change.
// It does not block.
func (y *Syncer) SetPeriod(period time.Duration) {
	y.mu.Lock()
	defer y.mu.Unlock()
	y.period = period
	if y.closed {
		return
	}
	y.wg.Add(1)
	go func() {
		defer y.wg.Done()
		y.schedule(MinBackoff)
	}()
}

// Period is the automatic schedule's period now: Period, or the last
// SetPeriod's; 0 is off.
func (y *Syncer) Period() time.Duration {
	y.mu.Lock()
	defer y.mu.Unlock()
	return y.period
}

// Close cancels a refresh in progress, stops the schedule and waits for
// the Syncer's goroutines. A cancelled refresh is not recorded as failed.
func (y *Syncer) Close() {
	y.mu.Lock()
	y.closed = true
	if y.timer != nil {
		y.timer.Stop()
		y.timer = nil
	}
	y.mu.Unlock()
	y.cancel()
	y.wait()
}

// wait waits for the goroutines started so far.
func (y *Syncer) wait() { y.wg.Wait() }

func (y *Syncer) trigger(manual bool) {
	y.mu.Lock()
	defer y.mu.Unlock()
	if y.closed {
		return
	}
	if y.running {
		// The running refresh serves this one, unless its end was
		// reported: then "r" was pressed after it, and is owed a run.
		if manual && y.ended {
			y.owed = true
		}
		return
	}
	y.running = true
	y.wg.Add(1)
	go y.run(manual)
}

func (y *Syncer) run(manual bool) {
	defer y.wg.Done()
	ran, err := y.attempt(manual)
	if ran && y.ctx.Err() == nil {
		y.mu.Lock()
		y.ended = true
		y.mu.Unlock()
		y.opts.Notify(SyncEvent{Err: err})
	}
	// Scheduled before the next request may run, and never sooner than
	// MinBackoff after this one, whatever the store says.
	if y.ctx.Err() == nil {
		y.schedule(MinBackoff)
	}
	y.mu.Lock()
	defer y.mu.Unlock()
	again := y.owed && !y.closed
	y.running, y.ended, y.owed = again, false, false
	if again {
		y.wg.Add(1)
		go y.run(true)
	}
}

// attempt refreshes once if it should, and reports whether it began.
func (y *Syncer) attempt(manual bool) (bool, error) {
	if manual {
		y.opts.Notify(SyncEvent{Started: true})
	}
	st, err := y.store.Status(y.ctx)
	if err != nil {
		return manual, err
	}
	now := y.opts.Now()
	if manual {
		if st.RetryAt.After(now) {
			return true, &RetryLaterError{At: st.RetryAt}
		}
	} else {
		if period := y.Period(); period <= 0 || NextAttempt(st, period).After(now) {
			return false, nil // not due: refreshed elsewhere, or the timer was early
		}
		y.opts.Notify(SyncEvent{Started: true})
	}
	_, err = Refresh(y.ctx, y.store, y.opts.Fetcher, y.opts.TempDir, !manual)
	return true, err
}

// schedule arms the automatic refresh for its next due time, at least floor
// from now, replacing any armed before. With automatic refreshing off it
// disarms it. A period changed while it computed is computed again, so the
// timer left armed is always the current period's.
func (y *Syncer) schedule(floor time.Duration) {
	for {
		period := y.Period()
		delay := floor
		if period > 0 {
			st, err := y.store.Status(y.ctx)
			if err == nil {
				delay = max(NextAttempt(st, period).Sub(y.opts.Now()), floor)
				// A clock set back must not postpone refreshing indefinitely.
				delay = min(delay, period+Jitter(st.Seed, period)+MaxRetryAfter)
			} else if errors.Is(err, context.Canceled) {
				return
			}
		}
		if y.arm(period, delay) {
			return
		}
	}
}

// arm replaces the armed refresh with one after delay, or none for a period
// of 0, unless the period is no longer period; it reports whether it was.
func (y *Syncer) arm(period, delay time.Duration) bool {
	y.mu.Lock()
	defer y.mu.Unlock()
	if y.closed {
		return true
	}
	if y.period != period {
		return false
	}
	if y.timer != nil {
		y.timer.Stop()
		y.timer = nil
	}
	if period > 0 {
		y.timer = y.opts.AfterFunc(delay, func() { y.trigger(false) })
	}
	return true
}
