package model

// ddsonic (#330): a failure after playback began — the current track's
// terminal decoder error, or the error a gapless transition carries for the
// track it left — shows as a short line naming the track and what failed,
// like a start failure. FFmpeg's message, the source path or URL, and the
// exit status stay off the screen. These sinks write no log line of their own.

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/player"
	"github.com/bjarneo/cliamp/playlist"
)

// Synthetic sources whose paths and URLs must not show.
var (
	lateFile    = playlist.Track{Artist: "Band", Title: "Broken Tune", Path: "/home/listener/private/Broken Tune.m4a", DurationSecs: 180}
	lateStation = playlist.Track{Title: "Coastal HLS", Path: "https://user:secret@stream.example.invalid/live.m3u8?sig=TOKEN", Stream: true, Realtime: true}
)

// lateLeaks are the raw parts of a synthetic FFmpeg failure.
var lateLeaks = []string{"/home/", "private", ".m4a", "secret", "TOKEN", "example.invalid", ".m3u8", "exit status", "Invalid data", "ffmpeg", "tcp"}

func requireNoLeak(t *testing.T, where, text string) {
	t.Helper()
	for _, leak := range lateLeaks {
		if strings.Contains(text, leak) {
			t.Errorf("%s = %q shows %q", where, text, leak)
		}
	}
}

// The current track's terminal FFmpeg error shows by the track's name and
// what failed, without FFmpeg's message or the file's path.
func TestTerminalDecoderErrorShowsAShortLine(t *testing.T) {
	r := newGaplessRig(t, lateFile)
	r.m.layout = frameLayout{panelWidth: 120}
	r.m.setPlaybackTrack(lateFile)
	r.engine.streamErr = ffmpegFailure(t, lateFile.Path)

	r.tick()

	line := transientLine(r.m)
	if want := "ERR: Band - Broken Tune: decoding stopped, unsupported or damaged file"; !strings.Contains(line, want) {
		t.Errorf("error line = %q, want %q", line, want)
	}
	requireNoLeak(t, "error line", line)
}

// The error a gapless transition carries for the track it left shows under
// that track's name, short, while the next track plays; the queue, the
// report and errors.Is see the full error as before.
func TestGaplessOutgoingDecoderErrorShowsAShortLine(t *testing.T) {
	for _, tc := range []struct {
		name  string
		track playlist.Track
		err   func(*testing.T, string) error
		want  string
	}{
		{"file", lateFile, ffmpegFailure, "ERR: Band - Broken Tune: decoding stopped, unsupported or damaged file"},
		{"HLS station", lateStation, hlsOriginFailure, "ERR: Coastal HLS: stream stopped, check the connection or address"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newGaplessRig(t, tc.track, nextTrack)
			r.m.layout = frameLayout{panelWidth: 120}
			cause := tc.err(t, tc.track.Path)
			r.engine.gaplessAdvanced = true
			r.engine.lastPlayedFinished = player.FinishedTrack{Path: tc.track.Path, Elapsed: 10 * time.Second, Duration: 180 * time.Second, Err: cause}

			r.tick()

			if got := r.m.playlist.Index(); got != 1 {
				t.Fatalf("playlist index = %d, want the gapless advance to 1", got)
			}
			if !errors.Is(r.m.err, cause) {
				t.Errorf("shown error = %v, want the outgoing track's error underneath", r.m.err)
			}
			line := transientLine(r.m)
			if !strings.Contains(line, tc.want) {
				t.Errorf("error line = %q, want %q", line, tc.want)
			}
			if strings.Contains(line, "Next") {
				t.Errorf("error line = %q, names the incoming track", line)
			}
			requireNoLeak(t, "error line", line)
		})
	}
}

// storageWriteStop stands in for the player's temporary-storage stop (F14)
// after a failed spool write: its own text is the summary, and its cause is
// the bare system error.
type storageWriteStop struct{ cause error }

func (e *storageWriteStop) Error() string {
	return "Temporary storage write failed: " + e.cause.Error()
}
func (e *storageWriteStop) Unwrap() error         { return e.cause }
func (e *storageWriteStop) TemporaryStorageStop() {}

// storageReserveStop stands in for the player's stop that keeps temporary
// storage's reserve free (F14): a complete summary with no cause.
type storageReserveStop string

func (e storageReserveStop) Error() string         { return string(e) }
func (e storageReserveStop) TemporaryStorageStop() {}

// A storage stop keeps its full text on both late sinks, not only its
// innermost cause, and it stays attributed to the track it stopped. (F14)
func TestLateStorageStopKeepsItsText(t *testing.T) {
	stop := fmt.Errorf("decode: %w", &storageWriteStop{cause: syscall.ENOSPC})
	want := "ERR: Band - Old: Temporary storage write failed: no space left on device"

	t.Run("gapless", func(t *testing.T) {
		r := newGaplessRig(t, oldTrack, nextTrack)
		r.m.layout = frameLayout{panelWidth: 120}
		r.engine.gaplessAdvanced = true
		r.engine.lastPlayedFinished = player.FinishedTrack{Path: oldTrack.Path, Elapsed: 10 * time.Second, Duration: 180 * time.Second, Err: stop}
		r.tick()
		if line := transientLine(r.m); !strings.Contains(line, want) {
			t.Errorf("error line = %q, want %q", line, want)
		}
	})
	t.Run("terminal", func(t *testing.T) {
		r := newGaplessRig(t, oldTrack)
		r.m.layout = frameLayout{panelWidth: 120}
		r.m.setPlaybackTrack(oldTrack)
		r.engine.streamErr = stop
		r.tick()
		if line := transientLine(r.m); !strings.Contains(line, want) {
			t.Errorf("error line = %q, want %q", line, want)
		}
	})
}

// Neither late sink writes a log line of its own: the raw FFmpeg message
// reaches no new destination.
func TestLateFailuresWriteNoLogLine(t *testing.T) {
	readLog := captureLog(t)
	r := newGaplessRig(t, lateFile, nextTrack)
	r.engine.gaplessAdvanced = true
	r.engine.lastPlayedFinished = player.FinishedTrack{Path: lateFile.Path, Elapsed: 10 * time.Second, Duration: 180 * time.Second, Err: ffmpegFailure(t, lateFile.Path)}
	r.tick()
	r.engine.gaplessAdvanced = false
	r.engine.streamErr = ffmpegFailure(t, nextTrack.Path)
	r.tick()
	r.tick()
	if r.m.err == nil {
		t.Fatal("setup: no error shown")
	}
	if log := readLog(); log != "" {
		t.Errorf("log = %q, want nothing from the late sinks", log)
	}
}

// A terminal error that persists across ticks stays one shown error: newer
// feedback shows over it until it expires, and then the error shows again.
func TestPersistingTerminalErrorKeepsNewerFeedbackOnTop(t *testing.T) {
	r := newGaplessRig(t, lateFile)
	r.m.layout = frameLayout{panelWidth: 120}
	r.m.setPlaybackTrack(lateFile)
	r.engine.streamErr = ffmpegFailure(t, lateFile.Path)
	r.tick()
	r.m = newerFeedback(t, r.m)
	r.tick()
	if line := transientLine(r.m); !strings.Contains(line, "No tracks found at URL") {
		t.Fatalf("error line = %q, want the newer feedback while it lasts", line)
	}
	updated, _ := r.m.Update(tickMsg(time.Now().Add(time.Minute)))
	r.m = updated.(Model)
	if line := transientLine(r.m); !strings.Contains(line, "Band - Broken Tune: decoding stopped") {
		t.Errorf("after the feedback expired, line = %q, want the terminal error", line)
	}
}

// A station whose reconnects are spent shows its terminal error short, by
// name, without the URL's credentials or signature.
func TestStationTerminalErrorAfterReconnectsIsShort(t *testing.T) {
	r := newGaplessRig(t, lateStation)
	r.m.layout = frameLayout{panelWidth: 120}
	r.m.setPlaybackTrack(lateStation)
	r.m.reconnect.attempts = 5
	r.engine.streamErr = hlsOriginFailure(t, lateStation.Path)
	r.tick()
	line := transientLine(r.m)
	if want := "ERR: Coastal HLS: stream stopped, check the connection or address"; !strings.Contains(line, want) {
		t.Errorf("error line = %q, want %q", line, want)
	}
	requireNoLeak(t, "error line", line)
}

// A start failure after a late one keeps the start wording, and a later
// successful start clears it as before.
func TestStartFailureAfterALateFailureKeepsItsWording(t *testing.T) {
	r := newGaplessRig(t, lateFile, nextTrack)
	r.m.layout = frameLayout{panelWidth: 120}
	r.engine.gaplessAdvanced = true
	r.engine.lastPlayedFinished = player.FinishedTrack{Path: lateFile.Path, Elapsed: 10 * time.Second, Duration: 180 * time.Second, Err: ffmpegFailure(t, lateFile.Path)}
	r.tick()
	r.engine.gaplessAdvanced = false

	r.m.playTrack(lateFile)
	updated, _ := r.m.Update(streamPlayedMsg{path: lateFile.Path, gen: r.m.requests.stream, err: ffmpegFailure(t, lateFile.Path)})
	r.m = updated.(Model)
	line := transientLine(r.m)
	if want := "ERR: Couldn't decode Band - Broken Tune: unsupported or damaged file"; !strings.Contains(line, want) {
		t.Errorf("error line = %q, want %q", line, want)
	}
	requireNoLeak(t, "error line", line)

	r.m.playTrack(nextTrack)
	updated, _ = r.m.Update(streamPlayedMsg{path: nextTrack.Path, gen: r.m.requests.stream})
	r.m = updated.(Model)
	if line := transientLine(r.m); strings.Contains(line, "ERR") {
		t.Errorf("error line = %q after a successful start, want none", line)
	}
}

// opaqueLateCauses are late failures whose innermost text is free-form: a
// native decoder that flattens its source's read error with %v (as the MP3
// decoder does, path included), an untyped message carrying a credentialed
// URL, and joined or multi-%w causes. None of their text may reach the line.
func opaqueLateCauses(path string) map[string]error {
	read := &os.PathError{Op: "read", Path: path, Err: syscall.EIO}
	return map[string]error{
		"flattened read":  fmt.Errorf("mp3: %w", fmt.Errorf("couldn't read sideinfo 32 bytes: %v", read)),
		"untyped message": errors.New("read https://user:secret@stream.example.invalid/live.m3u8?sig=TOKEN: stalled"),
		"joined":          errors.Join(errors.New("decode: "+path), errors.New("bad frame")),
		"multi %w":        fmt.Errorf("%w: %w", errors.New("open "+path), errors.New("bad frame")),
	}
}

// lateSinks puts cause on each late sink for track and returns the line.
var lateSinks = map[string]func(*testing.T, playlist.Track, error) string{
	"terminal": func(t *testing.T, track playlist.Track, cause error) string {
		r := newGaplessRig(t, track)
		r.m.layout = frameLayout{panelWidth: 160}
		r.m.setPlaybackTrack(track)
		r.m.reconnect.attempts = 5
		r.engine.streamErr = cause
		r.tick()
		return transientLine(r.m)
	},
	"gapless": func(t *testing.T, track playlist.Track, cause error) string {
		r := newGaplessRig(t, track, nextTrack)
		r.m.layout = frameLayout{panelWidth: 160}
		r.engine.gaplessAdvanced = true
		r.engine.lastPlayedFinished = player.FinishedTrack{Path: track.Path, Elapsed: 10 * time.Second, Duration: 180 * time.Second, Err: cause}
		r.tick()
		if !errors.Is(r.m.err, cause) {
			t.Errorf("shown error = %v, want the cause underneath", r.m.err)
		}
		return transientLine(r.m)
	},
}

// A late failure whose cause is opaque text shows a fixed line by the track's
// name on both sinks: no path, URL, credential or decoder wording.
func TestOpaqueLateCauseShowsNoPath(t *testing.T) {
	for sink, show := range lateSinks {
		for _, tc := range []struct {
			track playlist.Track
			want  string
		}{
			{lateFile, "ERR: Band - Broken Tune: playback stopped, unreadable or damaged file"},
			{lateStation, "ERR: Coastal HLS: playback stopped, unreadable or damaged stream"},
		} {
			for name, cause := range opaqueLateCauses(tc.track.Path) {
				t.Run(sink+"/"+tc.track.Title+"/"+name, func(t *testing.T) {
					line := show(t, tc.track, cause)
					if !strings.Contains(line, tc.want) {
						t.Errorf("error line = %q, want %q", line, tc.want)
					}
					requireNoLeak(t, "error line", line)
					for _, text := range []string{"sideinfo", "stalled", "bad frame", "decode:", "open", "Broken Tune.m4a"} {
						if strings.Contains(line, text) {
							t.Errorf("error line = %q shows the cause's text %q", line, text)
						}
					}
				})
			}
		}
	}
}

// Typed reasons that name no path keep showing on both late sinks: the
// system error under a read or a connection, a DNS failure, and a cut-off
// stream.
func TestTypedLateReasonsStayShown(t *testing.T) {
	for sink, show := range lateSinks {
		for name, tc := range map[string]struct {
			cause error
			want  string
		}{
			"read errno":     {fmt.Errorf("decode: %w", &os.PathError{Op: "read", Path: lateFile.Path, Err: syscall.EIO}), "Band - Broken Tune: input/output error"},
			"connection":     {&url.Error{Op: "Get", URL: lateStation.Path, Err: &net.OpError{Op: "read", Net: "tcp", Err: os.NewSyscallError("read", syscall.ECONNRESET)}}, "Band - Broken Tune: connection reset by peer"},
			"dns":            {&url.Error{Op: "Get", URL: lateStation.Path, Err: &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "no such host", Name: "stream.example.invalid"}}}, "Band - Broken Tune: no such host"},
			"unexpected EOF": {fmt.Errorf("mp3: %w", io.ErrUnexpectedEOF), "Band - Broken Tune: unexpected EOF"},
			"timeout":        {&url.Error{Op: "Get", URL: lateStation.Path, Err: os.ErrDeadlineExceeded}, "Band - Broken Tune: i/o timeout"},
			"joined errno":   {errors.Join(errors.New("decode: "+lateFile.Path), syscall.EIO), "Band - Broken Tune: input/output error"},
		} {
			t.Run(sink+"/"+name, func(t *testing.T) {
				line := show(t, lateFile, tc.cause)
				if !strings.Contains(line, tc.want) {
					t.Errorf("error line = %q, want %q", line, tc.want)
				}
				requireNoLeak(t, "error line", line)
			})
		}
	}
}
