package model

// ddsonic (#330): a playback or startup failure shows one short line naming
// its source and the reason; the full error goes to the log file. Feedback
// shown after an error, from the existing status line, shows over it until
// that feedback expires; the error then shows again, as it still holds.

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"syscall"

	"github.com/bjarneo/cliamp/applog"
	"github.com/bjarneo/cliamp/external/radio"
	"github.com/bjarneo/cliamp/internal/pageretired"
	"github.com/bjarneo/cliamp/internal/ytretired"
	"github.com/bjarneo/cliamp/player"
	"github.com/bjarneo/cliamp/playlist"
)

// shortError is an error shown by its summary. Unwrap keeps the full error
// for errors.Is; the log has its text.
type shortError struct {
	summary string
	err     error
}

func (e *shortError) Error() string { return e.summary }
func (e *shortError) Unwrap() error { return e.err }

// newShortError logs err in full and returns it shown as summary.
func newShortError(summary string, err error) error {
	applog.Error("%s: %v", summary, err)
	return &shortError{summary: summary, err: err}
}

// playbackFailure is how a track that could not start shows: a station by
// name and the reason it could not be reached, a provider's track as before,
// anything else by name and reason.
func (m *Model) playbackFailure(track playlist.Track, err error) error {
	name := track.DisplayName()
	switch {
	case errors.Is(err, ytretired.ErrRetired):
		return newShortError(fmt.Sprintf("Couldn't play %s: %v", name, ytretired.ErrRetired), err)
	case errors.Is(err, pageretired.ErrRetired):
		return newShortError(fmt.Sprintf("Couldn't play %s: %v", name, pageretired.ErrRetired), err)
	case m.isCustomStreamURI(track.Path):
		return newShortError(fmt.Sprintf("Couldn't play %s — track is gated, restricted, or unavailable", name), err)
	case errors.As(err, new(*player.FFmpegURLError)):
		// FFmpeg opened the URL itself (HLS): the origin may be down or
		// serve no audio, and nothing says which. What to check, not why.
		return newShortError(fmt.Sprintf("Couldn't open %s: check the connection or address", name), err)
	case errors.As(err, new(*player.FFmpegError)):
		// FFmpeg's message echoes its input, a path or a signed URL: the log
		// has it, the line says what failed.
		what := "file"
		if track.Stream {
			what = "stream"
		}
		return newShortError(fmt.Sprintf("Couldn't decode %s: unsupported or damaged %s", name, what), err)
	case m.currentPlaybackIsLive(track):
		return newShortError(fmt.Sprintf("Couldn't reach %s: %s", name, errorReason(err)), err)
	}
	return newShortError(fmt.Sprintf("Couldn't play %s: %s", name, errorReason(err)), err)
}

// remoteFailure is the error a failed start URL resolution shows. The
// cliamp radio channels a launch starts with say so briefly, by the name
// the library lists them under; anything else shows as before.
func remoteFailure(urls []string, err error) error {
	if len(urls) == 1 && urls[0] == radio.BuiltinURL {
		return newShortError("Couldn't load CLIAMP Radio: "+errorReason(err), err)
	}
	return err
}

// errorReason is the innermost cause of err: "connection refused", "no
// such host", a storage stop, a native decoder's own message. FFmpeg's
// failures are told apart before this (playbackFailure).
func errorReason(err error) string {
	var dns *net.DNSError
	if errors.As(err, &dns) && dns.Err != "" {
		return dns.Err
	}
	for {
		next := errors.Unwrap(err)
		if next == nil {
			return err.Error()
		}
		err = next
	}
}

// orderFeedback records whether the status line changed after the error
// shown, so the newer one shows. errBefore and statusBefore are as they
// were before the message.
func (m *Model) orderFeedback(errBefore error, statusBefore statusMsg) {
	switch {
	case !sameError(m.err, errBefore):
		m.errBehind = false
	case m.err != nil && m.status != statusBefore && m.status.text != "":
		m.errBehind = true
	}
}

// sameError reports whether a and b are the same error value. Errors whose
// type cannot be compared count as different, so a new error shows.
func sameError(a, b error) (same bool) {
	defer func() {
		if recover() != nil {
			same = false
		}
	}()
	return a == b
}

// lateFailure is how a failure after playback began shows: the current
// track's terminal decoder error, or the error a gapless transition carries
// for the track it left. The line names the track and says what failed;
// FFmpeg's message, which echoes a path or a signed URL, and any other free
// text stays off it (lateReason). It
// writes nothing to the log: the error itself is unchanged underneath, for
// errors.Is and for whatever logs it elsewhere.
func lateFailure(track playlist.Track, err error) error {
	var reason string
	var stop interface {
		error
		TemporaryStorageStop()
	}
	switch {
	case errors.As(err, &stop):
		// A storage stop (F14) is its own summary, cause included.
		reason = stop.Error()
	case errors.As(err, new(*player.FFmpegURLError)):
		reason = "stream stopped, check the connection or address"
	case errors.As(err, new(*player.FFmpegError)):
		reason = "decoding stopped, unsupported or damaged " + lateSource(track)
	default:
		reason = lateReason(track, err)
	}
	if name := track.DisplayName(); name != "" {
		reason = name + ": " + reason
	}
	return &shortError{summary: reason, err: err}
}

// lateSource is what a late failure stopped: the file or the stream.
func lateSource(track playlist.Track) string {
	if track.Stream {
		return "stream"
	}
	return "file"
}

// lateReason is a late failure's reason when only a typed cause names it: a
// system error, a DNS failure, a timeout or a cut-off stream, none of which
// carries a path or a URL. Anything else is free text from a decoder or a
// wrapper, which may embed its source's path or signed URL (the MP3 decoder
// flattens its file's read error, path included): the line then says what
// stopped, not why.
func lateReason(track playlist.Track, err error) string {
	var dns *net.DNSError
	var errno syscall.Errno
	switch {
	case errors.As(err, &dns) && dns.Err != "":
		return dns.Err
	case errors.As(err, &errno):
		return errno.Error()
	case errors.Is(err, os.ErrDeadlineExceeded):
		return os.ErrDeadlineExceeded.Error()
	case errors.Is(err, io.ErrUnexpectedEOF):
		return io.ErrUnexpectedEOF.Error()
	}
	return "playback stopped, unreadable or damaged " + lateSource(track)
}

// showLate keeps the error shown for err when it already is, so a failure
// that persists across ticks stays the same value and newer feedback keeps
// its place over it (orderFeedback).
func (m *Model) showLate(track playlist.Track, err error) error {
	if shown, ok := m.err.(*shortError); ok && sameError(shown.err, err) {
		return shown
	}
	return lateFailure(track, err)
}
