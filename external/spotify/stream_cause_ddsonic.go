package spotify

// ddsonic: a chunk request that the stream's end interrupted fails with the
// reason the stream ended.
//
// An open ends its stream with context.DeadlineExceeded as the cause when the
// caller's deadline passed first, and with context.Canceled otherwise
// (openHandle). Patch 0004 quarantines a CDN host whose first chunk failed
// unless the error is context.Canceled. Go's HTTP/1.1 transport fails an
// in-flight request with context.Cause of its context, but its HTTP/2
// transport fails it with ctx.Err(), which is context.Canceled whatever the
// cause. Without this, a host that stalled a setup into its deadline over
// HTTP/2 would look abandoned and would never be quarantined.
//
// streamCause therefore swaps a context.Canceled error for the stream's own
// cause. It does so only when the stream has ended and that cause is not
// itself context.Canceled. Every other error is returned as it is: a cancel,
// a retirement, a closed stream and a real failure keep their errors.

import (
	"context"
	"errors"
	"fmt"
	"io"
)

// streamCause is err, unless the stream ended with a cause other than
// context.Canceled and err reports context.Canceled: then it is that cause.
func (t streamContextTransport) streamCause(err error) error {
	if err == nil || t.ctx.Err() == nil || !errors.Is(err, context.Canceled) {
		return err
	}
	cause := context.Cause(t.ctx)
	if errors.Is(cause, context.Canceled) {
		return err
	}
	return fmt.Errorf("%w (reported as %v)", cause, err)
}

// causeBody is a chunk response's body, whose read errors are streamCause's.
type causeBody struct {
	io.ReadCloser
	t streamContextTransport
}

func (b causeBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	return n, b.t.streamCause(err)
}
