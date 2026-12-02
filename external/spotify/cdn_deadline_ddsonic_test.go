package spotify

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"

	librespot "github.com/devgianlu/go-librespot"
	"github.com/devgianlu/go-librespot/audio"
	librespotPlayer "github.com/devgianlu/go-librespot/player"
)

// expiringCtx is a caller's context whose deadline the test passes when it
// chooses: Err is context.DeadlineExceeded once expire is called.
type expiringCtx struct {
	context.Context
	done chan struct{}
	once sync.Once
}

func newExpiringCtx() *expiringCtx {
	return &expiringCtx{Context: context.Background(), done: make(chan struct{})}
}

func (c *expiringCtx) Done() <-chan struct{} { return c.done }

func (c *expiringCtx) Err() error {
	select {
	case <-c.done:
		return context.DeadlineExceeded
	default:
		return nil
	}
}

func (c *expiringCtx) expire() { c.once.Do(func() { close(c.done) }) }

// An open whose first chunk request stalls at a CDN host until the caller's
// deadline passes ends that request with the deadline, not as an
// abandonment. Patch 0006 lets librespot's CDN loop keep a host out of its
// cooldown only when the first chunk failed with context.Canceled: a host
// that stalled the setup into its deadline is quarantined, as before 0006.
// A host the loop asks after that fails at once with context.Canceled and
// no request, so it is neither asked nor quarantined. An open the caller
// cancels, or that the bundle's retirement ends, still fails its request
// with context.Canceled: an abandonment quarantines nothing.
//
// The setup stands in for librespot's NewStream at its CDN loop: real
// chunked readers over the open's real stream client, the first host
// stalled on loopback and the next host counting what it is asked. Each case
// runs over HTTP/1.1 and over HTTP/2 (TLS), whose transports report a
// cancelled request differently (stream_cause_ddsonic.go). The server checks
// the protocol it was asked with, and an "in the body" case ends only after
// the client has the response headers.
func TestOpenDeadlineIsNotAnAbandonmentAtTheCDN(t *testing.T) {
	for _, proto := range []int{1, 2} {
		for _, stall := range []string{"before the headers", "in the body"} {
			for _, ending := range []string{"deadline", "cancel", "retirement"} {
				t.Run(fmt.Sprintf("HTTP/%d, %s, %s", proto, stall, ending), func(t *testing.T) {
					k := newPlayKit(t)
					asked, hold := make(chan struct{}), make(chan struct{})
					var once sync.Once
					var stalledProto atomic.Int32
					stalled := loopbackServer(proto, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						stalledProto.Store(int32(r.ProtoMajor))
						if stall == "in the body" {
							w.Header().Set("Content-Range", "bytes 0-9/1000000")
							w.Header().Set("Content-Length", "10")
							w.WriteHeader(http.StatusPartialContent)
							w.(http.Flusher).Flush()
						}
						once.Do(func() { close(asked) })
						select {
						case <-hold:
						case <-r.Context().Done():
						}
					}))
					t.Cleanup(func() { close(hold); stalled.CloseClientConnections(); stalled.Close() })
					var nextAsked atomic.Int32
					next := loopbackServer(proto, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						nextAsked.Add(1)
						w.WriteHeader(http.StatusServiceUnavailable)
					}))
					t.Cleanup(next.Close)
					origTransport := http.DefaultTransport
					// both hosts share httptest's certificate, so one client reaches both
					// headers is closed once the stalled host's response headers
					// reached the client: the stall is then in the body.
					headers := make(chan struct{})
					var headersOnce sync.Once
					http.DefaultTransport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
						resp, err := stalled.Client().Transport.RoundTrip(r)
						if err == nil && r.URL.Host == stalled.Listener.Addr().String() {
							headersOnce.Do(func() { close(headers) })
						}
						return resp, err
					})
					t.Cleanup(func() { http.DefaultTransport = origTransport })

					type hosts struct{ first, next error }
					worker := make(chan hosts, 1)
					k.open = func(_ *playback, _ context.Context, client *http.Client) (*librespotPlayer.Stream, error) {
						var h hosts
						_, h.first = audio.NewHttpChunkedReader(&librespot.NullLogger{}, client, stalled.URL)
						if h.first != nil && !errors.Is(h.first, context.Canceled) {
							// patch 0006: not an abandonment, so the loop goes on
							_, h.next = audio.NewHttpChunkedReader(&librespot.NullLogger{}, client, next.URL)
						}
						worker <- h
						return nil, h.first
					}

					sess := goodSession()
					b := bundleOf(sess)
					t.Cleanup(func() { // before the kit's: the worker is done with it
						sess.Close()
						within(t, "the bundle's teardown", b.gone)
					})
					ctx := newExpiringCtx()
					cancelCtx, cancel := context.WithCancel(ctx)
					defer cancel()
					open := openAsync(sess, cancelCtx)
					within(t, "the first chunk request", asked)
					if stall == "in the body" {
						within(t, "the first chunk's headers", headers)
					}
					if got := stalledProto.Load(); got != int32(proto) {
						t.Fatalf("the stalled host was asked over HTTP/%d, want HTTP/%d", got, proto)
					}

					want := context.DeadlineExceeded
					switch ending {
					case "deadline":
						ctx.expire()
					case "cancel":
						cancel()
						want = context.Canceled
					case "retirement":
						sess.Close()
						want = errSessionChanged
					}
					if o := within(t, "the open", open); !errors.Is(o.err, want) {
						t.Fatalf("the open = %v, want %v", o.err, want)
					}
					h := within(t, "the setup's CDN loop", worker)
					if h.first == nil {
						t.Fatal("the stalled first chunk request succeeded")
					}
					if ending == "deadline" {
						if errors.Is(h.first, context.Canceled) {
							t.Fatalf("DEADLINE-RED: the stalled host's request failed as an abandonment (%v): patch 0006 would not quarantine it", h.first)
						}
						if !errors.Is(h.first, context.DeadlineExceeded) {
							t.Fatalf("the stalled host's request = %v, want the deadline", h.first)
						}
						if !errors.Is(h.next, context.Canceled) {
							t.Fatalf("the next host = %v, want context.Canceled (patch 0006 stops there)", h.next)
						}
					} else {
						if !errors.Is(h.first, context.Canceled) {
							t.Fatalf("an abandoned setup's request = %v, want context.Canceled", h.first)
						}
						if h.next != nil {
							t.Fatalf("an abandoned setup asked the next host: %v", h.next)
						}
					}
					if n := nextAsked.Load(); n != 0 {
						t.Fatalf("the next host was asked %d times after the setup had ended", n)
					}
				})
			}
		}
	}
}

// loopbackServer serves handler on loopback: plain HTTP/1.1 for proto 1,
// HTTP/2 over TLS for proto 2. Its Client's transport speaks that protocol.
func loopbackServer(proto int, handler http.Handler) *httptest.Server {
	if proto == 1 {
		return httptest.NewServer(handler)
	}
	s := httptest.NewUnstartedServer(handler)
	s.EnableHTTP2 = true
	s.StartTLS()
	return s
}
