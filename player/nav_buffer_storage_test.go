package player

import (
	"errors"
	"fmt"
	"io"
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
	"github.com/gopxl/beep/v2/generators"
)

const testSpoolChunk = navBufferChunkSize

// simulateTempFS points the temporary directory at a fresh directory and
// reports it as a filesystem of the given capacity whose usage is the bytes
// actually on disk there, so the budget is measured from real writes without
// needing a large disk. Free space is checked every checkEvery bytes.
func simulateTempFS(t *testing.T, capacity, checkEvery int64) string {
	t.Helper()
	return simulateUsedTempFS(t, capacity, 0, checkEvery)
}

// simulateUsedTempFS is simulateTempFS on a filesystem where other files
// already occupy the given bytes, so a large volume can be brought close to
// its reserve.
func simulateUsedTempFS(t *testing.T, capacity, occupied, checkEvery int64) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	t.Setenv("TMP", dir)
	t.Setenv("TEMP", dir)
	prevSpace, prevEvery := navTempSpace, navSpaceCheckBytes
	t.Cleanup(func() { navTempSpace, navSpaceCheckBytes = prevSpace, prevEvery })
	navSpaceCheckBytes = checkEvery
	navTempSpace = func(d string) (uint64, uint64, bool) {
		if d != dir {
			return 0, 0, false
		}
		free := max(capacity-occupied-spoolUsage(t, dir), 0)
		return uint64(free), uint64(capacity), true
	}
	return dir
}

func spoolUsage(t *testing.T, dir string) int64 {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Errorf("read temp dir: %v", err)
		return 0
	}
	var used int64
	for _, e := range entries {
		if info, err := e.Info(); err == nil {
			used += info.Size()
		}
	}
	return used
}

// chunkedBody serves n bytes without a Content-Length, so only the bytes
// actually received can be accounted.
func chunkedBody(n int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		piece := make([]byte, testSpoolChunk)
		for sent := 0; sent < n; sent += len(piece) {
			if _, err := w.Write(piece[:min(len(piece), n-sent)]); err != nil {
				return
			}
			w.(http.Flusher).Flush()
		}
	}
}

func requireStorageError(t *testing.T, err error) *navStorageError {
	t.Helper()
	var se *navStorageError
	if !errors.As(err, &se) {
		t.Fatalf("error = %v, want a temporary storage error", err)
	}
	return se
}

func TestNavBufferStopsAtTemporaryStorageReserve(t *testing.T) {
	const capacity, checkEvery = 1 << 20, 16 << 10
	dir := simulateTempFS(t, capacity, checkEvery)
	server := httptest.NewServer(chunkedBody(4 << 20))
	defer server.Close()

	nb, _, err := newNavBuffer(server.URL)
	if err != nil {
		t.Fatalf("newNavBuffer: %v", err)
	}
	read, readErr := io.Copy(io.Discard, nb.newReader())
	requireStorageError(t, readErr)

	// A tenth of a small filesystem stays free.
	limit := int64(capacity - capacity/10)
	spooled := spoolUsage(t, dir)
	if spooled > limit+checkEvery+testSpoolChunk || spooled <= limit-testSpoolChunk {
		t.Fatalf("spooled %d bytes, want the stop near the %d byte limit", spooled, limit)
	}
	if read != spooled {
		t.Fatalf("reader got %d bytes before the error, want all %d spooled", read, spooled)
	}
	if _, ok := nb.completedPath(); ok {
		t.Fatal("completedPath reported a download stopped by the storage budget")
	}
	path := nb.path
	if err := nb.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("spool after Close: %v, want removed", err)
	}
}

func TestNavBufferCompletesMediaThatFits(t *testing.T) {
	const capacity = 1 << 20
	tests := map[string]struct {
		size  int
		setup func(t *testing.T)
	}{
		// Just under the 921.6 kB budget of a 1 MiB filesystem.
		"within the budget": {800 << 10, func(t *testing.T) { simulateTempFS(t, capacity, 16<<10) }},
		// An unknown answer fails open, past what the budget would allow;
		// the write error stays the backstop.
		"space unknown": {2 << 20, func(t *testing.T) {
			simulateTempFS(t, capacity, 16<<10)
			navTempSpace = func(string) (uint64, uint64, bool) { return 0, 0, false }
		}},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			tt.setup(t)
			size := int64(tt.size)
			server := httptest.NewServer(chunkedBody(tt.size))
			defer server.Close()

			nb, _, err := newNavBuffer(server.URL)
			if err != nil {
				t.Fatalf("newNavBuffer: %v", err)
			}
			defer nb.Close()
			read, err := io.Copy(io.Discard, nb.newReader())
			if err != nil || read != size {
				t.Fatalf("read %d bytes, err %v; want %d and EOF", read, err, size)
			}
			path, ok := nb.completedPath()
			if !ok {
				t.Fatal("completedPath refused a download that fit")
			}
			if info, err := os.Stat(path); err != nil || info.Size() != size {
				t.Fatalf("completed spool stat = %v, %v; want %d bytes for the probe", info, err, size)
			}
		})
	}
}

// advertisedBody sends only headers with the given Content-Length and holds
// the response open until the client goes away, so large tracks can be
// offered without spooling them. done closes when the request ends.
func advertisedBody(length int64, done chan<- struct{}) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		defer close(done)
		w.Header().Set("Content-Length", strconv.FormatInt(length, 10))
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}
}

func TestNavBufferContentLengthRefusesEarly(t *testing.T) {
	const (
		gib            = int64(1) << 30
		fourHours1500k = int64(2_700_000_000)  // 4 h at 1.5 Mb/s
		hourPCM192k24  = int64(4_147_200_000)  // 1 h of 24-bit/192 kHz stereo PCM
		fourHoursPCM   = int64(16_588_800_000) // 4 h of the same
	)
	tests := []struct {
		name     string
		capacity int64
		length   int64
		refuse   string // expected error, empty when the track is accepted
	}{
		{"long lossy on a 4 GiB tmpfs", 4 * gib, fourHours1500k, ""},
		{"long lossy on a 2 GiB tmpfs", 2 * gib, fourHours1500k,
			"Not enough temporary storage for this track (needs 2.7 GB, 1.9 GB usable)"},
		{"hi-res hour on a 4 GiB tmpfs", 4 * gib, hourPCM192k24,
			"Not enough temporary storage for this track (needs 4.1 GB, 4.0 GB usable)"},
		{"hi-res hour on a 64 GiB disk", 64 * gib, hourPCM192k24, ""},
		{"four hi-res hours on a 64 GiB disk", 64 * gib, fourHoursPCM, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := simulateTempFS(t, tt.capacity, 4<<20)
			done := make(chan struct{})
			server := httptest.NewServer(advertisedBody(tt.length, done))
			defer server.Close()

			nb, _, err := newNavBuffer(server.URL)
			if tt.refuse == "" {
				if err != nil {
					t.Fatalf("newNavBuffer refused a track that fits: %v", err)
				}
				nb.Close()
				return
			}
			if err == nil {
				nb.Close()
				t.Fatal("newNavBuffer accepted a track the temporary filesystem cannot hold")
			}
			requireStorageError(t, err)
			if err.Error() != tt.refuse {
				t.Fatalf("error = %q, want %q", err, tt.refuse)
			}
			if used := spoolUsage(t, dir); used != 0 {
				t.Fatalf("refusal left %d bytes spooled", used)
			}
			if entries, _ := os.ReadDir(dir); len(entries) != 0 {
				t.Fatalf("refusal left %d temporary files", len(entries))
			}
			<-done // the request was cancelled, not left downloading
		})
	}
}

func TestNavBufferSegmentsCountActualBytesAcrossSegments(t *testing.T) {
	const capacity, checkEvery = 1 << 20, 16 << 10
	dir := simulateTempFS(t, capacity, checkEvery)
	// Each segment fits on its own and advertises its own length; only
	// their sum exceeds the budget.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(400<<10))
		_, _ = w.Write(make([]byte, 400<<10))
	}))
	defer server.Close()

	nb, _, err := newNavBufferSegments([]string{server.URL + "/0", server.URL + "/1", server.URL + "/2"})
	if err != nil {
		t.Fatalf("newNavBufferSegments: %v", err)
	}
	defer nb.Close()
	_, readErr := io.Copy(io.Discard, nb.newReader())
	requireStorageError(t, readErr)
	if limit := int64(capacity - capacity/10); spoolUsage(t, dir) > limit+checkEvery+testSpoolChunk {
		t.Fatalf("segments spooled %d bytes past the %d byte limit", spoolUsage(t, dir), limit)
	}
}

func TestNavBufferConcurrentSpoolsShareTheBudget(t *testing.T) {
	const capacity, checkEvery = 1 << 20, 16 << 10
	dir := simulateTempFS(t, capacity, checkEvery)
	server := httptest.NewServer(chunkedBody(700 << 10)) // each fits alone
	defer server.Close()

	errs := make(chan error, 2)
	var buffers []*navBuffer
	for range 2 {
		nb, _, err := newNavBuffer(server.URL)
		if err != nil {
			t.Fatalf("newNavBuffer: %v", err)
		}
		defer nb.Close()
		buffers = append(buffers, nb)
	}
	for _, nb := range buffers {
		go func() {
			_, err := io.Copy(io.Discard, nb.newReader())
			errs <- err
		}()
	}
	stopped := 0
	for range 2 {
		var se *navStorageError
		if err := <-errs; errors.As(err, &se) {
			stopped++
		} else if err != nil {
			t.Fatalf("unexpected read error: %v", err)
		}
	}
	if stopped == 0 {
		t.Fatal("two spools overran the shared temporary filesystem without a storage error")
	}
	if limit := int64(capacity - capacity/10); spoolUsage(t, dir) > limit+2*(checkEvery+testSpoolChunk) {
		t.Fatalf("spools used %d bytes together, past the %d byte limit", spoolUsage(t, dir), limit)
	}
}

func TestNavFFmpegSurfacesStorageStop(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX shell fixtures")
	}
	const capacity, checkEvery = 1 << 20, 16 << 10
	simulateTempFS(t, capacity, checkEvery)
	// A decoder that consumes its whole input and ends cleanly: without the
	// spool error, the stop would look like the natural end of the track.
	bin := t.TempDir()
	writeExecutable(t, filepath.Join(bin, "ffmpeg"), "#!/bin/sh\ncat >/dev/null\n")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	server := httptest.NewServer(chunkedBody(4 << 20))
	defer server.Close()

	nb, _, err := newNavBuffer(server.URL)
	if err != nil {
		t.Fatalf("newNavBuffer: %v", err)
	}
	decoder, _, err := decodeNavFFmpeg(nb, beep.SampleRate(100), 16, 0)
	if err != nil {
		nb.Close()
		t.Fatalf("decodeNavFFmpeg: %v", err)
	}
	samples := make([][2]float64, 64)
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, ok := decoder.Stream(samples); !ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("decoder did not stop")
		}
	}
	requireStorageError(t, decoder.Err())

	path := nb.path
	if err := decoder.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("spool after Close: %v, want removed", err)
	}
}

// stoppingNavDecoder starts the nav FFmpeg decoder, played by the given POSIX
// shell fixture, over a track whose download stops at the storage reserve of
// a simulated 1 MiB temporary filesystem, about 900 kB in.
func stoppingNavDecoder(t *testing.T, fixture string) (*navFFmpegStreamer, *navBuffer) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX shell fixtures")
	}
	simulateTempFS(t, 1<<20, 16<<10)
	bin := t.TempDir()
	writeExecutable(t, filepath.Join(bin, "ffmpeg"), fixture)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	server := httptest.NewServer(chunkedBody(4 << 20))
	t.Cleanup(server.Close)

	nb, _, err := newNavBuffer(server.URL)
	if err != nil {
		t.Fatalf("newNavBuffer: %v", err)
	}
	decoder, _, err := decodeNavFFmpeg(nb, beep.SampleRate(100), 16, 0)
	if err != nil {
		nb.Close()
		t.Fatalf("decodeNavFFmpeg: %v", err)
	}
	t.Cleanup(func() { decoder.Close() })
	return decoder, nb
}

// streamToEnd plays decoder to its end as the speaker would and returns the
// PCM bytes played. Stream runs inside the speaker's lock, so a call that
// does not return within timeout hangs the player; the test fails then, after
// interrupting the decoder so the blocked call and its child can end. ddsonic:
// the played bytes are the frames the position advanced by, as a decoder
// reading ahead returns silence while it waits for FFmpeg; a decoder that
// never ends also fails at timeout (#330 F10).
func streamToEnd(t *testing.T, decoder *navFFmpegStreamer, timeout time.Duration) int64 {
	t.Helper()
	done := make(chan int64, 1)
	var quit atomic.Bool
	go func() {
		samples := make([][2]float64, 512)
		start := decoder.Position()
		for !quit.Load() {
			before := decoder.Position()
			if _, ok := decoder.Stream(samples); !ok {
				break
			}
			if decoder.Position() == before {
				runtime.Gosched() // silence: FFmpeg has nothing yet
			}
		}
		done <- int64(decoder.Position()-start) * pcmFrameSize16
	}()
	select {
	case n := <-done:
		return n
	case <-time.After(timeout):
		quit.Store(true)
		decoder.interrupt()
		<-done
		t.Fatalf("Stream did not reach the end %v after the storage stop", timeout)
		return 0
	}
}

func TestNavFFmpegDrainsDecoderOutputAfterStorageStop(t *testing.T) {
	// Like FFmpeg, the decoder consumes its whole input and then flushes
	// output: 1 MiB, far more than a pipe holds.
	const pending = 1 << 20
	decoder, _ := stoppingNavDecoder(t, "#!/bin/sh\ncat >/dev/null\ndd if=/dev/zero bs=65536 count=16 2>/dev/null\n")

	if got := streamToEnd(t, decoder, 5*time.Second); got != pending {
		t.Fatalf("delivered %d bytes of decoder output, want all %d", got, pending)
	}
	requireStorageError(t, decoder.Err())
}

func TestNavFFmpegPlaysEverySpooledByteBeforeStorageStop(t *testing.T) {
	decoder, nb := stoppingNavDecoder(t, "#!/bin/sh\nexec cat\n")

	got := streamToEnd(t, decoder, 5*time.Second)
	requireStorageError(t, decoder.Err())
	// Whole frames of the spool: the passthrough decoder's PCM is the spool.
	if want := nb.bytesIn.Load() / pcmFrameSize16 * pcmFrameSize16; got != want || want == 0 {
		t.Fatalf("played %d bytes before the storage error, want all %d spooled", got, want)
	}
}

func TestNavFFmpegSeekAfterStorageStopPlaysTheSpool(t *testing.T) {
	decoder, nb := stoppingNavDecoder(t, "#!/bin/sh\nexec cat\n")
	// Let the first decode reach the stop, then seek; the passthrough decoder
	// ignores -ss, so the replacement replays the whole spool.
	samples := make([][2]float64, 512)
	if _, ok := decoder.Stream(samples); !ok {
		t.Fatalf("first Stream ended early: %v", decoder.Err())
	}
	select {
	case <-nb.downloadDone:
	case <-time.After(5 * time.Second):
		t.Fatal("download did not reach the storage stop")
	}
	if err := decoder.Seek(1); err != nil {
		t.Fatalf("Seek: %v", err)
	}
	if err := decoder.Err(); err != nil {
		t.Fatalf("Err after Seek = %v, want none until the replacement drains", err)
	}

	got := streamToEnd(t, decoder, 5*time.Second)
	requireStorageError(t, decoder.Err())
	if want := nb.bytesIn.Load() / pcmFrameSize16 * pcmFrameSize16; got != want {
		t.Fatalf("seeked decode played %d bytes before the storage error, want all %d spooled", got, want)
	}
}

func TestNavFFmpegKeepsAnEarlierDecoderErrorOverStorageStop(t *testing.T) {
	// The decoder rejects the input before the spool reaches the stop.
	decoder, _ := stoppingNavDecoder(t, "#!/bin/sh\nprintf 'bad input\\n' >&2\nexit 9\n")

	streamToEnd(t, decoder, 5*time.Second)
	err := decoder.Err()
	if se := (*navStorageError)(nil); errors.As(err, &se) || err == nil || !strings.Contains(err.Error(), "bad input") {
		t.Fatalf("Err = %v, want the decoder's own failure", err)
	}
}

// The spool may grow until exactly the reserve is left, and not one byte
// further, at the production check interval and on small and large volumes.
func TestNavBufferGrowthStopsAtTheReserveExactly(t *testing.T) {
	const tib = int64(1) << 40
	tests := []struct {
		name               string
		capacity, occupied int64
		limit              int64 // bytes the spool may hold: free space less the reserve
		stop               string
	}{
		// 1 MiB volume: a tenth, 104,857 B, stays free.
		{"small volume", 1 << 20, 0, 943_719, "Temporary storage low, buffering stopped to keep 104.9 kB free"},
		// 1 TiB volume, nearly full: 256 MiB stays free.
		{"large volume", tib, tib - 256<<20 - 1<<20, 1 << 20, "Temporary storage low, buffering stopped to keep 268.4 MB free"},
	}
	for _, tt := range tests {
		for _, extra := range []int64{-1, 0, 1} {
			t.Run(fmt.Sprintf("%s, limit%+d", tt.name, extra), func(t *testing.T) {
				dir := simulateUsedTempFS(t, tt.capacity, tt.occupied, navSpaceCheckBytes)
				size := tt.limit + extra
				server := httptest.NewServer(chunkedBody(int(size)))
				defer server.Close()

				nb, _, err := newNavBuffer(server.URL)
				if err != nil {
					t.Fatalf("newNavBuffer: %v", err)
				}
				defer nb.Close()
				read, readErr := io.Copy(io.Discard, nb.newReader())
				spooled := spoolUsage(t, dir)
				if extra <= 0 {
					if readErr != nil || read != size || spooled != size {
						t.Fatalf("read %d, spooled %d, err %v; want all %d bytes and EOF", read, spooled, readErr, size)
					}
					return
				}
				requireStorageError(t, readErr)
				if readErr.Error() != tt.stop {
					t.Fatalf("error = %q, want %q", readErr, tt.stop)
				}
				if spooled > tt.limit {
					t.Fatalf("spooled %d bytes, past the %d byte limit", spooled, tt.limit)
				}
				if read != spooled {
					t.Fatalf("reader got %d bytes before the error, want all %d spooled", read, spooled)
				}
			})
		}
	}
}

// An advertised size is refused up front only when it exceeds what can be
// spooled above the reserve; equality fits.
func TestNavBufferAdvertisedSizeAtTheThreshold(t *testing.T) {
	const tib = int64(1) << 40
	tests := []struct {
		name               string
		capacity, occupied int64
		limit              int64
	}{
		{"small volume", 1 << 20, 0, 943_719},
		{"large volume", tib, tib - 256<<20 - 1<<20, 1 << 20},
	}
	for _, tt := range tests {
		for _, extra := range []int64{-1, 0, 1} {
			t.Run(fmt.Sprintf("%s, limit%+d", tt.name, extra), func(t *testing.T) {
				dir := simulateUsedTempFS(t, tt.capacity, tt.occupied, navSpaceCheckBytes)
				done := make(chan struct{})
				server := httptest.NewServer(advertisedBody(tt.limit+extra, done))
				defer server.Close()

				nb, _, err := newNavBuffer(server.URL)
				if extra <= 0 {
					if err != nil {
						t.Fatalf("newNavBuffer refused %d bytes with %d usable: %v", tt.limit+extra, tt.limit, err)
					}
					nb.Close()
					return
				}
				if err == nil {
					nb.Close()
					t.Fatalf("newNavBuffer accepted %d bytes with %d usable", tt.limit+extra, tt.limit)
				}
				if se := requireStorageError(t, err); se.need != tt.limit+1 || se.usable != tt.limit {
					t.Fatalf("refusal = %+v, want need %d, usable %d", se, tt.limit+1, tt.limit)
				}
				if entries, _ := os.ReadDir(dir); len(entries) != 0 {
					t.Fatalf("refusal left %d temporary files", len(entries))
				}
				<-done
			})
		}
	}
}

// With nothing usable above the reserve, a track is refused before a
// temporary file exists, whether or not it advertises its size. With the free
// space unknown, nothing is refused up front.
func TestNavBufferRefusesUpFrontWhenNothingIsUsable(t *testing.T) {
	const capacity = 1 << 20
	tests := []struct {
		name    string
		length  int64 // advertised size, -1 for a chunked response
		unknown bool  // the platform cannot report the free space
		refuse  string
	}{
		{"unknown size at the reserve", -1, false, "Temporary storage low, buffering stopped to keep 104.9 kB free"},
		{"advertised size at the reserve", 1, false, "Not enough temporary storage for this track (needs 1 B, 0 B usable)"},
		{"advertised size, space unknown", 16_588_800_000, true, ""},
		{"unknown size, space unknown", -1, true, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Others occupy everything above the 104,857 B reserve.
			dir := simulateUsedTempFS(t, capacity, capacity-capacity/10, navSpaceCheckBytes)
			if tt.unknown {
				navTempSpace = func(string) (uint64, uint64, bool) { return 0, 0, false }
			}
			done := make(chan struct{})
			var handler http.HandlerFunc
			if tt.length < 0 {
				handler = func(w http.ResponseWriter, r *http.Request) {
					defer close(done)
					w.WriteHeader(http.StatusOK)
					w.(http.Flusher).Flush()
					<-r.Context().Done()
				}
			} else {
				handler = advertisedBody(tt.length, done)
			}
			server := httptest.NewServer(handler)
			defer server.Close()

			nb, _, err := newNavBuffer(server.URL)
			if tt.refuse == "" {
				if err != nil {
					t.Fatalf("newNavBuffer refused with the space unknown: %v", err)
				}
				nb.Close()
				return
			}
			if err == nil {
				nb.Close()
				t.Fatal("newNavBuffer accepted a track with nothing usable")
			}
			requireStorageError(t, err)
			if err.Error() != tt.refuse {
				t.Fatalf("error = %q, want %q", err, tt.refuse)
			}
			if entries, _ := os.ReadDir(dir); len(entries) != 0 {
				t.Fatalf("refusal left %d temporary files", len(entries))
			}
			<-done
		})
	}
}

// playThroughGapless plays decoder through the gapless stage in pulls of the
// given length, as the speaker does, until the stage ends the track: Drained
// with nothing queued, or the swap to a preloaded next track. It returns the
// decoder's error at that moment, when the UI or the outgoing-track record
// reads it. A pull that does not return within timeout hangs the player.
func playThroughGapless(t *testing.T, decoder *navFFmpegStreamer, pull int, preload bool, timeout time.Duration) error {
	t.Helper()
	g := &gaplessStreamer{}
	g.Replace(decoder)
	swapped := false
	var atSwap error
	if preload {
		g.SetNext(generators.Silence(-1))
		g.onSwap = func(uint64) {
			swapped = true
			atSwap = decoder.Err()
		}
	}
	done := make(chan error, 1)
	go func() {
		samples := make([][2]float64, pull)
		for {
			g.Stream(samples)
			if swapped {
				done <- atSwap
				return
			}
			if g.Drained() {
				done <- decoder.Err()
				return
			}
		}
	}()
	select {
	case err := <-done:
		return err
	case <-time.After(timeout):
		decoder.interrupt()
		t.Fatalf("gapless stage still playing %v after the storage stop", timeout)
		return nil
	}
}

// The gapless stage ends a track on its first short read, so a storage stop
// must be reported by then, whatever the device pull length, or the stop
// plays as the natural end of the track and the queue advances.
func TestNavFFmpegStorageStopReachesTheGaplessStage(t *testing.T) {
	// The decoder consumes its whole input, then flushes 1 MiB of output:
	// 262144 frames, a multiple of 512 but not of 500 or 384.
	const fixture = "#!/bin/sh\ncat >/dev/null\ndd if=/dev/zero bs=65536 count=16 2>/dev/null\n"
	for _, pull := range []int{512, 500, 384} {
		for _, preload := range []bool{false, true} {
			t.Run(fmt.Sprintf("pull %d preload %v", pull, preload), func(t *testing.T) {
				decoder, nb := stoppingNavDecoder(t, fixture)
				requireStorageError(t, playThroughGapless(t, decoder, pull, preload, 10*time.Second))

				path := nb.path
				closed := make(chan error, 1)
				go func() { closed <- decoder.Close() }()
				select {
				case err := <-closed:
					if err != nil {
						t.Fatalf("Close: %v", err)
					}
				case <-time.After(5 * time.Second):
					t.Fatal("Close still blocked after the gapless stage ended the track")
				}
				if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("spool after Close: %v, want removed", err)
				}
			})
		}
	}
}

func TestNavFFmpegGaplessStageKeepsTheDecoderFailureFirst(t *testing.T) {
	// The decoder fails after 250 frames of output, before the spool reaches
	// the stop; 64-frame pulls end the track on a short read.
	const fixture = "#!/bin/sh\nhead -c 1000 >/dev/null\ndd if=/dev/zero bs=1000 count=1 2>/dev/null\nprintf 'bad input\\n' >&2\nexit 9\n"
	for _, preload := range []bool{false, true} {
		t.Run(fmt.Sprintf("preload %v", preload), func(t *testing.T) {
			decoder, _ := stoppingNavDecoder(t, fixture)
			err := playThroughGapless(t, decoder, 64, preload, 10*time.Second)
			if se := (*navStorageError)(nil); errors.As(err, &se) || err == nil || !strings.Contains(err.Error(), "bad input") {
				t.Fatalf("Err at the end of the track = %v, want the decoder's own failure", err)
			}
		})
	}
}
