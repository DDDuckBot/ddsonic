package spotify

// ddsonic: a stream's chunk requests end with the stream or with librespot's
// reader, whichever ends first.
//
// librespot's chunk reader sends every request with a context of its own,
// and its Close cancels that context, then waits for its prefetch workers.
// The stream's transport used to send with the stream's context in its
// place, so a request in flight ignored the reader's Close: a Close waited
// for the stream to be cancelled. librespot closes the reader itself when a
// stream setup fails after the reader was made, before ddsonic has the
// stream; that wait then lasted until the caller's deadline, and the open
// failed with the deadline instead of its own error.
//
// The request now runs on librespot's context, ended also when the stream's
// ends. What an error means is unchanged:
//   - a request of a stream that has ended fails with net.ErrClosed, the one
//     error librespot's chunk reader does not retry, wrapped around the
//     stream's error and the request's own, which reports the stream's cause
//     in place of context.Canceled (streamCause, stream_cause_ddsonic.go);
//   - every other error, librespot's own cancel included, is returned as it
//     is: librespot tells its own Close apart (HttpChunkedReader.closeErr),
//     and retries the rest as it always did;
//   - a body is read on the same context, which lasts until the body is
//     closed; its read errors are returned as they are, except that a
//     cancellation reports the stream's cause (streamCause).
//
// Each request's context is its own, so it no longer names its stream; the
// stream's context is kept in it as a value (streamKey) instead. The SDK
// contract's composed gate attributes chunk requests to their stream by it.

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
)

// roundTripBoth sends req on its own context, ended also when the stream's
// ends (streamContextTransport.RoundTrip).
func (t streamContextTransport) roundTripBoth(req *http.Request) (*http.Response, error) {
	if err := t.ctx.Err(); err != nil {
		return nil, streamClosed(err)
	}
	ctx, cancel := context.WithCancelCause(context.WithValue(req.Context(), streamKey{}, t.ctx))
	stop := context.AfterFunc(t.ctx, func() { cancel(context.Cause(t.ctx)) })
	release := func() {
		stop()
		cancel(nil)
	}
	resp, err := t.base.RoundTrip(req.Clone(ctx))
	if err != nil {
		release()
		if t.ctx.Err() != nil {
			return nil, streamClosed(t.streamCause(err))
		}
		return nil, err
	}
	if resp.Body == nil {
		release()
		return resp, nil
	}
	resp.Body = &streamBody{ReadCloser: causeBody{ReadCloser: resp.Body, t: t}, release: release}
	return resp, nil
}

// streamKey is the context key of a chunk request's stream: its value is
// the stream's context, the same for every request of one stream.
type streamKey struct{}

// streamClosed is the error of a request whose stream has ended.
func streamClosed(err error) error {
	return fmt.Errorf("spotify: stream closed: %w: %w", net.ErrClosed, err)
}

// streamBody is a chunk response's body. Its request's context governs the
// read, so it is released when the body is closed, not when the headers
// arrive.
type streamBody struct {
	io.ReadCloser
	once    sync.Once
	release func()
}

func (b *streamBody) Close() error {
	err := b.ReadCloser.Close()
	b.once.Do(b.release)
	return err
}
