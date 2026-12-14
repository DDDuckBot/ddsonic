package player

// ddsonic (#97): what a station that answers HTTP 200 with a finite body
// FFmpeg cannot decode looks like to the caller. The start reports success
// before any audio exists (the finite route does not wait for output), and
// the failure arrives later as the decoder's error with no audio produced.
// The UI's reconnect policy sees exactly this sequence (ui/model,
// reconnect_budget_ddsonic_test.go). Nothing leaves the loopback interface.

import (
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"

	"github.com/gopxl/beep/v2"
)

func TestFiniteInvalidAudioStartsThenFailsWithoutAudio(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX shell fixtures")
	}
	bin := t.TempDir()
	writeExecutable(t, filepath.Join(bin, "ffmpeg"), "#!/bin/sh\n"+
		"cat >/dev/null\n"+
		"echo 'pipe:0: Invalid data found when processing input' >&2\n"+
		"exit 1\n")
	t.Setenv("PATH", bin+string(filepath.ListSeparator)+os.Getenv("PATH"))
	prev := ffmpegAvailable
	ffmpegAvailable = func() bool { return true }
	t.Cleanup(func() { ffmpegAvailable = prev })

	body := []byte("this is not audio, but it is served with 200 OK")
	srv := newStationServer(t, body, func(h http.Header) {
		h.Set("Content-Type", "audio/mpeg")
		h.Set("Content-Length", strconv.Itoa(len(body)))
	})
	p := &Player{sr: beep.SampleRate(44100), bitDepth: 16}

	tp, err := p.buildPipeline(srv.URL + "/station")
	if err != nil {
		t.Fatalf("start = %v, want the success the UI receives before any audio", err)
	}
	defer tp.close()
	if n := srv.requests.Load(); n != 2 {
		t.Errorf("%d requests for one start, want 2 (the response check, then the buffer)", n)
	}

	buf := make([][2]float64, 512)
	deadline := time.Now().Add(5 * time.Second)
	for tp.decoder.Err() == nil && time.Now().Before(deadline) {
		if n, ok := tp.stream.Stream(buf); !ok || n == 0 {
			time.Sleep(5 * time.Millisecond)
		}
	}
	if tp.decoder.Err() == nil {
		t.Fatal("no decoder error after FFmpeg refused the body")
	}
	if pos := tp.decoder.Position(); pos != 0 {
		t.Errorf("position = %d frames, want 0: no audio was produced", pos)
	}
}
