package spotify

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	librespot "github.com/devgianlu/go-librespot"
	"github.com/devgianlu/go-librespot/audio"
	librespotPlayer "github.com/devgianlu/go-librespot/player"
)

// heldCDN answers a four-chunk track on loopback, as the CDN does: chunk 0
// at once, every other chunk held, before its headers or in its body, until
// the client ends the request. It records every request.
type heldCDN struct {
	srv    *httptest.Server
	inBody bool

	mu      sync.Mutex
	reqs    []*cdnRequest
	arrived chan struct{} // one per held request
}

type cdnRequest struct {
	rng   string
	ended chan struct{} // closed when the client ended a held request
}

const heldTrackSize = 4 * audio.DefaultChunkSize

func newHeldCDN(t *testing.T, stall string) *heldCDN {
	t.Helper()
	f := &heldCDN{inBody: stall == "in the body", arrived: make(chan struct{}, 16)}
	gone := make(chan struct{})
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rng := r.Header.Get("Range")
		first, last, ok := parseRange(rng)
		if !ok {
			http.Error(w, "bad range", http.StatusBadRequest)
			return
		}
		rec := &cdnRequest{rng: rng, ended: make(chan struct{})}
		f.mu.Lock()
		f.reqs = append(f.reqs, rec)
		f.mu.Unlock()
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", first, last, heldTrackSize))
		w.Header().Set("Content-Length", strconv.Itoa(last-first+1))
		if first == 0 {
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(make([]byte, last-first+1))
			return
		}
		if f.inBody {
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(make([]byte, 16))
			w.(http.Flusher).Flush()
		}
		f.arrived <- struct{}{}
		select {
		case <-r.Context().Done():
			close(rec.ended)
		case <-gone:
		}
	}))
	t.Cleanup(func() { close(gone); f.srv.CloseClientConnections(); f.srv.Close() })
	return f
}

func parseRange(h string) (first, last int, ok bool) {
	a, b, ok := strings.Cut(strings.TrimPrefix(h, "bytes="), "-")
	if !ok {
		return 0, 0, false
	}
	first, err1 := strconv.Atoi(a)
	last, err2 := strconv.Atoi(b)
	return first, last, err1 == nil && err2 == nil && first <= last
}

// awaitHeld waits for n held requests to arrive, and reports whether they did.
func (f *heldCDN) awaitHeld(n int) bool {
	for range n {
		select {
		case <-f.arrived:
		case <-time.After(5 * time.Second):
			return false
		}
	}
	return true
}

// held is the requests that were held, in arrival order.
func (f *heldCDN) held() []*cdnRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*cdnRequest
	for _, r := range f.reqs {
		if !strings.HasPrefix(r.rng, "bytes=0-") {
			out = append(out, r)
		}
	}
	return out
}

// requests is how many requests arrived, and the most any one range got.
func (f *heldCDN) requests() (n, most int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	by := map[string]int{}
	for _, r := range f.reqs {
		by[r.rng]++
		most = max(most, by[r.rng])
	}
	return len(f.reqs), most
}

// checkHeldEnded fails t unless every held request was ended by the client
// within promptly.
func (f *heldCDN) checkHeldEnded(t *testing.T) {
	t.Helper()
	held := f.held()
	if len(held) == 0 {
		t.Fatal("no request was held")
	}
	for _, r := range held {
		select {
		case <-r.ended:
		case <-time.After(promptly):
			t.Errorf("the held request %s was not ended by the client", r.rng)
		}
	}
}

// checkNoRetry fails t if a range was requested twice, or if a request
// arrived after the reader and the stream were both done with.
func (f *heldCDN) checkNoRetry(t *testing.T, want int) {
	t.Helper()
	time.Sleep(50 * time.Millisecond) // a late retry would have been sent by now
	if n, most := f.requests(); n != want || most != 1 {
		t.Errorf("%d requests, at most %d per range; want %d, each range once: a request was sent again", n, most, want)
	}
}

// returnsPromptly runs fn and fails t unless it returns within promptly.
func returnsPromptly(t *testing.T, what string, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { fn(); close(done) }()
	select {
	case <-done:
	case <-time.After(promptly):
		t.Fatalf("%s did not return within %v", what, promptly)
	}
}

// A stream's chunk requests end with librespot's reader or with the stream,
// whichever is done first, on the stream client NewStream makes: a Close of
// the reader no longer waits for the stream to be cancelled. In either order
// a waiting read ends with net.ErrClosed, the reader's workers are joined
// and nothing is sent again.
func TestStreamRequestsEndWithTheReaderOrTheStream(t *testing.T) {
	for _, stall := range []string{"before the headers", "in the body"} {
		for _, first := range []string{"the reader", "the stream"} {
			t.Run(stall+", "+first+" first", func(t *testing.T) {
				f := newHeldCDN(t, stall)
				streamCtx, cancelStream := context.WithCancel(context.Background())
				t.Cleanup(cancelStream)
				r, err := audio.NewHttpChunkedReader(&librespot.NullLogger{}, newSpotifyStreamHTTPClient(streamCtx, f.srv.Client().Transport), f.srv.URL)
				if err != nil {
					t.Fatal(err)
				}
				// The stream first: a failed test does not wait on the reader.
				t.Cleanup(func() { cancelStream(); _ = r.Close() })
				// The decoder's first read: chunk 0 is there, and the reader
				// prefetches the next ones, which are held.
				if _, err := r.ReadAt(make([]byte, 16), 0); err != nil {
					t.Fatal(err)
				}
				if !f.awaitHeld(audio.PrefetchCount) {
					t.Fatal("the prefetches did not arrive")
				}
				read := make(chan error, 1)
				go func() {
					_, err := r.ReadAt(make([]byte, 16), audio.DefaultChunkSize)
					read <- err
				}()
				time.Sleep(20 * time.Millisecond) // the read waits for chunk 1's prefetch

				if first == "the reader" {
					returnsPromptly(t, "the reader's Close, with the stream live", func() { _ = r.Close() })
					f.checkHeldEnded(t)
					if streamCtx.Err() != nil {
						t.Fatal("the reader's Close ended the stream")
					}
				} else {
					cancelStream()
					f.checkHeldEnded(t)
				}
				select {
				case err := <-read:
					if !errors.Is(err, net.ErrClosed) {
						t.Errorf("the waiting read = %v, want net.ErrClosed", err)
					}
				case <-time.After(promptly):
					t.Fatal("the waiting read did not end")
				}
				if first == "the reader" {
					cancelStream()
				} else {
					returnsPromptly(t, "the reader's Close, after the stream", func() { _ = r.Close() })
				}
				f.checkNoRetry(t, 1+audio.PrefetchCount)
			})
		}
	}
}

// sdkKey marks the context librespot's reader sends a request with.
type sdkKey struct{}

// sdkRequest is a chunk request as librespot's reader makes it, on a context
// of its own that the returned cancel ends.
func sdkRequest(t *testing.T) (*http.Request, context.CancelFunc) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.WithValue(context.Background(), sdkKey{}, "reader"))
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://cdn.example/audio", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Range", "bytes=524288-1048575")
	req.Header.Set("User-Agent", librespot.UserAgent())
	return req, cancel
}

// blockingBody is a body whose read waits for its request's context, and
// then fails with that context's error, as net/http's does.
type blockingBody struct{ ctx context.Context }

func (b blockingBody) Read([]byte) (int, error) { <-b.ctx.Done(); return 0, b.ctx.Err() }
func (b blockingBody) Close() error             { return nil }

type failingBody struct{ err error }

func (b failingBody) Read([]byte) (int, error) { return 0, b.err }
func (b failingBody) Close() error             { return nil }

// The transport's errors mean what they meant: net.ErrClosed only for a
// stream that has ended, and every other error, at the headers or in the
// body, librespot's own cancel included, as it is. The request that is sent
// is librespot's, on librespot's context, and that context is released when
// the request is done with.
func TestStreamTransportKeepsItsClassification(t *testing.T) {
	errUnreachable := errors.New("dial tcp: connect: network is unreachable")
	errTruncated := errors.New("unexpected EOF in a chunk body")
	errStreamGone := errors.New("the stream was closed")
	type sent struct {
		req *http.Request
		ctx context.Context
	}
	// transport is the stream transport over base, on a stream that the
	// returned cancel ends with errStreamGone; sends delivers each request
	// base got.
	transport := func(t *testing.T, base func(*http.Request) (*http.Response, error)) (http.RoundTripper, func(), chan sent) {
		streamCtx, cancel := context.WithCancelCause(context.Background())
		t.Cleanup(func() { cancel(nil) })
		sends := make(chan sent, 4)
		rt := newSpotifyStreamHTTPClient(streamCtx, roundTripFunc(func(req *http.Request) (*http.Response, error) {
			sends <- sent{req, req.Context()}
			return base(req)
		})).Transport
		return rt, func() { cancel(errStreamGone) }, sends
	}
	waitForCtx := func(req *http.Request) (*http.Response, error) {
		<-req.Context().Done()
		return nil, req.Context().Err()
	}
	blockedBody := func(req *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusPartialContent, Body: blockingBody{req.Context()}, Request: req}, nil
	}
	headersAt := func(t *testing.T, rt http.RoundTripper, req *http.Request) chan error {
		out := make(chan error, 1)
		go func() {
			resp, err := rt.RoundTrip(req)
			if err == nil {
				resp.Body.Close()
			}
			out <- err
		}()
		return out
	}

	t.Run("the request sent is librespot's", func(t *testing.T) {
		rt, _, sends := transport(t, func(req *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusPartialContent, Body: http.NoBody, Request: req}, nil
		})
		req, _ := sdkRequest(t)
		resp, err := rt.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		s := <-sends
		if s.req.Method != req.Method || s.req.URL.String() != req.URL.String() ||
			s.req.Header.Get("Range") != req.Header.Get("Range") || s.req.Header.Get("User-Agent") != librespot.UserAgent() {
			t.Errorf("sent %s %s %v, want librespot's %s %s %v", s.req.Method, s.req.URL, s.req.Header, req.Method, req.URL, req.Header)
		}
		if s.ctx.Value(sdkKey{}) != "reader" {
			t.Error("the request was not sent on librespot's context")
		}
		if s.ctx.Err() != nil {
			t.Error("the request's context ended before its body was closed")
		}
		resp.Body.Close()
		if s.ctx.Err() == nil {
			t.Error("closing the body did not release the request's context")
		}
	})
	t.Run("a live stream's error at the headers is returned as it is", func(t *testing.T) {
		rt, _, sends := transport(t, func(*http.Request) (*http.Response, error) { return nil, errUnreachable })
		req, _ := sdkRequest(t)
		_, err := rt.RoundTrip(req)
		if err != errUnreachable {
			t.Errorf("error = %v, want the network's own, unwrapped", err)
		}
		if s := <-sends; s.ctx.Err() == nil {
			t.Error("a failed send did not release its context")
		}
	})
	t.Run("an ended stream's request is not sent", func(t *testing.T) {
		rt, endStream, sends := transport(t, func(*http.Request) (*http.Response, error) { return nil, errUnreachable })
		endStream()
		req, _ := sdkRequest(t)
		_, err := rt.RoundTrip(req)
		if !errors.Is(err, net.ErrClosed) || !errors.Is(err, context.Canceled) {
			t.Errorf("error = %v, want net.ErrClosed with the stream's context error", err)
		}
		if len(sends) != 0 {
			t.Error("the request of an ended stream was sent")
		}
	})
	t.Run("the stream ending before the headers is net.ErrClosed", func(t *testing.T) {
		rt, endStream, sends := transport(t, waitForCtx)
		req, _ := sdkRequest(t)
		out := headersAt(t, rt, req)
		s := within(t, "the send", sends)
		endStream()
		err := within(t, "the request to end", out)
		// #81: a cancellation reports the stream's own cause (streamCause).
		if !errors.Is(err, net.ErrClosed) || !errors.Is(err, errStreamGone) {
			t.Errorf("error = %v, want net.ErrClosed with the stream's cause", err)
		}
		if c := context.Cause(s.ctx); c != errStreamGone {
			t.Errorf("the request's cause = %v, want the stream's", c)
		}
	})
	t.Run("librespot's own cancel before the headers is its own", func(t *testing.T) {
		rt, _, sends := transport(t, waitForCtx)
		req, cancelReader := sdkRequest(t)
		out := headersAt(t, rt, req)
		within(t, "the send", sends)
		cancelReader()
		err := within(t, "the request to end", out)
		if !errors.Is(err, context.Canceled) || errors.Is(err, net.ErrClosed) {
			t.Errorf("error = %v, want librespot's context error, not net.ErrClosed: its reader classifies its own Close", err)
		}
	})
	t.Run("a live stream's error in the body is returned as it is", func(t *testing.T) {
		rt, _, _ := transport(t, func(req *http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusPartialContent, Body: failingBody{errTruncated}, Request: req}, nil
		})
		req, _ := sdkRequest(t)
		resp, err := rt.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if _, err := io.ReadAll(resp.Body); err != errTruncated {
			t.Errorf("body error = %v, want the body's own, unwrapped", err)
		}
	})
	for _, ender := range []string{"the stream", "librespot's reader"} {
		t.Run(ender+" ending in the body ends the read", func(t *testing.T) {
			rt, endStream, sends := transport(t, blockedBody)
			req, cancelReader := sdkRequest(t)
			resp, err := rt.RoundTrip(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			s := <-sends
			read := make(chan error, 1)
			go func() { _, err := io.ReadAll(resp.Body); read <- err }()
			if ender == "the stream" {
				endStream()
			} else {
				cancelReader()
			}
			select {
			case err := <-read:
				// As before: a body's read error is not net.ErrClosed, and
				// librespot's reader does not retry a body. #81: the stream's
				// ending reports its cause (streamCause); librespot's own is
				// its context error as it is.
				want := context.Canceled
				if ender == "the stream" {
					want = errStreamGone
				}
				if !errors.Is(err, want) || errors.Is(err, net.ErrClosed) {
					t.Errorf("body error = %v, want %v, not net.ErrClosed", err, want)
				}
			case <-time.After(promptly):
				t.Fatal("the read did not end")
			}
			if ender == "the stream" && context.Cause(s.ctx) != errStreamGone {
				t.Errorf("the request's cause = %v, want the stream's", context.Cause(s.ctx))
			}
		})
	}
}

// Every request of one stream names that stream (streamKey), though each is
// sent on a context of its own; another stream's requests name another. The
// SDK contract's composed gate attributes chunk requests by it.
func TestStreamRequestsNameTheirStream(t *testing.T) {
	var mu sync.Mutex
	var sent []context.Context
	base := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		mu.Lock()
		sent = append(sent, req.Context())
		mu.Unlock()
		return &http.Response{StatusCode: http.StatusPartialContent, Body: http.NoBody, Request: req}, nil
	})
	streamA, cancelA := context.WithCancel(context.Background())
	defer cancelA()
	streamB, cancelB := context.WithCancel(context.Background())
	defer cancelB()
	a := newSpotifyStreamHTTPClient(streamA, base).Transport
	b := newSpotifyStreamHTTPClient(streamB, base).Transport
	for _, rt := range []http.RoundTripper{a, a, b} {
		req, _ := sdkRequest(t)
		resp, err := rt.RoundTrip(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	if len(sent) != 3 {
		t.Fatalf("%d requests sent, want 3", len(sent))
	}
	if sent[0] == sent[1] {
		t.Error("two requests of one stream were sent on one context, want one each")
	}
	if got := sent[0].Value(streamKey{}); got != streamA {
		t.Errorf("the first request names stream %v, want its own", got)
	}
	if got := sent[1].Value(streamKey{}); got != streamA {
		t.Errorf("the second request of the same stream names stream %v, want its own", got)
	}
	if got := sent[2].Value(streamKey{}); got != streamB || got == streamA {
		t.Errorf("another stream's request names stream %v, want the other stream", got)
	}
}

// The production route of a reader closed before ddsonic has the stream:
// librespot's Player.NewStream closes the reader it made when a later step of
// the setup fails (its streamHandedOff defer). Through Session.NewStream and
// the stream client it makes, that Close now ends the reader's held
// prefetches at once, and the open fails with the setup's own error, as an
// origin error, long before the caller's deadline.
func TestOpenFailingAfterItsReaderFailsAtOnce(t *testing.T) {
	k := newPlayKit(t)
	f := newHeldCDN(t, "before the headers")
	origTransport := http.DefaultTransport
	http.DefaultTransport = f.srv.Client().Transport // the stream client goes to the fixture, as to the CDN
	t.Cleanup(func() { http.DefaultTransport = origTransport })

	errDecoder := errors.New("synthetic decoder setup failure")
	closeTook := make(chan time.Duration, 1)
	k.open = func(_ *playback, _ context.Context, client *http.Client) (*librespotPlayer.Stream, error) {
		raw, err := audio.NewHttpChunkedReader(&librespot.NullLogger{}, client, f.srv.URL)
		if err != nil {
			return nil, err
		}
		// As librespot's setup: the reader is closed when the setup fails
		// before it is handed to a Stream.
		defer func() {
			start := time.Now()
			_ = raw.Close()
			closeTook <- time.Since(start)
		}()
		// The decoder's first read, which starts the prefetches.
		if _, err := raw.ReadAt(make([]byte, 16), 0); err != nil {
			return nil, err
		}
		if !f.awaitHeld(audio.PrefetchCount) {
			return nil, errors.New("the prefetches did not arrive")
		}
		return nil, errDecoder
	}
	sess := goodSession()
	b := bundleOf(sess)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	start := time.Now()
	o := within(t, "the open", openAsync(sess, ctx))
	var oe *originError
	if !errors.Is(o.err, errDecoder) || !errors.As(o.err, &oe) || oe.origin != b {
		t.Fatalf("the open = %v, want the setup's own error as an origin error on the bundle", o.err)
	}
	if took := time.Since(start); took > promptly {
		t.Errorf("the open took %v, want at once", took)
	}
	if took := <-closeTook; took > promptly {
		t.Errorf("librespot's Close of the reader took %v, want at once", took)
	}
	f.checkHeldEnded(t)
	f.checkNoRetry(t, 1+audio.PrefetchCount)
	sess.Close()
	within(t, "the bundle's teardown", b.gone)
}

// An accepted stream, through Session.NewStream and the streamer: the
// streamer's Close ends the stream's requests, and a Close of librespot's
// reader joins its workers at once, in either order. The stream here
// carries no Input, so the test closes the reader, standing in for its owner
// (the streamer closes a stream's Input: TestAcceptedStreamClosesItsInput).
func TestAcceptedStreamEndsInEitherOrder(t *testing.T) {
	for _, first := range []string{"the streamer", "the reader"} {
		t.Run(first+" closed first", func(t *testing.T) {
			k := newPlayKit(t)
			f := newHeldCDN(t, "in the body")
			origTransport := http.DefaultTransport
			http.DefaultTransport = f.srv.Client().Transport
			t.Cleanup(func() { http.DefaultTransport = origTransport })

			raws := make(chan *audio.HttpChunkedReader, 1)
			k.open = func(_ *playback, _ context.Context, client *http.Client) (*librespotPlayer.Stream, error) {
				raw, err := audio.NewHttpChunkedReader(&librespot.NullLogger{}, client, f.srv.URL)
				if err != nil {
					return nil, err
				}
				if _, err := raw.ReadAt(make([]byte, 16), 0); err != nil {
					_ = raw.Close()
					return nil, err
				}
				raws <- raw
				return &librespotPlayer.Stream{Source: &closableSource{}}, nil
			}
			sess := goodSession()
			b := bundleOf(sess)
			o := within(t, "the open", openAsync(sess, context.Background()))
			if o.err != nil {
				t.Fatal(o.err)
			}
			raw := <-raws
			// The stream first: a failed test does not wait on the reader.
			t.Cleanup(func() { o.cancel(); _ = raw.Close() })
			if !f.awaitHeld(audio.PrefetchCount) {
				t.Fatal("the prefetches did not arrive")
			}
			st := newSpotifyStreamer(o.stream, o.cancel)

			if first == "the streamer" {
				returnsPromptly(t, "the streamer's Close", func() { _ = st.Close() })
				f.checkHeldEnded(t)
				returnsPromptly(t, "the reader's Close", func() { _ = raw.Close() })
			} else {
				returnsPromptly(t, "the reader's Close, with the stream live", func() { _ = raw.Close() })
				f.checkHeldEnded(t)
				returnsPromptly(t, "the streamer's Close", func() { _ = st.Close() })
			}
			f.checkNoRetry(t, 1+audio.PrefetchCount)
			sess.Close()
			within(t, "the bundle's teardown", b.gone)
		})
	}
}
