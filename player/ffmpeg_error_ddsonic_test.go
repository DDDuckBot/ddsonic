package player

// ddsonic (#330): an FFmpeg failure is typed, so the UI can say it could not
// decode without showing FFmpeg's stderr, which echoes the input path or URL.
// Its text, which goes to the log, is unchanged.

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gopxl/beep/v2"
)

func TestFFmpegFailureIsTypedAndKeepsItsText(t *testing.T) {
	cmd := exec.Command("sh", "-c", `echo '/home/listener/private/Broken Tune.m4a: Invalid data found when processing input' >&2; exit 1`)
	p := newFFmpegProcess(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	err := p.wait()
	const want = "ffmpeg decode: exit status 1: /home/listener/private/Broken Tune.m4a: Invalid data found when processing input"
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %q", err, want)
	}
	var ff *FFmpegError
	if !errors.As(err, &ff) {
		t.Fatalf("err %T is not an *FFmpegError", err)
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 1 {
		t.Errorf("the exit status is not kept: %v", err)
	}
}

func TestFFmpegFailureWithoutStderrKeepsItsText(t *testing.T) {
	cmd := exec.Command("sh", "-c", "exit 1")
	p := newFFmpegProcess(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	err := p.wait()
	var ff *FFmpegError
	if err == nil || err.Error() != "ffmpeg decode: exit status 1" || !errors.As(err, &ff) {
		t.Fatalf("err = %v (%T), want a typed \"ffmpeg decode: exit status 1\"", err, err)
	}
}

// fakeFFmpeg puts an ffmpeg on PATH that prints stderr and exits 1.
func fakeFFmpeg(t *testing.T, stderr string) {
	t.Helper()
	dir := t.TempDir()
	script := "#!/bin/sh\necho '" + stderr + "' >&2\nexit 1\n"
	if err := os.WriteFile(filepath.Join(dir, "ffmpeg"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// FFmpeg that opens a URL itself (HLS, the URL fallback) and fails is
// marked so: it may never have reached the origin. Its text is unchanged.
func TestFFmpegURLFailureIsMarkedAsOpeningTheURL(t *testing.T) {
	const stderr = "[tcp @ 0x55d0] Connection to tcp://127.0.0.1:9 failed: Connection refused"
	fakeFFmpeg(t, stderr)
	p := &Player{sr: beep.SampleRate(44100), bitDepth: 16}
	_, _, err := p.decodeFFmpegURLStream("http://127.0.0.1:9/live.m3u8")
	if err == nil || err.Error() != "ffmpeg decode: exit status 1: "+stderr {
		t.Fatalf("err = %v, want the unchanged FFmpeg text", err)
	}
	var opened *FFmpegURLError
	var ff *FFmpegError
	if !errors.As(err, &opened) || !errors.As(err, &ff) {
		t.Fatalf("err %T is not marked as FFmpeg opening the URL", err)
	}
}

// FFmpeg decoding input Go already opened is not marked: its failure is a
// decode failure.
func TestFFmpegPipeFailureIsNotMarkedAsOpeningAURL(t *testing.T) {
	fakeFFmpeg(t, "pipe:0: Invalid data found when processing input")
	dec, _, err := decodeFFmpegPipeStream(io.NopCloser(strings.NewReader("not audio")), beep.SampleRate(44100), 16, true)
	if err != nil {
		t.Fatal(err)
	}
	defer dec.Close()
	err = dec.waitForInitialAudio(5 * time.Second)
	var ff *FFmpegError
	var opened *FFmpegURLError
	if !errors.As(err, &ff) || errors.As(err, &opened) {
		t.Fatalf("err = %v (%T), want an FFmpegError not marked as opening a URL", err, err)
	}
}
