package player

// ddsonic (#330): an FFmpeg failure is typed, so the UI can say it could not
// decode without showing FFmpeg's stderr, which echoes the input path or URL.
// Its text, which goes to the log, is unchanged.

import (
	"errors"
	"os/exec"
	"testing"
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
