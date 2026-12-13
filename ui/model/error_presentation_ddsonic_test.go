package model

// ddsonic (#330): playback and startup failures show a short line naming the
// source and the reason, the full error goes to the log, and later feedback
// shows over an older error until that feedback expires.

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/applog"
	"github.com/bjarneo/cliamp/config"
	"github.com/bjarneo/cliamp/external/radio"
	"github.com/bjarneo/cliamp/player"
	"github.com/bjarneo/cliamp/playlist"
)

// juniper is a saved station on an unreachable loopback address.
var juniper = playlist.Track{Title: "Juniper", Path: "http://127.0.0.1:39321/juniper.flac", Stream: true, Realtime: true}

// refused is the error chain the player returns when a station refuses the
// connection.
func refused(path string) error {
	return fmt.Errorf("play at 0s: open source: http get: %w",
		&url.Error{Op: "Get", URL: path, Err: &net.OpError{Op: "dial", Net: "tcp", Err: os.NewSyscallError("connect", syscall.ECONNREFUSED)}})
}

// failStation queues track, starts it and fails its connection.
func failStation(t *testing.T, m Model, track playlist.Track) Model {
	t.Helper()
	m.playlist.Add(track)
	m.playlist.SetIndex(m.playlist.Len() - 1)
	m.playTrack(track)
	updated, _ := m.Update(streamPlayedMsg{path: track.Path, gen: m.requests.stream, err: refused(track.Path)})
	return updated.(Model)
}

// captureLog sends the file log to a temporary file and returns a reader.
func captureLog(t *testing.T) func() string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ddsonic.log")
	closeLog, err := applog.Init(path, applog.LevelInfo)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = closeLog() })
	return func() string {
		b, _ := os.ReadFile(path)
		return string(b)
	}
}

func transientLine(m Model) string { return stripAnsi(m.renderTransient()) }

func TestFailedStationShowsAShortLineAndLogsTheDetail(t *testing.T) {
	readLog := captureLog(t)
	m := Model{player: &playbackFakeEngine{}, playlist: playlist.New(), layout: frameLayout{panelWidth: 80}}
	m = failStation(t, m, juniper)

	line := transientLine(m)
	if want := "ERR: Couldn't reach Juniper: connection refused"; !strings.Contains(line, want) {
		t.Errorf("error line = %q, want %q", line, want)
	}
	for _, raw := range []string{"play at", "127.0.0.1", "http get"} {
		if strings.Contains(line, raw) {
			t.Errorf("error line = %q, shows the raw %q", line, raw)
		}
	}
	if log := readLog(); !strings.Contains(log, juniper.Path) || !strings.Contains(log, "play at 0s: open source") {
		t.Errorf("log = %q, want the full error", log)
	}
}

// A local file that cannot be opened names itself and the reason.
func TestFailedLocalFileShowsItsNameAndReason(t *testing.T) {
	track := playlist.Track{Artist: "Band", Title: "First Light", Path: "/music/first-light.flac"}
	engine := &playbackFakeEngine{}
	m := Model{player: &failingPlayEngine{engine, fmt.Errorf("play at 0s: %w", &os.PathError{Op: "open", Path: track.Path, Err: syscall.ENOENT})},
		playlist: playlist.New(), layout: frameLayout{panelWidth: 80}}
	m.playlist.Add(track)
	m.playlist.SetIndex(0)
	m.playTrack(track)
	if line, want := transientLine(m), "ERR: Couldn't play Band - First Light: no such file or directory"; !strings.Contains(line, want) {
		t.Errorf("error line = %q, want %q", line, want)
	}
}

// failingPlayEngine fails every start with err.
type failingPlayEngine struct {
	*playbackFakeEngine
	err error
}

func (f *failingPlayEngine) PlayAt(string, time.Duration, time.Duration) error { return f.err }

// The owner's precedence check: after a station fails, Settings' Spotify
// setup instruction is shown, not the older station error.
func TestSpotifySetupHintShowsOverAnOlderStationError(t *testing.T) {
	m, _ := sourcesModel(t, "Spotify", map[string]bool{}, map[string]bool{config.SourceSpotify: false}, &sourceSaver{})
	m = failStation(t, m, juniper)
	if view := stripAnsi(m.View().Content); !strings.Contains(view, "Couldn't reach Juniper") {
		t.Fatalf("setup: the station failure is not shown:\n%s", view)
	}
	m = libPress(t, m, "enter")
	view := stripAnsi(m.View().Content)
	if !strings.Contains(view, "Spotify is not set up: run ddsonic setup") || strings.Contains(view, "Couldn't reach") {
		t.Errorf("want the setup instruction in place of the older error:\n%s", view)
	}
}

// The older error returns once the newer feedback expires: playback is
// still stopped by it.
func TestOlderErrorReturnsWhenNewerFeedbackExpires(t *testing.T) {
	m := Model{player: &playbackFakeEngine{}, playlist: playlist.New(), layout: frameLayout{panelWidth: 80}}
	m = failStation(t, m, juniper)
	m = newerFeedback(t, m)
	if line := transientLine(m); !strings.Contains(line, "No tracks found at URL") {
		t.Fatalf("error line = %q, want the newer feedback", line)
	}
	updated, _ := m.Update(tickMsg(time.Now().Add(time.Minute)))
	m = updated.(Model)
	if line := transientLine(m); !strings.Contains(line, "Couldn't reach Juniper") {
		t.Errorf("after the feedback expired, line = %q, want the station failure again", line)
	}
}

// newerFeedback delivers a message whose handling shows feedback and
// leaves the error as it was: an empty URL result.
func newerFeedback(t *testing.T, m Model) Model {
	t.Helper()
	updated, _ := m.Update(feedsLoadedMsg{})
	m = updated.(Model)
	if m.status.text != "No tracks found at URL." {
		t.Fatalf("setup: status %q", m.status.text)
	}
	return m
}

// A newer error is shown over older feedback.
func TestNewerErrorShowsOverOlderFeedback(t *testing.T) {
	m := Model{player: &playbackFakeEngine{}, playlist: playlist.New(), layout: frameLayout{panelWidth: 80}}
	m.status.Showf(statusTTLDefault, "Loaded 3 track(s)")
	m = failStation(t, m, juniper)
	if line := transientLine(m); !strings.Contains(line, "Couldn't reach Juniper") {
		t.Errorf("error line = %q, want the newer failure", line)
	}
}

// A later successful start clears the failure.
func TestSuccessfulPlaybackClearsAStaleFailure(t *testing.T) {
	m := Model{player: &playbackFakeEngine{}, playlist: playlist.New(), layout: frameLayout{panelWidth: 80}}
	m = failStation(t, m, juniper)
	other := playlist.Track{Title: "Cedar", Path: "http://127.0.0.1:39321/cedar.flac", Stream: true, Realtime: true}
	m.playlist.Add(other)
	m.playlist.SetIndex(m.playlist.Len() - 1)
	m.playTrack(other)
	updated, _ := m.Update(streamPlayedMsg{path: other.Path, gen: m.requests.stream})
	m = updated.(Model)
	if line := transientLine(m); strings.Contains(line, "ERR") {
		t.Errorf("error line = %q after a successful start, want none", line)
	}
}

// A storage stop (F14) and other decoder failures keep their full text and
// stay visible after newer feedback expires.
func TestStorageStopStaysVisible(t *testing.T) {
	storage := errors.New("Temporary storage low, buffering stopped to keep 256 MB free")
	r := newGaplessRig(t, oldTrack)
	r.m.layout = frameLayout{panelWidth: 120}
	r.engine.gaplessAdvanced = true
	r.engine.lastPlayedFinished = player.FinishedTrack{Path: oldTrack.Path, Elapsed: 10 * time.Second, Duration: 180 * time.Second, Err: storage}
	r.tick()
	if line := transientLine(r.m); !strings.Contains(line, storage.Error()) {
		t.Fatalf("error line = %q, want the storage stop", line)
	}
	r.m = newerFeedback(t, r.m)
	if line := transientLine(r.m); !strings.Contains(line, "No tracks found at URL") {
		t.Fatalf("error line = %q, want the newer feedback", line)
	}
	updated, _ := r.m.Update(tickMsg(time.Now().Add(time.Minute)))
	r.m = updated.(Model)
	if line := transientLine(r.m); !strings.Contains(line, "ERR: Band - Old: Temporary storage low") {
		t.Errorf("after newer feedback expired, line = %q, want the storage stop", line)
	}
}

// The cliamp radio channels a launch starts with say briefly that they
// could not be loaded; the queue and fetch are as before.
func TestUnavailableStartupChannelsAreConcise(t *testing.T) {
	readLog := captureLog(t)
	cause := fmt.Errorf("fetching %s: %w", radio.BuiltinURL,
		&url.Error{Op: "Get", URL: radio.BuiltinURL, Err: &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "no such host", Name: "radio.cliamp.stream", Server: "127.0.0.53:53", IsNotFound: true}}})
	m := Model{player: &playbackFakeEngine{}, playlist: playlist.New(), layout: frameLayout{panelWidth: 80}}
	updated, _ := m.Update(remoteFailure([]string{radio.BuiltinURL}, cause))
	m = updated.(Model)
	line := transientLine(m)
	if want := "ERR: Couldn't load CLIAMP Radio: no such host"; !strings.Contains(line, want) {
		t.Errorf("error line = %q, want %q", line, want)
	}
	if strings.Contains(line, "https://") || strings.Contains(line, "127.0.0.53") {
		t.Errorf("error line = %q, shows the raw error", line)
	}
	if log := readLog(); !strings.Contains(log, "127.0.0.53:53") {
		t.Errorf("log = %q, want the full error", log)
	}
	if m.playlist.Len() != 0 {
		t.Errorf("queue has %d tracks, want none", m.playlist.Len())
	}
	// Other start URLs fail as before.
	other := errors.New("fetching https://example.invalid/feed.xml: boom")
	if got := remoteFailure([]string{"https://example.invalid/feed.xml"}, other); got != other {
		t.Errorf("remoteFailure = %v, want the error unchanged", got)
	}
}

// ffmpegFailure is the player's real start error for an input FFmpeg could
// not decode: its stderr echoes the input, a path or a signed URL.
func ffmpegFailure(t *testing.T, input string) error {
	t.Helper()
	cmd := exec.Command("sh", "-c", "exit 1")
	exit, ok := cmd.Run().(*exec.ExitError)
	if !ok {
		t.Fatal("setup: no exit error")
	}
	return fmt.Errorf("play at 0s: decode: %w", &player.FFmpegError{Err: exit, Stderr: input + ": Invalid data found when processing input"})
}

// A file or station FFmpeg cannot decode says so, by source, without the
// path, URL or exit status; the log keeps FFmpeg's message.
func TestFFmpegFailureSaysItCouldNotDecode(t *testing.T) {
	file := playlist.Track{Title: "Broken Tune", Path: "/home/listener/private/Broken Tune.m4a"}
	station := playlist.Track{Title: "Coastal AAC", Path: "https://user:secret@stream.example.invalid/live.aac?sig=TOKEN", Stream: true, Realtime: true}
	for _, tc := range []struct {
		track playlist.Track
		want  string
	}{
		{file, "ERR: Couldn't decode Broken Tune: unsupported or damaged file"},
		{station, "ERR: Couldn't decode Coastal AAC: unsupported or damaged stream"},
	} {
		readLog := captureLog(t)
		m := Model{player: &playbackFakeEngine{}, playlist: playlist.New(), layout: frameLayout{panelWidth: 120}}
		m.playlist.Add(tc.track)
		m.playlist.SetIndex(0)
		m.playTrack(tc.track)
		updated, _ := m.Update(streamPlayedMsg{path: tc.track.Path, gen: m.requests.stream, err: ffmpegFailure(t, tc.track.Path)})
		m = updated.(Model)
		line := transientLine(m)
		if !strings.Contains(line, tc.want) {
			t.Errorf("error line = %q, want %q", line, tc.want)
		}
		for _, leak := range []string{"exit status", "/home/", "secret", "TOKEN", "example.invalid", "Couldn't reach"} {
			if strings.Contains(line, leak) {
				t.Errorf("error line = %q shows %q", line, leak)
			}
		}
		if log := readLog(); !strings.Contains(log, "Invalid data found when processing input") {
			t.Errorf("log = %q, want FFmpeg's message", log)
		}
	}
}

// hlsOriginFailure is the player's real start error for an HLS station FFmpeg
// could not open: open hls → FFmpegURLError → FFmpegError.
func hlsOriginFailure(t *testing.T, url string) error {
	t.Helper()
	exit, ok := exec.Command("sh", "-c", "exit 1").Run().(*exec.ExitError)
	if !ok {
		t.Fatal("setup: no exit error")
	}
	stderr := "[tcp @ 0x55d0] Connection to tcp://stream.example.invalid:443 failed: Connection refused"
	return fmt.Errorf("play at 0s: open hls: %w", &player.FFmpegURLError{Err: &player.FFmpegError{Err: exit, Stderr: url + " " + stderr}})
}

// An HLS station FFmpeg could not open is not called damaged: it may never
// have been reached. The line says what to check, without the URL; the log
// keeps FFmpeg's message.
func TestHLSOriginFailureSaysItCouldNotOpen(t *testing.T) {
	readLog := captureLog(t)
	station := playlist.Track{Title: "Coastal HLS", Path: "https://user:secret@stream.example.invalid/live.m3u8?sig=TOKEN", Stream: true, Realtime: true}
	m := Model{player: &playbackFakeEngine{}, playlist: playlist.New(), layout: frameLayout{panelWidth: 120}}
	m.playlist.Add(station)
	m.playlist.SetIndex(0)
	m.playTrack(station)
	updated, _ := m.Update(streamPlayedMsg{path: station.Path, gen: m.requests.stream, err: hlsOriginFailure(t, station.Path)})
	m = updated.(Model)
	line := transientLine(m)
	if want := "ERR: Couldn't open Coastal HLS: check the connection or stream address"; !strings.Contains(line, want) {
		t.Errorf("error line = %q, want %q", line, want)
	}
	for _, leak := range []string{"decode", "damaged", "exit status", "secret", "TOKEN", "example.invalid", "tcp", ".m3u8"} {
		if strings.Contains(line, leak) {
			t.Errorf("error line = %q shows %q", line, leak)
		}
	}
	if log := readLog(); !strings.Contains(log, "Connection refused") {
		t.Errorf("log = %q, want FFmpeg's message", log)
	}
}
