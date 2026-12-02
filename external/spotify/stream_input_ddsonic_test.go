package spotify

// ddsonic: a stream's raw input (librespot's chunked reader, Stream.Input,
// patch 0007) is closed by whoever tears the stream down: the streamer when
// the stream was accepted, the disposer when it was not. The close cancels
// the reader and joins its prefetch workers before the teardown returns.

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"

	librespot "github.com/devgianlu/go-librespot"
	"github.com/devgianlu/go-librespot/audio"
	librespotPlayer "github.com/devgianlu/go-librespot/player"
)

// finishedRequests counts the chunk requests the client has finished with:
// a request that failed, or whose body was closed. A prefetch worker
// finishes its request before it ends, so once its reader's Close has
// joined the workers, every request is counted.
type finishedRequests struct {
	base http.RoundTripper
	n    atomic.Int32
}

func (f *finishedRequests) RoundTrip(req *http.Request) (*http.Response, error) {
	resp, err := f.base.RoundTrip(req)
	if err != nil {
		f.n.Add(1)
		return nil, err
	}
	resp.Body = &finishedBody{ReadCloser: resp.Body, f: f}
	return resp, nil
}

type finishedBody struct {
	io.ReadCloser
	f    *finishedRequests
	once sync.Once
}

func (b *finishedBody) Close() error {
	err := b.ReadCloser.Close()
	b.once.Do(func() { b.f.n.Add(1) })
	return err
}

// countedInput is a stream's input that counts its closes.
type countedInput struct {
	*audio.HttpChunkedReader
	closes atomic.Int32
}

func (c *countedInput) Close() error { c.closes.Add(1); return c.HttpChunkedReader.Close() }

// inputKit is a play kit whose setup makes a real chunked reader on the
// stream client, over loopback, starts its prefetches with a first read, and
// returns it as the stream's input once its prefetch requests are held in
// their bodies.
type inputKit struct {
	*playKit
	cdn      *heldCDN
	finished *finishedRequests
	inputs   chan *countedInput
}

func newInputKit(t *testing.T) *inputKit {
	t.Helper()
	k := &inputKit{playKit: newPlayKit(t), cdn: newHeldCDN(t, "in the body"), inputs: make(chan *countedInput, 1)}
	k.finished = &finishedRequests{base: k.cdn.srv.Client().Transport}
	origTransport := http.DefaultTransport
	http.DefaultTransport = k.finished // the stream client goes to the fixture, as to the CDN
	t.Cleanup(func() { http.DefaultTransport = origTransport })
	k.open = func(_ *playback, _ context.Context, client *http.Client) (*librespotPlayer.Stream, error) {
		raw, err := audio.NewHttpChunkedReader(&librespot.NullLogger{}, client, k.cdn.srv.URL)
		if err != nil {
			return nil, err
		}
		if _, err := raw.ReadAt(make([]byte, 16), 0); err != nil {
			_ = raw.Close()
			return nil, err
		}
		if !k.cdn.awaitHeld(audio.PrefetchCount) {
			_ = raw.Close()
			return nil, errors.New("the prefetches did not arrive")
		}
		in := &countedInput{HttpChunkedReader: raw}
		k.inputs <- in
		return &librespotPlayer.Stream{Source: &closableSource{}, Input: in}, nil
	}
	return k
}

// checkInputClosed fails t unless in was closed exactly once and its workers
// were joined. Call it at once after the teardown returned: the joined
// workers had finished every request by then, with nothing waited for.
func (k *inputKit) checkInputClosed(t *testing.T, in *countedInput) {
	t.Helper()
	if n, want := k.finished.n.Load(), int32(1+audio.PrefetchCount); n != want {
		t.Errorf("%d of %d chunk requests finished when the teardown returned: the reader's workers were not joined", n, want)
	}
	if n := in.closes.Load(); n != 1 {
		t.Errorf("the input was closed %d times, want once", n)
	}
	if _, err := in.ReadAt(make([]byte, 16), 0); !errors.Is(err, net.ErrClosed) {
		t.Errorf("a read of the input after the teardown = %v, want net.ErrClosed: the reader is still open", err)
	}
	k.cdn.checkHeldEnded(t)
	k.cdn.checkNoRetry(t, 1+audio.PrefetchCount)
}

// An accepted stream's input is closed by the streamer's Close, once, after
// its I/O was cancelled; its workers are joined before Close returns.
func TestAcceptedStreamClosesItsInput(t *testing.T) {
	k := newInputKit(t)
	sess := goodSession()
	b := bundleOf(sess)
	o := within(t, "the open", openAsync(sess, context.Background()))
	if o.err != nil {
		t.Fatal(o.err)
	}
	in := <-k.inputs
	t.Cleanup(func() { o.cancel(); _ = in.HttpChunkedReader.Close() })
	st := newSpotifyStreamer(o.stream, o.cancel)

	returnsPromptly(t, "the streamer's Close", func() { _ = st.Close() })
	k.checkInputClosed(t, in)
	returnsPromptly(t, "a second Close", func() { _ = st.Close() })
	if n := in.closes.Load(); n != 1 {
		t.Errorf("after a second Close the input was closed %d times, want once", n)
	}
	sess.Close()
	within(t, "the bundle's teardown", b.gone)
}

// A stream that is never accepted has its input closed by its disposer. The
// caller disposes it when the result was published first, before the open
// returns. When the caller gave up first, the open returns first and the
// worker disposes it afterwards, before the bundle's teardown completes. The
// open returns its own outcome either way.
func TestUnacceptedStreamClosesItsInput(t *testing.T) {
	for _, tc := range []struct {
		name  string
		point string
		end   func(sess *Session, cancel context.CancelFunc)
		want  error
	}{
		{"the caller stopped asking", "caller-before-accept", func(_ *Session, cancel context.CancelFunc) { cancel() }, context.Canceled},
		{"the session was closed", "caller-before-accept", func(sess *Session, _ context.CancelFunc) { sess.Close() }, errSessionChanged},
		{"the caller gave up first", "worker-before-publish", func(_ *Session, cancel context.CancelFunc) { cancel() }, context.Canceled},
	} {
		t.Run(tc.name, func(t *testing.T) {
			k := newInputKit(t)
			sess := goodSession()
			b := bundleOf(sess)
			reached, release := hookAt(tc.point)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			opened := openAsync(sess, ctx)
			within(t, "the hook", reached)
			in := <-k.inputs
			t.Cleanup(func() { _ = in.HttpChunkedReader.Close() })
			tc.end(sess, cancel)
			if tc.point == "worker-before-publish" {
				// the caller returns first; the worker then disposes
				o := within(t, "the open", opened)
				release()
				if !errors.Is(o.err, tc.want) || o.stream != nil {
					t.Fatalf("the open = %v, %v; want %v and no stream", o.stream, o.err, tc.want)
				}
				sess.Close()
				within(t, "the bundle's teardown", b.gone) // after its worker returned
			} else {
				release()
				o := within(t, "the open", opened)
				if !errors.Is(o.err, tc.want) || o.stream != nil {
					t.Fatalf("the open = %v, %v; want %v and no stream", o.stream, o.err, tc.want)
				}
			}
			k.checkInputClosed(t, in)
			sess.Close()
			within(t, "the bundle's teardown", b.gone)
		})
	}
}
