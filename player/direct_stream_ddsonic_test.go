package player

// ddsonic (#302, Lean Duck): IsBufferedStreamURL, registered as main
// registers it, decides the route buildPipeline takes for a loopback
// server's URL. A URL of a recognized direct-stream shape is buffered at
// once: one request, seekable without a reconnect, gapless, cancellable and
// within the temporary-storage reserve, whatever the response says. A near
// miss is classified by its response, so a station (ICY, no length) stays
// live. The parity of the classification itself with the provider
// packages' matchers is pinned in package main
// (directstream_parity_ddsonic_test.go).
//
// FFmpeg is a POSIX shell fixture that records its arguments, reads its
// input to the end and writes silence; nothing leaves the loopback
// interface.

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gopxl/beep/v2"
)

// directStreamPairs are a recognized shape of each family, as a path on
// the loopback server, and a near miss of it.
var directStreamPairs = []struct {
	family, match, near string
}{
	{"subsonic", "/rest/stream?id=1", "/rest/streams?id=1"},
	{"subsonic view", "/REST/Download.view?id=1", "/rest/download.view/"},
	{"emby", "/Items/abc/Download?api_key=k", "/Items/abc/Downloads"},
	{"plex", "/library/parts/1/file.mp3?X-Plex-Token=t", "/library/part/1/file.mp3"},
	{"audiobookshelf", "/api/items/li_1/file/2?token=t", "/api/items/li_1/files/2"},
	{"lyrion", "/music/7/download.mp3", "/Music/7/download.mp3"},
	{"yandex query", "/x?u=//api.music.yandex.net/get-mp3", "/x?u=//API.music.yandex.net/get-mp3"},
	{"yandex path", "/a.strm.yandex.net/b", "/strm.yandex.net/b"},
	{"query is not path", "/rest/stream", "/x?p=/rest/stream"},
}

// recordingFFmpeg puts an FFmpeg fixture on PATH that appends its
// arguments to a log, consumes its input and writes frames of s16 stereo
// silence. It returns the log's path.
func recordingFFmpeg(t *testing.T, frames int) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX shell fixtures")
	}
	bin := t.TempDir()
	log := filepath.Join(bin, "calls")
	writeExecutable(t, filepath.Join(bin, "ffmpeg"), "#!/bin/sh\n"+
		"echo \"$*\" >>'"+log+"'\n"+
		"cat >/dev/null\n"+
		"dd if=/dev/zero bs=4 count="+strconv.Itoa(frames)+" 2>/dev/null\n")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return log
}

func ffmpegCalls(t *testing.T, log string) []string {
	t.Helper()
	data, err := os.ReadFile(log)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

// waitForFFmpegStart waits, up to timeout, until the fixture has recorded a
// complete run without an offset.
func waitForFFmpegStart(t *testing.T, log string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		for _, call := range ffmpegCalls(t, log) {
			if strings.HasSuffix(call, " pipe:1") && !strings.Contains(call, "-ss") {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("FFmpeg runs %q after %v, want the start", ffmpegCalls(t, log), timeout)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// stationServer serves the MP3 fixture as a station does: ICY headers and
// no length. It counts requests and records any Range header.
type stationServer struct {
	*httptest.Server
	requests atomic.Int32
	ranged   atomic.Int32
}

func newStationServer(t *testing.T, body []byte, header func(http.Header)) *stationServer {
	t.Helper()
	s := &stationServer{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.requests.Add(1)
		if r.Header.Get("Range") != "" {
			s.ranged.Add(1)
		}
		header(w.Header())
		w.(http.Flusher).Flush()
		_, _ = w.Write(body)
	}))
	t.Cleanup(s.Close)
	return s
}

func icyChunked(h http.Header) {
	h.Set("Content-Type", "audio/mpeg")
	h.Set("Icy-Name", "Synthetic Station")
}

func directStreamPlayer() *Player {
	p := &Player{sr: beep.SampleRate(44100), bitDepth: 16}
	p.RegisterBufferedURLMatcher(IsBufferedStreamURL)
	return p
}

// A recognized shape goes to the buffered pipeline with one request, even
// from a server that sends ICY headers and no length; the near miss of it
// stays on the live path.
func TestDirectStreamDispatchMatchesAndNearMisses(t *testing.T) {
	body := fixtureMP3(t)
	log := recordingFFmpeg(t, 4410)
	for _, pair := range directStreamPairs {
		t.Run(pair.family, func(t *testing.T) {
			srv := newStationServer(t, body, icyChunked)
			p := directStreamPlayer()

			tp, err := p.buildPipeline(srv.URL + pair.match)
			if err != nil {
				t.Fatalf("match: buildPipeline: %v", err)
			}
			if _, ok := tp.decoder.(*navFFmpegStreamer); !ok || !tp.seekable || tp.live {
				t.Errorf("match: decoder %T seekable %v live %v, want the buffered pipeline", tp.decoder, tp.seekable, tp.live)
			}
			tp.close()
			if n := srv.requests.Load(); n != 1 {
				t.Errorf("match: %d requests, want 1 (no probe)", n)
			}

			srv.requests.Store(0)
			calls := len(ffmpegCalls(t, log))
			tp, err = p.buildPipeline(srv.URL + pair.near)
			if err != nil {
				t.Fatalf("near miss: buildPipeline: %v", err)
			}
			defer tp.close()
			if _, ok := tp.decoder.(*navFFmpegStreamer); ok || tp.seekable || !tp.live {
				t.Errorf("near miss: decoder %T seekable %v live %v, want the live path", tp.decoder, tp.seekable, tp.live)
			}
			if n := srv.requests.Load(); n != 1 {
				t.Errorf("near miss: %d requests, want 1", n)
			}
			if got := len(ffmpegCalls(t, log)); got != calls {
				t.Errorf("near miss started FFmpeg")
			}
		})
	}
}

// With a length, both are finite; the classifier only spares the probe.
func TestDirectStreamFiniteResponseSkipsTheProbe(t *testing.T) {
	body := fixtureMP3(t)
	recordingFFmpeg(t, 4410)
	prev := ffmpegAvailable
	ffmpegAvailable = func() bool { return true }
	t.Cleanup(func() { ffmpegAvailable = prev })
	finite := func(h http.Header) {
		h.Set("Content-Type", "audio/mpeg")
		h.Set("Content-Length", strconv.Itoa(len(body)))
	}
	for _, tt := range []struct {
		path     string
		requests int32
	}{
		{"/rest/stream?id=1", 1},
		{"/rest/streams?id=1", 2},
	} {
		srv := newStationServer(t, body, finite)
		tp, err := directStreamPlayer().buildPipeline(srv.URL + tt.path)
		if err != nil {
			t.Fatalf("%s: %v", tt.path, err)
		}
		if !tp.seekable || tp.contentLength != int64(len(body)) {
			t.Errorf("%s: seekable %v length %d", tt.path, tp.seekable, tp.contentLength)
		}
		tp.close()
		if n := srv.requests.Load(); n != tt.requests {
			t.Errorf("%s: %d requests, want %d", tt.path, n, tt.requests)
		}
	}
}

// A seek on the buffered route restarts FFmpeg at the offset over the
// spool: no reconnect and no range request.
func TestDirectStreamSeeksWithoutReconnecting(t *testing.T) {
	body := fixtureMP3(t)
	log := recordingFFmpeg(t, 44100)
	srv := newStationServer(t, body, icyChunked)
	tp, err := directStreamPlayer().buildPipeline(srv.URL + "/music/7/download")
	if err != nil {
		t.Fatal(err)
	}
	defer tp.close()
	dec := tp.decoder.(*navFFmpegStreamer)
	// The start does not wait for output, so its fixture process may not
	// have run yet; a seek now could stop it before it records itself.
	// Seek only once it has.
	waitForFFmpegStart(t, log, 5*time.Second)
	if err := dec.Seek(22050); err != nil {
		t.Fatalf("Seek: %v", err)
	}
	if pos := dec.Position(); pos != 22050 {
		t.Errorf("Position after Seek = %d, want 22050", pos)
	}
	// The restart is validated before Seek commits it, so it has recorded
	// itself by now.
	calls := ffmpegCalls(t, log)
	if len(calls) != 2 || strings.Contains(calls[0], "-ss") || !strings.Contains(calls[1], " -ss 0.500 ") {
		t.Errorf("FFmpeg runs %q, want the start without an offset, then one restart at 0.5 s", calls)
	}
	if n, r := srv.requests.Load(), srv.ranged.Load(); n != 1 || r != 0 {
		t.Errorf("%d requests, %d with Range; want 1 and 0", n, r)
	}
}

// The preload a gapless transition uses takes the same route, and the
// gapless stage plays the track to its end and swaps to the next.
func TestDirectStreamPreloadReachesTheGaplessSwap(t *testing.T) {
	body := fixtureMP3(t)
	recordingFFmpeg(t, 8820)
	srv := newStationServer(t, body, icyChunked)
	tp, err := directStreamPlayer().buildPreloadPipeline(srv.URL + "/Items/abc/Download")
	if err != nil {
		t.Fatal(err)
	}
	dec, ok := tp.decoder.(*navFFmpegStreamer)
	if !ok {
		tp.close()
		t.Fatalf("preload decoder %T, want the buffered pipeline", tp.decoder)
	}
	if err := playThroughGapless(t, dec, 512, true, 10*time.Second); err != nil {
		t.Errorf("gapless stage ended with %v", err)
	}
	tp.close()
}

// Closing the pipeline mid-download cancels the request and removes the
// spool.
func TestDirectStreamCloseCancelsTheDownload(t *testing.T) {
	recordingFFmpeg(t, 0)
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	started, cancelled := make(chan struct{}), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(make([]byte, 4096))
		w.(http.Flusher).Flush()
		close(started)
		<-r.Context().Done()
		close(cancelled)
	}))
	t.Cleanup(srv.Close)

	tp, err := directStreamPlayer().buildPipeline(srv.URL + "/api/items/x/file/1")
	if err != nil {
		t.Fatal(err)
	}
	<-started
	if _, ok := tp.decoder.(*navFFmpegStreamer); !ok {
		t.Fatalf("decoder %T, want the buffered pipeline", tp.decoder)
	}
	tp.close()
	select {
	case <-cancelled:
	case <-time.After(5 * time.Second):
		t.Fatal("the download was not cancelled by close")
	}
	deadline := time.Now().Add(5 * time.Second)
	for spoolUsage(t, dir) != 0 || len(dirNames(t, dir)) != 0 {
		if time.Now().After(deadline) {
			t.Fatalf("spool left after close: %q", dirNames(t, dir))
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func dirNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, _ := os.ReadDir(dir)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// The F14 guard holds on the route: a download larger than the simulated
// temporary filesystem allows stops at the reserve and the decoder reports
// it, rather than ending the track as if it were complete.
func TestDirectStreamStopsAtTheTemporaryStorageReserve(t *testing.T) {
	recordingFFmpeg(t, 0)
	simulateTempFS(t, 1<<20, 16<<10)
	srv := httptest.NewServer(chunkedBody(4 << 20))
	t.Cleanup(srv.Close)

	tp, err := directStreamPlayer().buildPipeline(srv.URL + "/library/parts/9/big.flac")
	if err != nil {
		t.Fatal(err)
	}
	defer tp.close()
	dec, ok := tp.decoder.(*navFFmpegStreamer)
	if !ok {
		t.Fatalf("decoder %T, want the buffered pipeline", tp.decoder)
	}
	samples := make([][2]float64, 512)
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, ok := dec.Stream(samples); !ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("decoder did not stop")
		}
	}
	requireStorageError(t, dec.Err())
}
