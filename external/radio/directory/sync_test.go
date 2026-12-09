package directory

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"
)

// fakeClock is the Syncer's clock and timers. Timers fire only when a test
// advances the clock past them, on the test's goroutine.
type fakeClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []*fakeTimer
}

type fakeTimer struct {
	c       *fakeClock
	at      time.Time
	f       func()
	stopped bool
}

func (t *fakeTimer) Stop() bool {
	t.c.mu.Lock()
	defer t.c.mu.Unlock()
	was := !t.stopped
	t.stopped = true
	return was
}

func newFakeClock() *fakeClock { return &fakeClock{now: time.UnixMilli(1_800_000_000_000)} }

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) AfterFunc(d time.Duration, f func()) Timer {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &fakeTimer{c: c, at: c.now.Add(d), f: f}
	c.timers = append(c.timers, t)
	return t
}

// next is the earliest armed timer's time, if any.
func (c *fakeClock) next() (time.Time, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var at time.Time
	found := false
	for _, t := range c.timers {
		if !t.stopped && (!found || t.at.Before(at)) {
			at, found = t.at, true
		}
	}
	return at, found
}

// advance moves the clock to at and fires the timers due by then.
func (c *fakeClock) advance(at time.Time) {
	c.mu.Lock()
	c.now = at
	var due []*fakeTimer
	for _, t := range c.timers {
		if !t.stopped && !t.at.After(at) {
			t.stopped = true
			due = append(due, t)
		}
	}
	c.mu.Unlock()
	for _, t := range due {
		t.f()
	}
}

// syncHarness is a Store on a file, a loopback export server and the
// events of the Syncers it makes.
type syncHarness struct {
	t      *testing.T
	clock  *fakeClock
	path   string
	store  *Store
	es     *exportServer
	mu     sync.Mutex
	events []SyncEvent
	// respond answers each request; set by the test.
	respond http.HandlerFunc
	// notified, when set, sees each event after it is recorded, on the
	// refreshing goroutine, as the library does.
	notified func(SyncEvent)
}

func newSyncHarness(t *testing.T) *syncHarness {
	h := &syncHarness{t: t, clock: newFakeClock(), path: filepath.Join(t.TempDir(), "radio-directory.db")}
	h.es = newExportServer(t, func(w http.ResponseWriter, r *http.Request) { h.respond(w, r) })
	h.reopen()
	return h
}

// reopen opens the store again, as a restart does.
func (h *syncHarness) reopen() { h.reopenWith(Options{MinStations: 3, Now: h.clock.Now}) }

func (h *syncHarness) reopenWith(opts Options) {
	if h.store != nil {
		h.store.Close()
	}
	s, err := Open(context.Background(), h.path, opts)
	if err != nil {
		h.t.Fatal(err)
	}
	h.store = s
	h.t.Cleanup(func() { s.Close() })
}

func (h *syncHarness) syncer(period time.Duration) *Syncer {
	f := h.es.fetcher()
	f.Now = h.clock.Now
	y := NewSyncer(h.store, SyncerOptions{
		Fetcher:      f,
		TempDir:      h.t.TempDir(),
		Period:       period,
		StartupDelay: time.Minute,
		Now:          h.clock.Now,
		AfterFunc:    h.clock.AfterFunc,
		Notify: func(ev SyncEvent) {
			h.mu.Lock()
			h.events = append(h.events, ev)
			h.mu.Unlock()
			if h.notified != nil {
				h.notified(ev)
			}
		},
	})
	h.t.Cleanup(y.Close)
	return y
}

func (h *syncHarness) requests() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.es.reqs)
}

func (h *syncHarness) takeEvents() []SyncEvent {
	h.mu.Lock()
	defer h.mu.Unlock()
	ev := h.events
	h.events = nil
	return ev
}

// armedAt is when the Syncer's timer will fire; it fails without one.
func (h *syncHarness) armedAt() time.Time {
	h.t.Helper()
	at, ok := h.clock.next()
	if !ok {
		h.t.Fatal("no refresh is scheduled")
	}
	return at
}

func (h *syncHarness) status() Status {
	h.t.Helper()
	st, err := h.store.Status(context.Background())
	if err != nil {
		h.t.Fatal(err)
	}
	return st
}

func export(t *testing.T, etag string, n int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if etag != "" && r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", etag)
		w.Write(gz(t, stations(n)))
	}
}

const week = 7 * 24 * time.Hour

func TestNextAttempt(t *testing.T) {
	at := time.UnixMilli(1_800_000_000_000)
	jitter := Jitter(42, week)
	if jitter != Jitter(42, week) || jitter < 0 || jitter >= week/10 {
		t.Fatalf("Jitter(42, week) = %v; want a stable offset under a tenth of the period", jitter)
	}
	if Jitter(42, week) == Jitter(43, week) && Jitter(42, week) == Jitter(44, week) {
		t.Error("Jitter() is the same for every install")
	}
	tests := []struct {
		name string
		st   Status
		want time.Time
	}{
		{"never imported: due now", Status{Seed: 42}, time.Time{}},
		{"imported: a period and the install's jitter after the last check",
			Status{Seed: 42, Generation: 1, CheckedAt: at}, at.Add(week + jitter)},
		{"failed: its backoff after the failure",
			Status{Seed: 42, Generation: 1, CheckedAt: at, FailedAt: at.Add(week + jitter), Failures: 3},
			at.Add(week + jitter + 4*MinBackoff)},
		{"never imported and failed: backoff too",
			Status{Seed: 42, FailedAt: at, Failures: 1}, at.Add(MinBackoff)},
		{"many failures: backoff capped",
			Status{Seed: 42, FailedAt: at, Failures: 40}, at.Add(MaxBackoff)},
		{"server's Retry-After beyond the backoff",
			Status{Seed: 42, FailedAt: at, Failures: 1, RetryAt: at.Add(5 * time.Hour)}, at.Add(5 * time.Hour)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := NextAttempt(tt.st, week); !got.Equal(tt.want) {
				t.Errorf("NextAttempt() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestStoreKeepsFailureCountAndSeed(t *testing.T) {
	h := newSyncHarness(t)
	ctx := context.Background()
	seed := h.status().Seed
	if seed <= 0 {
		t.Fatalf("Status().Seed = %d, want a positive per-install seed", seed)
	}
	for range 2 {
		if err := h.store.RecordFailure(ctx, "down", time.Time{}); err != nil {
			t.Fatal(err)
		}
	}
	if st := h.status(); st.Failures != 2 {
		t.Errorf("Failures after two failures = %d", st.Failures)
	}
	replace(t, h.store, stations(3), Source{ETag: `"a"`})
	h.reopen()
	if st := h.status(); st.Failures != 0 || st.Seed != seed {
		t.Errorf("after a success and a reopen: failures %d, seed %d; want 0 and %d", st.Failures, st.Seed, seed)
	}
}

// The schedule lives in the database: a restart neither refreshes early
// nor retries a failure sooner than its backoff.
func TestSyncerRestoresScheduleAcrossRestarts(t *testing.T) {
	h := newSyncHarness(t)
	h.respond = export(t, `"v1"`, 3)
	start := h.clock.Now()

	y := h.syncer(week)
	y.Start()
	y.wait()
	if at := h.armedAt(); !at.Equal(start.Add(time.Minute)) {
		t.Fatalf("first import scheduled at +%v, want after the startup delay", at.Sub(start))
	}
	h.clock.advance(h.armedAt())
	y.wait()
	st := h.status()
	if h.requests() != 1 || st.Generation != 1 {
		t.Fatalf("after the first import: %d requests, generation %d", h.requests(), st.Generation)
	}
	due := st.CheckedAt.Add(week + Jitter(st.Seed, week))
	if at := h.armedAt(); !at.Equal(due) {
		t.Fatalf("next refresh at %v, want %v", at, due)
	}
	if ev := h.takeEvents(); !slices.Equal(ev, []SyncEvent{{Started: true}, {}}) {
		t.Errorf("events = %+v, want started then finished", ev)
	}

	// Restart a day later: the weekly check stays where it was.
	y.Close()
	h.clock.advance(h.clock.Now().Add(24 * time.Hour))
	h.reopen()
	y = h.syncer(week)
	y.Start()
	y.wait()
	if at := h.armedAt(); !at.Equal(due) {
		t.Fatalf("after a restart the refresh is at %v, want %v", at, due)
	}
	h.clock.advance(due.Add(-time.Second))
	y.wait()
	if h.requests() != 1 {
		t.Fatal("refreshed before it was due")
	}

	// Due: one conditional request; then the server fails twice.
	h.clock.advance(due)
	y.wait()
	if h.requests() != 2 || h.es.reqs[1].Header.Get("If-None-Match") != `"v1"` {
		t.Fatalf("due refresh: %d requests, If-None-Match %q", h.requests(), h.es.reqs[1].Header.Get("If-None-Match"))
	}
	h.respond = status(http.StatusInternalServerError, "")
	next := h.clock.Now().Add(week + Jitter(st.Seed, week))
	h.clock.advance(next)
	y.wait()
	failed := h.clock.Now()
	if st := h.status(); st.Failures != 1 || st.Generation != 1 {
		t.Fatalf("after a failure: %+v", st)
	}
	if at := h.armedAt(); !at.Equal(failed.Add(MinBackoff)) {
		t.Fatalf("retry at +%v, want +%v", at.Sub(failed), MinBackoff)
	}

	// A restart right after the failure waits out the backoff.
	y.Close()
	h.reopen()
	y = h.syncer(week)
	y.Start()
	y.wait()
	if at := h.armedAt(); !at.Equal(failed.Add(MinBackoff)) {
		t.Fatalf("after a restart the retry is at +%v, want +%v", at.Sub(failed), MinBackoff)
	}
	h.clock.advance(h.armedAt())
	y.wait()
	failed = h.clock.Now()
	if at := h.armedAt(); h.requests() != 4 || !at.Equal(failed.Add(2*MinBackoff)) {
		t.Fatalf("second failure: %d requests, retry at +%v; want 4 and +%v", h.requests(), at.Sub(failed), 2*MinBackoff)
	}

	// The server's Retry-After, when longer, is waited out too.
	h.respond = status(http.StatusServiceUnavailable, "10800")
	h.clock.advance(h.armedAt())
	y.wait()
	if at := h.armedAt(); !at.Equal(h.clock.Now().Add(3 * time.Hour)) {
		t.Fatalf("after Retry-After: 3h retry at +%v", at.Sub(h.clock.Now()))
	}

	// Recovery resets the backoff.
	h.respond = export(t, `"v1"`, 3)
	h.clock.advance(h.armedAt())
	y.wait()
	if st := h.status(); st.Failures != 0 || st.Failure != "" {
		t.Errorf("after recovery: %+v", st)
	}
}

func TestSyncerRequests(t *testing.T) {
	t.Run("coalesced with the running refresh", func(t *testing.T) {
		h := newSyncHarness(t)
		started, release := make(chan struct{}, 4), make(chan struct{})
		h.respond = func(w http.ResponseWriter, r *http.Request) {
			started <- struct{}{}
			<-release
			export(t, `"v1"`, 3)(w, r)
		}
		y := h.syncer(week)
		y.Start()
		y.wait()
		h.clock.advance(h.armedAt()) // the startup import
		<-started
		y.Request()
		y.Request()
		close(release)
		y.wait()
		if h.requests() != 1 {
			t.Errorf("%d requests, want the running refresh only", h.requests())
		}
		if ev := h.takeEvents(); !slices.Equal(ev, []SyncEvent{{Started: true}, {}}) {
			t.Errorf("events = %+v", ev)
		}
	})

	// r pressed once the library has shown a refresh's end is a new
	// refresh, however soon it follows (#297).
	t.Run("after the running refresh's end is reported", func(t *testing.T) {
		h := newSyncHarness(t)
		h.respond = export(t, `"v1"`, 3)
		var y *Syncer
		pressed := false
		h.notified = func(ev SyncEvent) {
			if !ev.Started && !pressed {
				pressed = true
				y.Request()
			}
		}
		y = h.syncer(week)
		y.Request()
		y.wait()
		if h.requests() != 2 {
			t.Errorf("%d requests, want the refresh pressed after the first one's end", h.requests())
		}
		if ev := h.takeEvents(); !slices.Equal(ev, []SyncEvent{{Started: true}, {}, {Started: true}, {}}) {
			t.Errorf("events = %+v, want two refreshes, each started then finished", ev)
		}
	})

	t.Run("bypasses the backoff but not Retry-After", func(t *testing.T) {
		h := newSyncHarness(t)
		h.respond = status(http.StatusInternalServerError, "")
		y := h.syncer(week)
		y.Request()
		y.wait()
		h.respond = status(http.StatusTooManyRequests, "3600")
		y.Request() // within the backoff: sent
		y.wait()
		if h.requests() != 2 {
			t.Fatalf("%d requests, want the second request sent despite the backoff", h.requests())
		}
		h.takeEvents()
		y.Request() // within Retry-After: not sent
		y.wait()
		ev := h.takeEvents()
		var later *RetryLaterError
		if h.requests() != 2 || len(ev) != 2 || !errors.As(ev[1].Err, &later) ||
			!later.At.Equal(h.clock.Now().Add(time.Hour)) {
			t.Errorf("request during Retry-After: %d requests, events %+v", h.requests(), ev)
		}
	})

	t.Run("automatic refresh off", func(t *testing.T) {
		h := newSyncHarness(t)
		h.respond = export(t, `"v1"`, 3)
		y := h.syncer(0)
		y.Start()
		y.wait()
		if _, ok := h.clock.next(); ok {
			t.Fatal("a refresh is scheduled with automatic refresh off")
		}
		y.Request()
		y.wait()
		if st := h.status(); h.requests() != 1 || st.Generation != 1 {
			t.Errorf("r with automatic refresh off: %d requests, generation %d", h.requests(), st.Generation)
		}
		if _, ok := h.clock.next(); ok {
			t.Error("a refresh is scheduled after r with automatic refresh off")
		}
	})
}

// Close cancels a refresh in progress, records no failure for it, and
// leaves nothing scheduled.
func TestSyncerCloseCancels(t *testing.T) {
	h := newSyncHarness(t)
	started := make(chan struct{}, 1)
	h.respond = func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		<-r.Context().Done()
	}
	y := h.syncer(week)
	y.Start()
	y.wait()
	y.Request()
	<-started
	done := make(chan struct{})
	go func() { y.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Close() did not stop the refresh in progress")
	}
	if st := h.status(); st.Failures != 0 || st.Failure != "" {
		t.Errorf("a cancelled refresh was recorded as a failure: %+v", st)
	}
	if _, ok := h.clock.next(); ok {
		t.Error("a refresh is still scheduled after Close()")
	}
	y.Request()
	y.wait()
	if h.requests() != 1 {
		t.Errorf("Request() after Close() sent a request")
	}
	if ev := h.takeEvents(); len(ev) != 1 || !ev[0].Started {
		t.Errorf("events = %+v; want only the cancelled refresh's start", ev)
	}
}

// A version 1 database, from before the schedule state, keeps its
// directory and gains a seed and a failure count.
func TestOpenMigratesVersion1(t *testing.T) {
	s, path := openTemp(t, testOptions())
	replace(t, s, stations(3), Source{ETag: `"a"`})
	if _, err := s.wdb.Exec(dropV3Columns + `ALTER TABLE directory_state DROP COLUMN failures;
		ALTER TABLE directory_state DROP COLUMN install_seed; PRAGMA user_version = 1`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err := Open(context.Background(), path, testOptions())
	if err != nil {
		t.Fatalf("Open(v1) error = %v", err)
	}
	defer s.Close()
	st, err := s.Status(context.Background())
	if err != nil || st.Generation != 1 || st.Stations != 3 || st.Seed <= 0 || st.Failures != 0 {
		t.Errorf("Status() after migrating = %+v, %v", st, err)
	}
	if err := s.RecordFailure(context.Background(), "down", time.Time{}); err != nil {
		t.Fatal(err)
	}
}

// dropV3Columns turns a current database's state back into version 2's.
const dropV3Columns = `ALTER TABLE directory_state DROP COLUMN held_at;
	ALTER TABLE directory_state DROP COLUMN shrink_stations;
	ALTER TABLE directory_state DROP COLUMN shrink_first_at;
	ALTER TABLE directory_state DROP COLUMN shrink_seen_at;
	ALTER TABLE directory_state DROP COLUMN shrink_cycles;
`

// A version 2 database keeps its directory, schedule and seed, with no
// contraction pending, and can then hold one.
func TestOpenMigratesVersion2(t *testing.T) {
	s, path := openTemp(t, testOptions())
	replace(t, s, stations(8), Source{ETag: `"a"`})
	if err := s.RecordFailure(context.Background(), "down", time.Time{}); err != nil {
		t.Fatal(err)
	}
	before, _ := s.Status(context.Background())
	if _, err := s.wdb.Exec(dropV3Columns + `PRAGMA user_version = 2`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err := Open(context.Background(), path, testOptions())
	if err != nil {
		t.Fatalf("Open(v2) error = %v", err)
	}
	defer s.Close()
	st, err := s.Status(context.Background())
	if err != nil || !reflect.DeepEqual(st, before) {
		t.Fatalf("Status() after migrating = %+v, %v; want %+v", st, err, before)
	}
	src := Source{ETag: `"small"`, Scheduled: true}
	if _, err := s.Replace(context.Background(), bytes.NewReader(gz(t, stations(5))), src); !errors.As(err, new(*ContractionError)) {
		t.Fatalf("Replace(contraction) after migrating: %v", err)
	}
	if st, _ := s.Status(context.Background()); st.Contraction.Cycles != 1 || st.Generation != 1 {
		t.Errorf("after a held contraction: %+v", st)
	}
}

// TestSyncerRetainedExport runs the scheduled first import and a due
// revalidation of the retained export (DDSONIC_RADIO_EXPORT), served over
// loopback with the validators the production host gave it.
func TestSyncerRetainedExport(t *testing.T) {
	path := os.Getenv("DDSONIC_RADIO_EXPORT")
	if path == "" {
		t.Skip("DDSONIC_RADIO_EXPORT is not set")
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if sum := sha256.Sum256(body); hex.EncodeToString(sum[:]) != retainedSHA256 {
		t.Fatal("DDSONIC_RADIO_EXPORT is not the retained export")
	}
	h := newSyncHarness(t)
	h.reopenWith(Options{Now: h.clock.Now}) // production guards
	const etag = `"6b14c878-62cda3"`
	h.respond = func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
		w.Header().Set("ETag", etag)
		w.Header().Set("Last-Modified", "Sun, 06 Dec 2026 02:29:12 GMT")
		w.Write(body)
	}
	y := h.syncer(7 * 24 * time.Hour)
	y.Start()
	y.wait()
	h.clock.advance(h.armedAt())
	y.wait()
	st := h.status()
	if st.Generation != 1 || st.Stations != 70_289 || st.SHA256 != retainedSHA256 {
		t.Fatalf("after the scheduled import: %+v, events %+v", st, h.takeEvents())
	}
	h.clock.advance(h.armedAt())
	y.wait()
	if st2 := h.status(); h.requests() != 2 || st2.Generation != 1 || !st2.CheckedAt.After(st.CheckedAt) {
		t.Errorf("due revalidation: %d requests, %+v", h.requests(), st2)
	}
}

// serve answers every request with rows under etag (no conditional reply),
// as the daily export does when it has changed since the committed one.
func serve(t *testing.T, etag string, rows []row) http.HandlerFunc {
	body := gz(t, rows)
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", etag)
		w.Write(body)
	}
}

// churned is n stations starting at station first: consecutive weeks of a
// contracted directory with a few stations gone and a few new.
func churned(first, n int) []row {
	out := make([]row, n)
	for i := range out {
		out[i] = station(uuidN(first+i), fmt.Sprintf("Station %04d", first+i))
	}
	return out
}

// importFull runs the scheduled first import of 20 stations and returns the
// Syncer, with the next weekly check armed.
func importFull(t *testing.T, h *syncHarness, period time.Duration) *Syncer {
	t.Helper()
	h.respond = export(t, `"full"`, 20)
	y := h.syncer(period)
	y.Start()
	y.wait()
	h.clock.advance(h.armedAt())
	y.wait()
	if st := h.status(); st.Generation != 1 || st.Stations != 20 {
		t.Fatalf("first import: %+v", st)
	}
	h.takeEvents()
	return y
}

// due advances to the armed check and waits for it.
func (h *syncHarness) due(y *Syncer) {
	h.clock.advance(h.armedAt())
	y.wait()
}

// A genuine contraction (20 → 12 stations, past the 25% guard) is held on
// the first scheduled check, still held on the second, and adopted on the
// third, although each week's export differs. Readers keep the full
// directory until then.
func TestScheduledChecksAdoptACorroboratedContraction(t *testing.T) {
	h := newSyncHarness(t)
	y := importFull(t, h, week)

	weeks := [][]row{churned(1, 12), churned(2, 13), churned(3, 12)}
	for i, rows := range weeks[:2] {
		h.respond = serve(t, fmt.Sprintf(`"week%d"`, i), rows)
		h.due(y)
		st := h.status()
		if st.Generation != 1 || st.Stations != 20 || st.Validators.ETag != `"full"` {
			t.Fatalf("week %d: %+v; want the full directory and its validators kept", i, st)
		}
		if p := query(t, h.store, Query{}); len(p.Stations) != 20 {
			t.Fatalf("week %d: readers see %d stations, want 20", i, len(p.Stations))
		}
		if st.Contraction.Cycles != i+1 || st.Failures != 0 || st.Failure == "" {
			t.Fatalf("week %d: contraction %+v, failures %d, failure %q", i, st.Contraction, st.Failures, st.Failure)
		}
		var ce *ContractionError
		if ev := h.takeEvents(); len(ev) != 2 || !errors.As(ev[1].Err, &ce) || !errors.Is(ev[1].Err, ErrRejected) {
			t.Fatalf("week %d: events %+v; want a held contraction", i, ev)
		}
		// Held: the next check is a whole period later, not a backoff retry.
		if at, want := h.armedAt(), h.clock.Now().Add(week+Jitter(st.Seed, week)); !at.Equal(want) {
			t.Fatalf("week %d: next check at %v, want %v", i, at, want)
		}
	}
	h.respond = serve(t, `"week2"`, weeks[2])
	h.due(y)
	st := h.status()
	if st.Generation != 2 || st.Stations != 12 || st.Validators.ETag != `"week2"` ||
		st.Contraction != (Contraction{}) || st.Failure != "" {
		t.Fatalf("third scheduled check: %+v; want the contraction adopted", st)
	}
	if p := query(t, h.store, Query{}); len(p.Stations) != 12 || p.Stations[0].UUID != uuidN(3) {
		t.Fatalf("after adoption readers see %d stations", len(p.Stations))
	}
	if h.requests() != 4 {
		t.Errorf("%d requests, want the import and three weekly checks", h.requests())
	}
}

// Only a scheduled check that is not retrying a failure, a day or more after
// the last counted one, corroborates a contraction; the rest neither count
// nor, when they say nothing about the export, clear it.
func TestContractionEvidenceCountsScheduledCyclesOnly(t *testing.T) {
	t.Run("requested checks", func(t *testing.T) {
		h := newSyncHarness(t)
		y := importFull(t, h, week)
		h.respond = serve(t, `"small"`, churned(1, 12))
		for range 3 {
			h.clock.advance(h.clock.Now().Add(2 * 24 * time.Hour))
			y.Request()
			y.wait()
		}
		if st := h.status(); st.Generation != 1 || st.Contraction.Cycles != 0 {
			t.Fatalf("after three requested checks: %+v; want held, nothing counted", st)
		}
		h.due(y) // scheduled: counts
		h.clock.advance(h.clock.Now().Add(2 * 24 * time.Hour))
		y.Request() // comparable, requested: kept, not counted
		y.wait()
		if st := h.status(); st.Generation != 1 || st.Contraction.Cycles != 1 {
			t.Fatalf("scheduled then requested: %+v; want one counted check", st)
		}
	})

	t.Run("offline, incomplete download and retries", func(t *testing.T) {
		h := newSyncHarness(t)
		y := importFull(t, h, week)
		h.respond = serve(t, `"small"`, churned(1, 12))
		h.due(y)
		h.respond = status(http.StatusServiceUnavailable, "") // offline
		h.due(y)
		body := gz(t, churned(2, 12))
		h.respond = func(w http.ResponseWriter, r *http.Request) { // cut off mid-download
			w.Header().Set("Content-Length", fmt.Sprint(len(body)))
			w.Write(body[:len(body)/2])
		}
		h.due(y) // the backoff retry
		st := h.status()
		if st.Failures != 2 || st.Contraction.Cycles != 1 || st.Generation != 1 {
			t.Fatalf("after two failed checks: %+v; want the evidence kept, failures counted", st)
		}
		h.respond = serve(t, `"small2"`, churned(2, 12))
		h.due(y) // the next retry downloads the contraction: held, not counted
		st = h.status()
		if st.Failures != 0 || st.Contraction.Cycles != 1 || st.Generation != 1 {
			t.Fatalf("a retry fetched the contraction: %+v; want held, not counted", st)
		}
		if at, want := h.armedAt(), h.clock.Now().Add(week+Jitter(st.Seed, week)); !at.Equal(want) {
			t.Fatalf("next check at %v, want a period after the held retry, %v", at, want)
		}
		h.due(y)
		if st := h.status(); st.Contraction.Cycles != 2 || st.Generation != 1 {
			t.Fatalf("the next scheduled check: %+v; want it counted", st)
		}
	})

	t.Run("checks within a day", func(t *testing.T) {
		h := newSyncHarness(t)
		y := importFull(t, h, time.Hour)
		h.respond = serve(t, `"small"`, churned(1, 12))
		h.due(y)
		first := h.status().Contraction.FirstAt
		checks := 0
		for h.status().Contraction.Cycles == 1 {
			h.due(y)
			checks++
			if checks > 30 {
				t.Fatal("hourly checks never counted again")
			}
		}
		st := h.status()
		// Each check comes a period and the install's jitter after the last,
		// so the first check a day later is less than one such step past it.
		step := time.Hour + Jitter(st.Seed, time.Hour)
		if gap := st.Contraction.SeenAt.Sub(first); gap < 24*time.Hour || gap >= 24*time.Hour+step || st.Contraction.Cycles != 2 {
			t.Errorf("second count %v after the first (%d hourly checks, %v apart): %+v; want the first check a day later",
				gap, checks, step, st.Contraction)
		}
		if h.requests() != checks+2 {
			t.Errorf("%d requests for %d checks", h.requests(), checks+2)
		}
	})
}

// Whatever shows the contraction is not what the source stands by clears
// the evidence: a not-modified check, a rejected export, an incomparable one
// (which starts afresh) or a commit.
func TestContractionEvidenceResets(t *testing.T) {
	tests := []struct {
		name    string
		respond func(t *testing.T) http.HandlerFunc
		want    Contraction // Cycles and Stations only
		gen     int64
	}{
		{"not modified", func(t *testing.T) http.HandlerFunc { return export(t, `"full"`, 20) }, Contraction{}, 1},
		{"malformed", func(t *testing.T) http.HandlerFunc {
			return func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("not gzip")) }
		}, Contraction{}, 1},
		{"below the minimum", func(t *testing.T) http.HandlerFunc { return serve(t, `"tiny"`, churned(1, 2)) }, Contraction{}, 1},
		{"incomparable contraction", func(t *testing.T) http.HandlerFunc { return serve(t, `"smaller"`, churned(1, 6)) },
			Contraction{Stations: 6, Cycles: 1}, 1},
		{"within the guard", func(t *testing.T) http.HandlerFunc { return serve(t, `"churn"`, churned(1, 19)) }, Contraction{}, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newSyncHarness(t)
			y := importFull(t, h, week)
			h.respond = serve(t, `"small"`, churned(1, 12))
			h.due(y)
			h.respond = tt.respond(t)
			h.due(y)
			st := h.status()
			if st.Generation != tt.gen || st.Contraction.Cycles != tt.want.Cycles || st.Contraction.Stations != tt.want.Stations {
				t.Fatalf("status %+v; want generation %d, contraction %+v", st, tt.gen, tt.want)
			}
			if p := query(t, h.store, Query{}); p.Generation != tt.gen {
				t.Errorf("readers see generation %d", p.Generation)
			}
		})
	}
}

// After a contraction is adopted, its generation is the baseline: ordinary
// churn replaces it at once, and a further sharp contraction needs fresh
// evidence.
func TestAdoptedContractionIsTheNewBaseline(t *testing.T) {
	h := newSyncHarness(t)
	y := importFull(t, h, week)
	for i := range ContractionCycles {
		h.respond = serve(t, fmt.Sprintf(`"small%d"`, i), churned(1+i, 12))
		h.due(y)
	}
	if st := h.status(); st.Generation != 2 || st.Stations != 12 {
		t.Fatalf("not adopted: %+v", st)
	}
	h.respond = export(t, `"small2"`, 0) // unchanged: not modified
	h.due(y)
	if st := h.status(); st.Generation != 2 || h.es.reqs[len(h.es.reqs)-1].Header.Get("If-None-Match") != `"small2"` {
		t.Fatalf("revalidation after adoption: %+v", st)
	}
	h.respond = serve(t, `"churn"`, churned(5, 10)) // 12 → 10: within 25%
	h.due(y)
	if st := h.status(); st.Generation != 3 || st.Stations != 10 || st.Contraction != (Contraction{}) {
		t.Fatalf("churn after adoption: %+v; want it committed", st)
	}
	h.respond = serve(t, `"half"`, churned(1, 5))
	h.due(y)
	if st := h.status(); st.Generation != 3 || st.Contraction.Cycles != 1 || st.Contraction.Stations != 5 {
		t.Fatalf("a further contraction: %+v; want it held with fresh evidence", st)
	}
}

// The evidence and the schedule after a hold are kept in the database: a
// restart neither forgets counted checks nor checks again early.
func TestContractionSurvivesRestart(t *testing.T) {
	h := newSyncHarness(t)
	y := importFull(t, h, week)
	for i := range ContractionCycles {
		h.respond = serve(t, fmt.Sprintf(`"small%d"`, i), churned(1+i, 12))
		if i > 0 {
			y.Close()
			h.clock.advance(h.clock.Now().Add(24 * time.Hour))
			h.reopen()
			y = h.syncer(week)
			y.Start()
			y.wait()
			st := h.status()
			if at, want := h.armedAt(), st.HeldAt.Add(week+Jitter(st.Seed, week)); !at.Equal(want) {
				t.Fatalf("after a restart the check is at %v, want %v", at, want)
			}
			if st.Contraction.Cycles != i || st.Generation != 1 {
				t.Fatalf("after a restart: %+v", st)
			}
		}
		h.due(y)
	}
	if st := h.status(); st.Generation != 2 || st.Stations != 12 || h.requests() != 1+ContractionCycles {
		t.Fatalf("after restarts: %+v, %d requests", st, h.requests())
	}
}

// With automatic refreshing off nothing is scheduled, so a contraction is
// held for good: only a scheduled check can corroborate it.
func TestRequestsAloneNeverAdoptAContraction(t *testing.T) {
	h := newSyncHarness(t)
	h.respond = export(t, `"full"`, 20)
	y := h.syncer(0)
	y.Request()
	y.wait()
	for i := range 2 * ContractionCycles {
		h.clock.advance(h.clock.Now().Add(week))
		h.respond = serve(t, fmt.Sprintf(`"small%d"`, i), churned(1+i, 12))
		y.Request()
		y.wait()
	}
	st := h.status()
	if st.Generation != 1 || st.Stations != 20 || st.Contraction.Cycles != 0 || st.Failure == "" {
		t.Fatalf("after requested checks with automatic refresh off: %+v", st)
	}
	if _, ok := h.clock.next(); ok {
		t.Error("a refresh is scheduled with automatic refresh off")
	}
}

// SetPeriod moves the running schedule to a new period at once and sends
// nothing itself: a change never refreshes sooner than MinBackoff from
// now, keeps a failure's backoff, is served by a refresh in progress, and
// 0 (manual only) disarms the schedule but not Request.
func TestSyncerSetPeriod(t *testing.T) {
	const day = 24 * time.Hour
	// imported is a Syncer on a week whose first import has just run.
	imported := func(t *testing.T) (*syncHarness, *Syncer) {
		h := newSyncHarness(t)
		h.respond = export(t, `"v1"`, 3)
		y := h.syncer(week)
		y.Start()
		y.wait()
		h.clock.advance(h.armedAt())
		y.wait()
		if h.requests() != 1 {
			t.Fatalf("setup: %d requests", h.requests())
		}
		h.takeEvents()
		return h, y
	}

	t.Run("re-arms for the new period without a request", func(t *testing.T) {
		h, y := imported(t)
		st := h.status()
		y.SetPeriod(day)
		y.wait()
		if at, due := h.armedAt(), st.CheckedAt.Add(day+Jitter(st.Seed, day)); !at.Equal(due) {
			t.Fatalf("armed at %v, want a day after the last check, %v", at, due)
		}
		if h.requests() != 1 || len(h.takeEvents()) != 0 {
			t.Fatalf("changing the period sent %d requests", h.requests()-1)
		}
		h.clock.advance(h.armedAt())
		y.wait()
		if h.requests() != 2 {
			t.Errorf("%d requests at the new due time, want 2", h.requests())
		}
		y.SetPeriod(14 * day)
		y.wait()
		st = h.status()
		if at, due := h.armedAt(), st.CheckedAt.Add(14*day+Jitter(st.Seed, 14*day)); !at.Equal(due) {
			t.Errorf("longer period armed at %v, want %v", at, due)
		}
	})

	t.Run("already due: waits MinBackoff, never at once", func(t *testing.T) {
		h, y := imported(t)
		h.clock.advance(h.clock.Now().Add(3 * day)) // under a week: nothing fires
		y.wait()
		changed := h.clock.Now()
		y.SetPeriod(day)
		y.wait()
		if h.requests() != 1 {
			t.Fatalf("changing to an overdue period sent a request")
		}
		if at := h.armedAt(); !at.Equal(changed.Add(MinBackoff)) {
			t.Fatalf("armed at +%v, want +%v", at.Sub(changed), MinBackoff)
		}
		y.SetPeriod(week) // stepping on through the choices sends nothing either
		y.SetPeriod(day)
		y.wait()
		h.clock.advance(changed.Add(MinBackoff - time.Second))
		y.wait()
		if h.requests() != 1 {
			t.Fatalf("refreshed before MinBackoff after the change")
		}
		h.clock.advance(h.armedAt())
		y.wait()
		if h.requests() != 2 {
			t.Errorf("%d requests once due, want 2", h.requests())
		}
	})

	t.Run("keeps a failure's backoff", func(t *testing.T) {
		h, y := imported(t)
		h.clock.advance(h.clock.Now().Add(2 * day)) // past a day, under a week
		y.wait()
		h.respond = status(http.StatusInternalServerError, "")
		y.Request()
		y.wait()
		y.Request()
		y.wait()
		failed := h.clock.Now()
		if st := h.status(); st.Failures != 2 || st.Generation != 1 {
			t.Fatalf("setup: %+v", st)
		}
		y.SetPeriod(day)
		y.wait()
		if at := h.armedAt(); !at.Equal(failed.Add(Backoff(2))) {
			t.Fatalf("armed at +%v after the failure, want its backoff +%v", at.Sub(failed), Backoff(2))
		}
		// Retry-After stands too.
		h.respond = status(http.StatusServiceUnavailable, "10800")
		y.Request()
		y.wait()
		retry := h.status().RetryAt
		y.SetPeriod(0)
		y.SetPeriod(day)
		y.wait()
		if at := h.armedAt(); at.Before(retry) {
			t.Errorf("armed at %v, before Retry-After %v", at, retry)
		}
		if h.requests() != 4 {
			t.Errorf("%d requests, want 4 (changes sent none)", h.requests())
		}
	})

	t.Run("manual only disarms; Request still works", func(t *testing.T) {
		h, y := imported(t)
		stale := h.armedAt()
		y.SetPeriod(0)
		y.wait()
		if _, ok := h.clock.next(); ok {
			t.Fatal("a refresh is still scheduled with manual only")
		}
		h.clock.advance(stale.Add(30 * day))
		y.wait()
		if h.requests() != 1 {
			t.Fatal("refreshed automatically with manual only")
		}
		y.Request()
		y.wait()
		if h.requests() != 2 {
			t.Fatalf("Request with manual only: %d requests, want 2", h.requests())
		}
		if _, ok := h.clock.next(); ok {
			t.Fatal("Request armed a schedule with manual only")
		}
		y.SetPeriod(week) // back on: armed, nothing sent
		y.wait()
		st := h.status()
		if at := h.armedAt(); !at.Equal(st.CheckedAt.Add(week+Jitter(st.Seed, week))) || h.requests() != 2 {
			t.Errorf("turned back on: armed at %v, %d requests", at, h.requests())
		}
	})

	t.Run("served by the running refresh, which then uses it", func(t *testing.T) {
		h, y := imported(t)
		started, release := make(chan struct{}, 2), make(chan struct{})
		h.respond = func(w http.ResponseWriter, r *http.Request) {
			started <- struct{}{}
			<-release
			export(t, `"v1"`, 3)(w, r)
		}
		y.Request()
		<-started
		y.SetPeriod(day)
		y.SetPeriod(0)
		close(release)
		y.wait()
		if h.requests() != 2 {
			t.Fatalf("%d requests, want the running refresh only", h.requests())
		}
		if _, ok := h.clock.next(); ok {
			t.Error("the refresh armed the old period after a change to manual only")
		}
	})

	// r pressed once a refresh's end is reported is a new refresh under a
	// live period too (#297): with manual only it runs and arms nothing.
	t.Run("manual only: r after a reported end runs again", func(t *testing.T) {
		h, y := imported(t)
		y.SetPeriod(0)
		y.wait()
		pressed := false
		h.notified = func(ev SyncEvent) {
			if !ev.Started && !pressed {
				pressed = true
				y.Request()
			}
		}
		y.Request()
		y.wait()
		if h.requests() != 3 {
			t.Errorf("%d requests, want the refresh pressed after the first one's end", h.requests())
		}
		if ev := h.takeEvents(); !slices.Equal(ev, []SyncEvent{{Started: true}, {}, {Started: true}, {}}) {
			t.Errorf("events = %+v, want two refreshes, each started then finished", ev)
		}
		if _, ok := h.clock.next(); ok {
			t.Error("a refresh is scheduled with manual only")
		}
	})

	// A period changed as a refresh's end is reported, then r: the change
	// sends nothing, r gets its own refresh, and the schedule left armed is
	// the new period's.
	t.Run("changed at a reported end, then r", func(t *testing.T) {
		h, y := imported(t)
		pressed := false
		h.notified = func(ev SyncEvent) {
			if !ev.Started && !pressed {
				pressed = true
				y.SetPeriod(day)
				y.Request()
			}
		}
		y.Request()
		y.wait()
		if h.requests() != 3 {
			t.Fatalf("%d requests, want the two refreshes only", h.requests())
		}
		if ev := h.takeEvents(); !slices.Equal(ev, []SyncEvent{{Started: true}, {}, {Started: true}, {}}) {
			t.Errorf("events = %+v, want two refreshes, each started then finished", ev)
		}
		if y.Period() != day {
			t.Errorf("Period() = %v, want %v", y.Period(), day)
		}
		st := h.status()
		if at, due := h.armedAt(), st.CheckedAt.Add(day+Jitter(st.Seed, day)); !at.Equal(due) {
			t.Errorf("armed at %v, want the new period's due time %v", at, due)
		}
	})

	// Close after r follows a reported end starts no refresh for it.
	t.Run("Close drops r owed after a reported end", func(t *testing.T) {
		h, y := imported(t)
		closed := make(chan struct{})
		pressed := false
		h.notified = func(ev SyncEvent) {
			if ev.Started || pressed {
				return
			}
			pressed = true
			y.Request()
			go func() { y.Close(); close(closed) }()
			for { // until Close has marked the Syncer closed
				y.mu.Lock()
				c := y.closed
				y.mu.Unlock()
				if c {
					return
				}
				runtime.Gosched()
			}
		}
		y.Request()
		<-closed
		if h.requests() != 2 {
			t.Errorf("%d requests, want none after Close", h.requests())
		}
		if ev := h.takeEvents(); !slices.Equal(ev, []SyncEvent{{Started: true}, {}}) {
			t.Errorf("events = %+v, want the closed refresh only", ev)
		}
	})

	t.Run("after Close arms nothing", func(t *testing.T) {
		h, y := imported(t)
		y.Close()
		y.SetPeriod(day)
		y.wait()
		if _, ok := h.clock.next(); ok {
			t.Error("SetPeriod after Close armed a refresh")
		}
	})
}
