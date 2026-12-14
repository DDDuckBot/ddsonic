package model

// ddsonic (#330): a failure after playback began — the current track's
// terminal decoder error, or the error a gapless transition carries for the
// track it left — shows as a short line naming the track and what failed,
// like a start failure. FFmpeg's message, the source path or URL, and the
// exit status stay off the screen. These sinks write no log line of their own.

import (
	"errors"
	"fmt"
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
