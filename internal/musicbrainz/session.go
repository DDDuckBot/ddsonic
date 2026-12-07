package musicbrainz

import (
	"container/list"
	"context"
	"errors"
	"sync"
)

// Resolver is what a Session asks. *Client is one.
type Resolver interface {
	Resolve(ctx context.Context, q Query) (Resolution, error)
}

// Result is a Session's answer for one Query. Err is a retryable failure
// (network, service, rate limit); a track that does not resolve has a nil Err
// and Resolution.Match == MatchNone.
type Result struct {
	Query      Query
	Resolution Resolution
	Err        error

	gen uint64 // the request that produced it; checked by Admit
}

// DefaultMaxEntries bounds a Session's cache when SessionConfig leaves it 0.
const DefaultMaxEntries = 256

// SessionConfig configures a Session.
type SessionConfig struct {
	Resolver Resolver
	// Deliver receives each accepted Result, on the Session's own goroutine
	// and never with the Session's lock held. Close waits for it to return,
	// so Deliver must hand the Result off without blocking on its consumer
	// (for a Bubble Tea program, go prog.Send(msg), not prog.Send(msg)) and
	// must never call Close. The consumer then calls Admit before showing
	// the Result. Required.
	Deliver func(Result)
	// Enabled reports whether the user has opted in to lookups. It is checked
	// before anything is sent and again when an answer arrives; an answer
	// that arrives opted out is neither delivered nor cached. It is called
	// with the Session's lock held, so it must not call the Session. Turning
	// the opt-in off does not by itself empty the cache: the caller also
	// calls Request (which, opted out, empties it) when the user opts out.
	// Required.
	Enabled func() bool
	// MaxEntries bounds the in-memory cache of definitive answers; 0 is
	// DefaultMaxEntries. The cache lives only as long as the Session.
	MaxEntries int
}

// Session looks up the track that is playing now. It follows one identity at
// a time:
//   - Requesting another identity cancels the request in flight.
//   - Requesting the identity already in flight starts nothing new.
//   - An answer is delivered only if, when it arrives, its Query is still the
//     latest identity and the request that produced it has not been replaced.
//     The caller admits it again with Admit when it handles it.
//   - Definitive answers (nil Err, including tracks that do not resolve) are
//     kept in a bounded in-memory cache keyed by the exact Query, once Admit
//     has admitted them; a retryable failure is not, so the next Request for
//     it asks again. An answer to a superseded request is never cached.
//
// The Query is track metadata, not a playback identity: the same Query can
// be played twice in a row. A caller that starts a new playback (another
// station, a restart, a repeat) calls Stop and then Request, even if the
// Query is unchanged, so Results from the earlier playback are refused.
//
// Delivered Resolutions may share pointers with the cache: treat them as
// read-only.
type Session struct {
	r       Resolver
	deliver func(Result)
	enabled func() bool
	max     int

	mu       sync.Mutex
	current  Query
	active   bool               // current is set
	gen      uint64             // identifies the latest request
	inflight bool               // the latest request has not been delivered yet
	cancel   context.CancelFunc // cancels its lookup; nil when none runs
	closed   bool
	cache    map[Query]*list.Element // of *cacheEntry, most recent at the front
	lru      *list.List
	wg       sync.WaitGroup

	finished func() // tests only: runs after each answer is accepted or dropped
}

type cacheEntry struct {
	q   Query
	res Resolution
}

// NewSession validates cfg and returns a Session.
func NewSession(cfg SessionConfig) (*Session, error) {
	if cfg.Resolver == nil || cfg.Deliver == nil || cfg.Enabled == nil {
		return nil, errors.New("musicbrainz: a Session needs a Resolver, Deliver and Enabled")
	}
	s := &Session{
		r:       cfg.Resolver,
		deliver: cfg.Deliver,
		enabled: cfg.Enabled,
		max:     cfg.MaxEntries,
		cache:   map[Query]*list.Element{},
		lru:     list.New(),
	}
	if s.max <= 0 {
		s.max = DefaultMaxEntries
	}
	return s, nil
}

// Request makes q the latest identity and looks it up, from the cache if it
// holds a definitive answer for exactly q. The Result arrives through Deliver.
// While the user is opted out, Request acts as Stop, also empties the cache,
// and sends nothing, even if q is already in flight. Opted in, a Request for
// the q already in flight starts nothing new; call Stop first for a new
// playback of the same q.
func (s *Session) Request(q Query) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	if !s.enabled() { // before the duplicate check: opting out always stops
		s.stopLocked()
		s.current, s.active = Query{}, false
		clear(s.cache)
		s.lru.Init()
		return
	}
	if s.active && s.inflight && q == s.current {
		return
	}
	s.stopLocked()
	s.current, s.active, s.inflight = q, true, true
	gen := s.gen
	s.wg.Add(1)
	if e, ok := s.cache[q]; ok {
		s.lru.MoveToFront(e)
		go s.finish(Result{Query: q, Resolution: e.Value.(*cacheEntry).res, gen: gen})
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	go func() {
		res, err := s.r.Resolve(ctx, q)
		s.finish(Result{Query: q, Resolution: res, Err: err, gen: gen})
	}()
}

// Stop forgets the latest identity, for a station or track with none, and
// cancels the request in flight. Nothing is delivered until the next Request.
func (s *Session) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopLocked()
	s.current, s.active = Query{}, false
}

// Admit reports whether r may be shown now: the request that produced it is
// still the latest one, the user is still opted in, and the Session is open.
// A caller that hands a delivered Result to another goroutine (a UI event
// loop, say) calls Admit there, when it handles the event, and drops r if it
// returns false. Matching r.Query is not enough: after A→B→A a Result for the
// first A request has the current Query but a superseded request.
func (s *Session) Admit(r Result) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.currentLocked(r) {
		return false
	}
	if r.Err == nil {
		s.remember(r.Query, r.Resolution)
	}
	return true
}

// currentLocked reports whether r answers the latest request, opted in.
func (s *Session) currentLocked(r Result) bool {
	return !s.closed && s.active && r.gen != 0 && r.gen == s.gen && r.Query == s.current && s.enabled()
}

// Close cancels any request in flight, forgets the latest identity and the
// cache, delivers nothing more, and waits for the Session's goroutines: for
// the Resolver to return (a Resolver that ignores ctx delays Close; *Client
// does not) and for any Deliver call already running. So Close must not be
// called from Deliver, nor from a goroutine that Deliver can block on.
func (s *Session) Close() {
	s.mu.Lock()
	s.closed = true
	s.stopLocked()
	s.current, s.active = Query{}, false
	clear(s.cache)
	s.lru.Init()
	s.mu.Unlock()
	s.wg.Wait()
}

// stopLocked cancels the latest request and retires its generation.
func (s *Session) stopLocked() {
	if s.cancel != nil {
		s.cancel()
		s.cancel = nil
	}
	s.gen++
	s.inflight = false
}

// finish is where an answer is accepted or dropped.
func (s *Session) finish(r Result) {
	defer s.wg.Done()
	s.mu.Lock()
	accept := s.currentLocked(r)
	if s.active && r.gen == s.gen {
		s.inflight = false
		if s.cancel != nil {
			s.cancel()
			s.cancel = nil
		}
	}
	s.mu.Unlock()
	if accept {
		s.deliver(r)
	}
	if s.finished != nil {
		s.finished()
	}
}

// remember caches a definitive answer, evicting the least recently used.
func (s *Session) remember(q Query, res Resolution) {
	if e, ok := s.cache[q]; ok {
		e.Value.(*cacheEntry).res = res
		s.lru.MoveToFront(e)
		return
	}
	s.cache[q] = s.lru.PushFront(&cacheEntry{q: q, res: res})
	for s.lru.Len() > s.max {
		old := s.lru.Back()
		s.lru.Remove(old)
		delete(s.cache, old.Value.(*cacheEntry).q)
	}
}
