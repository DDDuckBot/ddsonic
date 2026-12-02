package spotify

// ddsonic (#168): librespot's real Vorbis decoder, over real (synthetic) Ogg
// Vorbis files, is closed by ddsonic now that its teardown order is fixed
// (patches/go-librespot/0004-vorbis-teardown-order.patch). These tests run
// only that fixed path: the unpatched Close is never called.

import (
	"context"
	"errors"
	"io"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	librespot "github.com/devgianlu/go-librespot"
	librespotPlayer "github.com/devgianlu/go-librespot/player"
	"github.com/devgianlu/go-librespot/vorbis"
)

const vorbisCloseRepeats = 5

// sineStereoOgg is upstream go-librespot's own synthetic Vorbis test file
// (testdata/FIXTURES.md): 3 s of a 440 Hz sine, 14,429 bytes, its pages
// 200 ms long. Its last page declares 132,352 frames, all of which the
// decoder delivers with SDK patch 0005, the last short chunk's included
// (vorbis_tail_ddsonic_test.go).
const (
	sineStereoOgg      = "sine_stereo.ogg.bin"
	sineStereoPairs    = 132352
	sineStereoMaxPulls = 2 * sineStereoPairs / 512
)

// orderedVorbis is the real decoder; it notes, at its Close, whether the
// stream's transport had already been ended.
type orderedVorbis struct {
	*vorbis.Decoder
	transportEnded func() bool
	closes         atomic.Int32
	endedFirst     atomic.Bool
}

func (d *orderedVorbis) Close() {
	if d.closes.Add(1) == 1 {
		d.endedFirst.Store(d.transportEnded())
	}
	d.Decoder.Close()
}

// The open's result reaches its one disposer at each handoff point, and that
// disposer ends the HTTP lifetime first, then closes the real Vorbis decoder
// once: the caller after a publication, the worker when the caller gave up
// first, whether by its cancellation or by its session's replacement.
func TestVorbisDisposalEndsTransportFirstAndClosesOnce(t *testing.T) {
	cases := []struct {
		name, point string
		replace     bool // the session is replaced rather than the caller cancelling
		want        error
	}{
		{"cancelled after publication", "caller-before-accept", false, context.Canceled},
		{"session replaced after publication", "caller-before-accept", true, errSessionChanged},
		{"cancelled at the worker's send", "worker-published", false, context.Canceled},
		{"cancelled before publication: the worker disposes", "worker-before-publish", false, context.Canceled},
		{"session replaced before publication: the worker disposes", "worker-before-publish", true, errSessionChanged},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for i := range vorbisCloseRepeats {
				k := newPlayKit(t)
				var client atomic.Pointer[http.Client]
				ended := func() bool {
					cl := client.Load()
					return cl != nil && cl.Transport.(streamContextTransport).ctx.Err() != nil
				}
				d, err := vorbis.New(&librespot.NullLogger{}, fixture(t, "tone.ogg.bin"), nil, 1)
				if err != nil {
					t.Fatal(err)
				}
				src := &orderedVorbis{Decoder: d, transportEnded: ended}
				k.open = func(_ *playback, _ context.Context, cl *http.Client) (*librespotPlayer.Stream, error) {
					client.Store(cl)
					return &librespotPlayer.Stream{Source: src}, nil
				}
				s := goodSession()
				ctx, cancel := context.WithCancel(context.Background())
				reached, release := hookAt(c.point)
				open := openAsync(s, ctx)
				<-reached
				if c.replace {
					s.Close()
				} else {
					cancel()
				}
				if c.point == "worker-published" {
					time.Sleep(10 * time.Millisecond) // the caller is at its own swap, which fails
				}
				if c.point == "worker-before-publish" {
					// the caller returns while the worker is held
					if o := within(t, "the open", open); !errors.Is(o.err, c.want) || o.stream != nil {
						t.Fatalf("open #%d = %v, %v; want %v and no stream", i+1, o.stream, o.err, c.want)
					}
					release()
				} else {
					release()
					if o := within(t, "the open", open); !errors.Is(o.err, c.want) || o.stream != nil {
						t.Fatalf("open #%d = %v, %v; want %v and no stream", i+1, o.stream, o.err, c.want)
					}
				}
				s.Close()
				cancel()
				builds.Wait()
				tails.Wait()
				if n := src.closes.Load(); n != 1 {
					t.Fatalf("open #%d: the decoder was closed %d times, want once", i+1, n)
				}
				if !src.endedFirst.Load() {
					t.Fatalf("open #%d: the decoder was closed before the HTTP lifetime ended", i+1)
				}
				if _, err := d.Read(make([]float32, 16)); err == nil {
					t.Fatalf("open #%d: the decoder reads after its Close", i+1)
				}
			}
		})
	}
}

// recordCloses replaces closeAcceptedDecoder for one test; got reports the
// closes and whether the stream's I/O was cancelled before each.
func recordCloses(t *testing.T, cancelled *atomic.Bool) (got func() (n int, cancelledFirst bool, last io.Closer)) {
	t.Helper()
	var mu sync.Mutex
	var closes []io.Closer
	first := true
	orig := closeAcceptedDecoder
	closeAcceptedDecoder = func(c io.Closer) {
		mu.Lock()
		closes = append(closes, c)
		first = first && cancelled.Load()
		mu.Unlock()
		orig(c)
	}
	t.Cleanup(func() { closeAcceptedDecoder = orig })
	return func() (int, bool, io.Closer) {
		mu.Lock()
		defer mu.Unlock()
		var last io.Closer
		if len(closes) > 0 {
			last = closes[len(closes)-1]
		}
		return len(closes), first, last
	}
}

// An accepted Vorbis stream's decoder is closed once by the streamer, after
// its I/O was cancelled: when it was played to its end and then closed (a
// normal completion), and when it is closed, twice at once, while the
// decoder is inside a read (a stop or a replacement by the next track),
// where Close waits for that read before it closes the decoder.
func TestAcceptedVorbisDecoderIsClosedOnce(t *testing.T) {
	t.Run("played to its end", func(t *testing.T) {
		for i := range vorbisCloseRepeats {
			var cancelled atomic.Bool
			got := recordCloses(t, &cancelled)
			in := fixture(t, sineStereoOgg)
			d, err := vorbis.New(&librespot.NullLogger{}, in, nil, 1)
			if err != nil {
				t.Fatal(err)
			}
			// Pulled through the streamer's own Stream, not the prefetching
			// playback streamer: every sample counted is one the decoder
			// returned, and a prefetch's silence is never among them.
			s := newSpotifyStreamer(&librespotPlayer.Stream{Source: d}, func() { cancelled.Store(true) })
			deadline := time.Now().Add(5 * time.Second)
			buf := make([][2]float64, 512)
			var pairs, nonZero, pulls int
			for {
				n, ok := s.Stream(buf)
				if !ok {
					break
				}
				pairs += n
				for _, p := range buf[:n] {
					if p[0] != 0 || p[1] != 0 {
						nonZero++
					}
				}
				if pulls++; pulls > sineStereoMaxPulls || time.Now().After(deadline) {
					t.Fatalf("play #%d: the stream did not end (%d pulls)", i+1, pulls)
				}
			}
			// The end was the decoder's clean io.EOF: the streamer is not
			// closing and kept no error.
			if err := s.Err(); err != nil {
				t.Fatalf("play #%d: the stream ended with %v, want a clean end", i+1, err)
			}
			if pairs != sineStereoPairs || nonZero < sineStereoPairs/2 {
				t.Fatalf("play #%d: %d pairs decoded, %d non-zero; want the %d the stream declares, mostly non-zero", i+1, pairs, nonZero, sineStereoPairs)
			}
			if i == 0 {
				t.Logf("decoded %d pairs, %d non-zero, in %d pulls, to a clean end", pairs, nonZero, pulls)
			}
			if n, _, _ := got(); n != 0 {
				t.Fatalf("play #%d: the decoder was closed before the stream was", i+1)
			}
			for range 2 {
				if !returnsIn(5*time.Second, func() { _ = s.Close() }) {
					t.Fatalf("play #%d: Close did not return", i+1)
				}
			}
			n, cancelledFirst, last := got()
			if n != 1 || !cancelledFirst || last != io.Closer(acceptedVorbis{d}) {
				t.Fatalf("play #%d: %d closes, cancelled first %t, of %v; want one, after the cancellation, of the decoder", i+1, n, cancelledFirst, last)
			}
			if _, err := d.Read(make([]float32, 16)); err == nil {
				t.Fatalf("play #%d: the decoder reads after its Close", i+1)
			}
		}
	})

	t.Run("closed during a read", func(t *testing.T) {
		for i := range vorbisCloseRepeats {
			var cancelled atomic.Bool
			got := recordCloses(t, &cancelled)
			in := &gatedInput{Reader: fixture(t, "tone.ogg.bin")}
			d, err := vorbis.New(&librespot.NullLogger{}, in, nil, 1)
			if err != nil {
				t.Fatal(err)
			}
			entered, release := in.arm()
			t.Cleanup(release)
			// The stream's cancel is what frees a read held on its transport.
			s := newPlaybackStreamer(newSpotifyStreamer(&librespotPlayer.Stream{Source: d}, func() {
				cancelled.Store(true)
				release()
			}))
			pumped := pumpUntil(s, entered)
			awaitClosed(t, entered, "the decoder's read")
			if n, _, _ := got(); n != 0 {
				t.Fatalf("read #%d: the decoder was closed while held", i+1)
			}
			var wg sync.WaitGroup
			for range 2 {
				wg.Go(func() {
					if !returnsIn(5*time.Second, func() { _ = s.Close() }) {
						t.Error("Close did not return")
					}
				})
			}
			wg.Wait()
			awaitClosed(t, pumped, "the pump")
			n, cancelledFirst, last := got()
			if n != 1 || !cancelledFirst || last != io.Closer(acceptedVorbis{d}) {
				t.Fatalf("read #%d: %d closes, cancelled first %t, of %v; want one, after the cancellation, of the decoder", i+1, n, cancelledFirst, last)
			}
			if _, err := d.Read(make([]float32, 16)); err == nil {
				t.Fatalf("read #%d: the decoder reads after its Close", i+1)
			}
		}
	})
}

// A bare *vorbis.Decoder, as librespot's player hands it out (no counting
// wrapper), that is never accepted reaches releaseDecoder's Close through
// the open's own disposal, however the open ended: afterwards the decoder
// itself refuses to read, as only its Close makes it.
func TestBareVorbisIsClosedWhenNotAccepted(t *testing.T) {
	for _, how := range []string{"cancelled", "retired"} {
		t.Run(how, func(t *testing.T) {
			want := map[string]error{"cancelled": context.Canceled, "retired": errSessionChanged}[how]
			for i := range vorbisCloseRepeats {
				d, err := vorbis.New(&librespot.NullLogger{}, fixture(t, sineStereoOgg), nil, 1)
				if err != nil {
					t.Fatal(err)
				}
				if err := notAccepted(t, how, d); !errors.Is(err, want) {
					t.Fatalf("open #%d = %v, want %v", i+1, err, want)
				}
				if _, err := d.Read(make([]float32, 16)); err == nil {
					t.Fatalf("open #%d: the bare decoder reads after its disposal", i+1)
				}
			}
		})
	}
}
