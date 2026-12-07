package musicbrainz

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// scriptedResolver hands each Resolve call to the test, which answers it when
// it chooses. It ignores cancellation on purpose, like a reply already on the
// wire, so the tests can show the Session rejects an answer that arrives late.
type scriptedResolver struct {
	calls    chan *resolveCall
	released chan struct{} // closed at test end: unanswered calls return
}

type resolveCall struct {
	ctx   context.Context
	q     Query
	reply chan resolveReply
}

type resolveReply struct {
	res Resolution
	err error
}

func newScriptedResolver() *scriptedResolver {
	return &scriptedResolver{calls: make(chan *resolveCall, 16), released: make(chan struct{})}
}

func (r *scriptedResolver) Resolve(ctx context.Context, q Query) (Resolution, error) {
	c := &resolveCall{ctx: ctx, q: q, reply: make(chan resolveReply, 1)}
	r.calls <- c
	select {
	case rep := <-c.reply:
		return rep.res, rep.err
	case <-r.released:
		return Resolution{}, context.Canceled
	}
}

func (r *scriptedResolver) next(t *testing.T) *resolveCall {
	t.Helper()
	select {
	case c := <-r.calls:
		return c
	case <-time.After(5 * time.Second):
		t.Fatal("no Resolve call")
		return nil
	}
}

func (r *scriptedResolver) none(t *testing.T) {
	t.Helper()
	select {
	case c := <-r.calls:
		t.Fatalf("unexpected Resolve call for %+v", c.q)
	default:
	}
}

func (c *resolveCall) answer(res Resolution, err error) { c.reply <- resolveReply{res, err} }

// deliveries records what the Session delivered.
type deliveries struct {
	mu  sync.Mutex
	got []Result
	ch  chan Result
}

func newDeliveries() *deliveries { return &deliveries{ch: make(chan Result, 16)} }

func (d *deliveries) deliver(r Result) {
	d.mu.Lock()
	d.got = append(d.got, r)
	d.mu.Unlock()
	d.ch <- r
}

func (d *deliveries) next(t *testing.T) Result {
	t.Helper()
	select {
	case r := <-d.ch:
		return r
	case <-time.After(5 * time.Second):
		t.Fatal("nothing delivered")
		return Result{}
	}
}

// quiet asserts that nothing is delivered for a while: long enough for an
// answer the Session wrongly accepted to arrive, so a stale answer cannot
// slip past by being dropped later at Close.
func (d *deliveries) quiet(t *testing.T) {
	t.Helper()
	select {
	case r := <-d.ch:
		t.Fatalf("delivered %+v, want nothing", r)
	case <-time.After(100 * time.Millisecond):
	}
}

func (d *deliveries) all() []Result {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]Result(nil), d.got...)
}

func newTestSession(t *testing.T, r Resolver, mod func(*SessionConfig)) (*Session, *deliveries) {
	t.Helper()
	d := newDeliveries()
	cfg := SessionConfig{Resolver: r, Deliver: d.deliver, Enabled: func() bool { return true }}
	if mod != nil {
		mod(&cfg)
	}
	s, err := NewSession(cfg)
	if err != nil {
		t.Fatalf("NewSession: %v", err)
	}
	t.Cleanup(s.Close)
	if sr, ok := r.(*scriptedResolver); ok {
		t.Cleanup(func() { close(sr.released) }) // runs before s.Close
	}
	return s, d
}

var (
	trackA = Query{Source: "radio", Artist: "Example Band", Title: "Song A"}
	trackB = Query{Source: "radio", Artist: "Example Band", Title: "Song B"}
)

func recordingFor(id string) Resolution {
	return Resolution{Match: MatchRecording, Reason: ReasonReleaseUnknown, Recording: &Recording{ID: id}}
}

func TestSessionDropsLateAnswerForObsoleteTrack(t *testing.T) {
	r := newScriptedResolver()
	s, d := newTestSession(t, r, nil)

	s.Request(trackA)
	a := r.next(t)
	s.Request(trackB) // the stream moved on
	b := r.next(t)

	if a.ctx.Err() == nil {
		t.Fatal("the obsolete request was not cancelled")
	}
	a.answer(recordingFor(recordingID), nil) // arrives anyway, late
	d.quiet(t)
	b.answer(recordingFor("bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"), nil)

	got := d.next(t)
	s.Close() // waits for every request to finish
	if got.Query != trackB || got.Err != nil || got.Resolution.Recording.ID != "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb" {
		t.Fatalf("delivered %+v, want track B's answer", got)
	}
	if all := d.all(); len(all) != 1 {
		t.Fatalf("delivered %d results, want only track B's: %+v", len(all), all)
	}
}

func TestSessionStopDropsAnswerAfterStationChange(t *testing.T) {
	r := newScriptedResolver()
	s, d := newTestSession(t, r, nil)

	s.Request(trackA)
	a := r.next(t)
	s.Stop() // tuned to a station with no track identity yet
	if a.ctx.Err() == nil {
		t.Fatal("Stop did not cancel the request in flight")
	}
	a.answer(recordingFor(recordingID), nil)
	d.quiet(t)
	if s.Current(trackA) {
		t.Fatal("track A is still current after Stop")
	}
	s.Close()
	if all := d.all(); len(all) != 0 {
		t.Fatalf("delivered after Stop: %+v", all)
	}
}

func TestSessionReturningTrackGetsAFreshAnswerNotTheCancelledOne(t *testing.T) {
	r := newScriptedResolver()
	s, d := newTestSession(t, r, nil)

	s.Request(trackA)
	a1 := r.next(t)
	s.Request(trackB)
	b := r.next(t)
	s.Request(trackA) // back to A while the first A request is still unanswered
	a2 := r.next(t)

	a1.answer(Resolution{}, context.Canceled) // the cancelled one, late
	b.answer(recordingFor(recordingID), nil)
	d.quiet(t)
	a2.answer(recordingFor(recordingID), nil)

	got := d.next(t)
	if !s.Current(trackA) || s.Current(trackB) {
		t.Fatal("track A should be the latest identity, track B not")
	}
	s.Close()
	if got.Query != trackA || got.Err != nil {
		t.Fatalf("delivered %+v, want the second request's answer for track A", got)
	}
	if all := d.all(); len(all) != 1 {
		t.Fatalf("delivered %d results, want 1: %+v", len(all), all)
	}
	if s.Current(trackA) {
		t.Fatal("nothing is current after Close")
	}
}

func TestSessionSuppressesDuplicateRequestInFlight(t *testing.T) {
	r := newScriptedResolver()
	s, d := newTestSession(t, r, nil)

	s.Request(trackA)
	a := r.next(t)
	s.Request(trackA) // e.g. the same stream title announced again
	r.none(t)
	if a.ctx.Err() != nil {
		t.Fatal("a repeated Request cancelled its own lookup")
	}
	a.answer(recordingFor(recordingID), nil)
	d.next(t)
	s.Close()
	r.none(t)
	if all := d.all(); len(all) != 1 {
		t.Fatalf("delivered %d results, want 1", len(all))
	}
}

func TestSessionCachesDefinitiveAnswersButRetriesFailures(t *testing.T) {
	r := newScriptedResolver()
	s, d := newTestSession(t, r, nil)

	// A definitive miss is remembered.
	s.Request(trackA)
	r.next(t).answer(Resolution{Reason: ReasonNoMatch}, nil)
	d.next(t)
	s.Request(trackB)
	r.next(t).answer(Resolution{}, ErrRateLimited) // retryable
	if got := d.next(t); got.Err != ErrRateLimited {
		t.Fatalf("failure delivered as %+v", got)
	}

	s.Request(trackA)
	got := d.next(t)
	r.none(t)
	if got.Query != trackA || got.Err != nil || got.Resolution.Reason != ReasonNoMatch {
		t.Fatalf("cached miss delivered as %+v", got)
	}

	s.Request(trackB) // the failure was not remembered: ask again
	r.next(t).answer(recordingFor(recordingID), nil)
	if got := d.next(t); got.Query != trackB || got.Err != nil || got.Resolution.Match != MatchRecording {
		t.Fatalf("retry delivered %+v", got)
	}
}

func TestSessionCacheIsBounded(t *testing.T) {
	r := newScriptedResolver()
	s, d := newTestSession(t, r, func(c *SessionConfig) { c.MaxEntries = 1 })

	s.Request(trackA)
	r.next(t).answer(recordingFor(recordingID), nil)
	d.next(t)
	s.Request(trackB) // evicts A
	r.next(t).answer(recordingFor(recordingID), nil)
	d.next(t)

	s.Request(trackA)
	r.next(t).answer(recordingFor(recordingID), nil)
	d.next(t)
}

func TestSessionChecksOptInBeforeSendingAndAtAcceptance(t *testing.T) {
	r := newScriptedResolver()
	var on atomic.Bool
	on.Store(true)
	s, d := newTestSession(t, r, func(c *SessionConfig) { c.Enabled = on.Load })

	s.Request(trackA)
	a := r.next(t)
	on.Store(false) // the user opts out while the lookup is on the wire
	a.answer(recordingFor(recordingID), nil)
	d.quiet(t)

	s.Request(trackB) // while opted out: nothing is sent
	r.none(t)

	on.Store(true)
	s.Request(trackA) // the answer that arrived opted-out was not kept
	r.next(t).answer(recordingFor(recordingID), nil)
	if got := d.next(t); got.Query != trackA {
		t.Fatalf("delivered %+v", got)
	}
	s.Close()
	r.none(t)
	if all := d.all(); len(all) != 1 {
		t.Fatalf("delivered %d results, want only the opted-in one: %+v", len(all), all)
	}
}

func TestNewSessionRequiresAnExplicitOptInCheck(t *testing.T) {
	_, err := NewSession(SessionConfig{Resolver: newScriptedResolver(), Deliver: func(Result) {}})
	if err == nil {
		t.Fatal("a Session without Enabled was accepted")
	}
}

func TestSessionWithClientReusesOnlyTheExactIdentity(t *testing.T) {
	f := newFakeService(t)
	f.route("/ws/2/recording", route{file: "search-formatted.json"})
	s, d := newTestSession(t, newTestClient(t, f, nil), nil)
	searches := func() int { return len(f.requests()) }

	first := Query{Source: "radio", Artist: "The Example Band", Title: "Don't Stop Example", Album: "First Light"}
	s.Request(first)
	if got := d.next(t); got.Err != nil || got.Resolution.Match != MatchRelease {
		t.Fatalf("first lookup: %+v", got)
	}

	// Not the same identity: each is looked up, never served from first's answer.
	for _, q := range []Query{
		{Source: "radio", Artist: "The Example Band", Title: "Don't Stop Example"},                              // no album
		{Source: "radio", Artist: "The Example Band", Title: "Don't Stop Example (Live)", Album: "First Light"}, // a version
		{Source: "local", Artist: "The Example Band", Title: "Don't Stop Example", Album: "First Light"},        // another source
	} {
		before := searches()
		s.Request(q)
		got := d.next(t)
		if got.Query != q || searches() != before+1 {
			t.Fatalf("%+v: delivered %+v after %d requests, want one new lookup", q, got.Query, searches()-before)
		}
	}
	if got := d.all()[2].Resolution; got.Recording == nil || got.Recording.ID != "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa" {
		t.Fatalf("the live title resolved as %+v, want the live recording", got)
	}

	// The same identity again is answered from memory.
	before := searches()
	s.Request(first)
	if got := d.next(t); got.Query != first || got.Resolution.Release.ID() != releaseID || searches() != before {
		t.Fatalf("repeat of first: %+v after %d requests", got, searches()-before)
	}

	// A disabled source resolves to source-disabled without a request.
	before = searches()
	sp := Query{Source: "spotify", Artist: "The Example Band", Title: "Don't Stop Example"}
	s.Request(sp)
	if got := d.next(t); got.Resolution.Reason != ReasonSourceDisabled || searches() != before {
		t.Fatalf("spotify: %+v after %d requests", got, searches()-before)
	}
}

func TestSessionForgetsCachedAnswersWhenOptedOut(t *testing.T) {
	r := newScriptedResolver()
	var on atomic.Bool
	on.Store(true)
	s, d := newTestSession(t, r, func(c *SessionConfig) { c.Enabled = on.Load })

	s.Request(trackA)
	r.next(t).answer(recordingFor(recordingID), nil)
	d.next(t)

	on.Store(false)
	s.Request(trackB) // the first Request opted out drops what was learned
	on.Store(true)

	s.Request(trackA)
	r.next(t).answer(recordingFor(recordingID), nil)
	d.next(t)
}
