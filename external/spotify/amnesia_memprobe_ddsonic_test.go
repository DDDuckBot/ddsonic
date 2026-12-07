//go:build memprobe && linux

package spotify

// Duck Amnesia (#168, #184): an opt-in memory probe of a Spotify track's
// lifecycle, from the provider's PlaybackStreamer, the entry point the
// player is given (main.go), down to librespot's real decoders and back to
// ddsonic's disposal. It is not part of the routine suite: it builds only
// with the tag "memprobe" and runs only with AMNESIA_ARM set, one arm per
// fresh process:
//
//	go test -c -tags memprobe -o spotify.memprobe.test ./external/spotify
//	cd external/spotify && AMNESIA_ARM=vorbis/eof ../../spotify.memprobe.test -test.run '^TestAmnesiaMemoryProbe$'
//
// Optional knobs: AMNESIA_FIXTURE (an Ogg Vorbis file for vorbis or pcm,
// e.g. a generated multi-chunk one; the repo fixtures are single-chunk),
// AMNESIA_PACE (speaker at that multiple of real time), AMNESIA_IDLE_EVERY
// (natural reads during the idle), AMNESIA_FORCE=0 (no forced GC at the
// marks). Small residuals need GLIBC_TUNABLES=glibc.malloc.tcache_count=0:
// glibc.malloc.arena_max=1 and long marks: tcache and per-thread arenas
// otherwise hide them. Prerequisites and how to read the output:
// docs/ddsonic/memory-probe.md.
//
// What is real and what stands in:
//   - Real: SpotifyProvider.PlaybackStreamer, Session.NewStream (its
//     accept, abandon and dispose paths), newSpotifyStreamer and the
//     prefetch fill goroutine, spotifyStreamer.Close and its concrete
//     decoder switch, disposeStream/releaseDecoder/releaseInput, bundle
//     retirement and its tail; librespot's HttpChunkedReader on the open's
//     own stream client (newSpotifyStreamHTTPClient over
//     http.DefaultTransport) against a loopback HTTP server; librespot's
//     AES decryptor; vorbis.ExtractMetadataPage, vorbis.New and mp3.New,
//     exactly as Player.NewStream calls them, so the accepted source is a
//     *vorbis.Decoder or *mp3.Decoder and nothing wraps it.
//   - Stands in (the existing test variables): playerNewStream does the
//     decoder half of librespot's Player.NewStream only (no metadata, key,
//     storage resolve or access point); accessPointDone/closeAccessPoint
//     are a channel per bundle; closeLibrespot does nothing (there is no
//     librespot session or player); openHook places the two unaccepted
//     endings deterministically. closeAcceptedDecoder is replaced by a
//     call-through that counts, or, in the noclose positive control, by a
//     counter that does not close.
//   - Synthetic: the audio is the repo's fixtures (FIXTURES.md) or, for
//     vorbis and pcm, the AMNESIA_FIXTURE file, made Spotify-shaped (Vorbis
//     metadata page) and AES-encrypted with a probe key. The "speaker"
//     pulls the prefetch stream in 512-pair pulls and keeps nothing it
//     pulls: as fast as it can by default (accelerated), or at AMNESIA_PACE
//     times real time.
//
// State the probe keeps is bounded: counters, one channel per live bundle
// (removed once the bundle's tail ends), the fixture bytes.

import (
	"bytes"
	"cmp"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	librespot "github.com/devgianlu/go-librespot"
	"github.com/devgianlu/go-librespot/audio"
	"github.com/devgianlu/go-librespot/mp3"
	librespotPlayer "github.com/devgianlu/go-librespot/player"
	metadatapb "github.com/devgianlu/go-librespot/proto/spotify/metadata"
	"github.com/devgianlu/go-librespot/session"
	"github.com/devgianlu/go-librespot/vorbis"
	"github.com/gopxl/beep/v2"

	"github.com/bjarneo/cliamp/external/spotify/internal/memprobe"
)

// amnFixtures are the repo fixtures the probe plays, with the SHA-256
// FIXTURES.md records. "pcm" plays the Vorbis file's bytes through a pure Go
// source: the transport, decryptor and prefetch, no native decoder.
var amnFixtures = map[string]struct{ file, sha string }{
	"vorbis": {"sine_stereo.ogg.bin", "31be8f70f952940702bb11a8c261c69c25c078cf20c619a4217ddce7feb3f79a"},
	"mp3":    {"tone.mp3.bin", "b16bcb6e2314362e98d93511e5b6918fd04ab9f6719531b8e3043e8a1dc03b8c"},
	"pcm":    {"sine_stereo.ogg.bin", "31be8f70f952940702bb11a8c261c69c25c078cf20c619a4217ddce7feb3f79a"},
}

// amnKey is a synthetic AES key, not a Spotify one; amnIV is librespot's
// public base IV (audio/decryptor.go).
var (
	amnKey = []byte("ddsonic-probe-16")
	amnIV  = []byte{0x72, 0xe0, 0x67, 0xfb, 0xdd, 0xcb, 0xcf, 0x77, 0xeb, 0xe8, 0xbc, 0x64, 0x3f, 0x63, 0x0d, 0x93}
)

type amnKit struct {
	t         *testing.T
	codec     string
	raw       []byte // the encrypted file the loopback CDN serves
	url       string
	pcmFrames int64 // the Vorbis file's frames (vorbis, pcm); 0 for mp3

	mu   sync.Mutex
	done map[*playback]chan struct{} // live bundles only
	hook func(point string)          // the cycle's openHook, or nil

	opens, inputCloses, decoderCloses, doubleCloses atomic.Int64
	noClose                                         bool
}

// amnInput is a stream's raw input, librespot's chunked reader, with its
// closes counted. Stream.Input is an io.Closer and releaseInput takes one:
// nothing switches on its type.
type amnInput struct {
	*audio.HttpChunkedReader
	k      *amnKit
	closes atomic.Int32
}

func (in *amnInput) Close() error {
	if in.closes.Add(1) > 1 {
		in.k.doubleCloses.Add(1)
	}
	in.k.inputCloses.Add(1)
	return in.HttpChunkedReader.Close()
}

// amnPCM is a pure Go AudioSource over the decrypted input: it reads the
// file round and round, through the chunked reader, and plays its bytes as
// quiet non-zero samples. It has no Close: neither disposal closes it.
type amnPCM struct {
	r      io.ReaderAt
	size   int64
	frame  int64
	frames int64
	buf    []byte
}

func (p *amnPCM) Read(out []float32) (int, error) {
	pairs := min(len(out)/2, int(p.frames-p.frame))
	if pairs <= 0 {
		return 0, io.EOF
	}
	if len(p.buf) < pairs {
		p.buf = make([]byte, pairs)
	}
	off := (p.frame * 7) % p.size
	n, err := p.r.ReadAt(p.buf[:min(int64(pairs), p.size-off)], off)
	if n == 0 {
		return 0, fmt.Errorf("pcm source read: %w", err)
	}
	for i := range pairs {
		v := float32(p.buf[i%n]%200+1) / 1024
		out[2*i], out[2*i+1] = v, -v
	}
	p.frame += int64(pairs)
	return pairs * 2, nil
}

func (p *amnPCM) SetPositionMs(ms int64) error {
	p.frame = min(max(ms*spotifySampleRate/1000, 0), p.frames)
	return nil
}

func (p *amnPCM) PositionMs() int64 { return p.frame * 1000 / spotifySampleRate }

// open is the decoder half of librespot's Player.NewStream (player.go),
// on the open's own stream client.
func (k *amnKit) open(ctx context.Context, client *http.Client) (*librespotPlayer.Stream, error) {
	k.opens.Add(1)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	log := &librespot.NullLogger{}
	raw, err := audio.NewHttpChunkedReader(log, client, k.url)
	if err != nil {
		return nil, err
	}
	in := &amnInput{HttpChunkedReader: raw, k: k}
	fail := func(err error) (*librespotPlayer.Stream, error) {
		_ = in.Close()
		return nil, err
	}
	dec, err := audio.NewAesAudioDecryptor(raw, amnKey)
	if err != nil {
		return fail(err)
	}
	var src librespot.AudioSource
	format := metadatapb.AudioFile_OGG_VORBIS_320
	switch k.codec {
	case "vorbis":
		as, meta, err := vorbis.ExtractMetadataPage(log, dec, raw.Size())
		if err != nil {
			return fail(fmt.Errorf("metadata page: %w", err))
		}
		d, err := vorbis.New(log, as, meta, 1)
		if err != nil {
			return fail(err)
		}
		if d.SampleRate != spotifySampleRate || d.Channels != spotifyChannels {
			d.Close()
			return fail(fmt.Errorf("vorbis format %d/%d", d.SampleRate, d.Channels))
		}
		src = d
	case "mp3":
		format = metadatapb.AudioFile_MP3_320
		d, err := mp3.New(log, io.NewSectionReader(dec, 0, raw.Size()), 1)
		if err != nil {
			return fail(err)
		}
		if d.SampleRate != spotifySampleRate || d.Channels != spotifyChannels {
			_ = d.Close()
			return fail(fmt.Errorf("mp3 format %d/%d", d.SampleRate, d.Channels))
		}
		src = d
	case "pcm":
		src = &amnPCM{r: dec, size: raw.Size(), frames: k.pcmFrames}
	default:
		return fail(fmt.Errorf("codec %q", k.codec))
	}
	return &librespotPlayer.Stream{Source: src, Input: in, File: &metadatapb.AudioFile{Format: &format}}, nil
}

func (k *amnKit) doneOf(b *playback) chan struct{} {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.done[b] == nil {
		k.done[b] = make(chan struct{})
	}
	return k.done[b]
}

// forget drops a bundle whose tail has ended.
func (k *amnKit) forget(b *playback) {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.done, b)
}

func (k *amnKit) setHook(h func(string)) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.hook = h
}

// install puts the kit under the package's librespot stand-ins.
func (k *amnKit) install(t *testing.T) {
	origOpen, origAP, origDone, origClose, origHook, origDec := playerNewStream, closeAccessPoint, accessPointDone, closeLibrespot, openHook, closeAcceptedDecoder
	playerNewStream = func(_ *playback, ctx context.Context, client *http.Client, _ librespot.SpotifyId, _ int) (*librespotPlayer.Stream, error) {
		return k.open(ctx, client)
	}
	accessPointDone = func(b *playback) <-chan struct{} { return k.doneOf(b) }
	closeAccessPoint = func(b *playback) {
		ch := k.doneOf(b)
		k.mu.Lock()
		defer k.mu.Unlock()
		select {
		case <-ch:
		default:
			close(ch)
		}
	}
	closeLibrespot = func(*librespotPlayer.Player, *session.Session) {}
	openHook = func(point string) {
		k.mu.Lock()
		h := k.hook
		k.mu.Unlock()
		if h != nil {
			h(point)
		}
	}
	// The concrete switch in spotifyStreamer.Close has run by the time this
	// is called: counting here keeps the decoder's own type in that switch.
	closeAcceptedDecoder = func(d io.Closer) {
		k.decoderCloses.Add(1)
		if !k.noClose {
			_ = d.Close()
		}
	}
	t.Cleanup(func() {
		builds.Wait()
		tails.Wait()
		playerNewStream, closeAccessPoint, accessPointDone, closeLibrespot, openHook, closeAcceptedDecoder = origOpen, origAP, origDone, origClose, origHook, origDec
	})
}

// amnEncrypt makes the file librespot's decryptor reads.
func amnEncrypt(plain []byte) []byte {
	c, _ := aes.NewCipher(amnKey)
	out := make([]byte, len(plain))
	cipher.NewCTR(c, bytes.Clone(amnIV)).XORKeyStream(out, plain)
	return out
}

// amnFile reads the arm's fixture: the repo's, checked against FIXTURES.md,
// or, for vorbis and pcm, the Ogg Vorbis file AMNESIA_FIXTURE names (a
// generated multi-chunk file; its SHA-256 is reported, not checked). It
// returns the encrypted file and, for vorbis and pcm, the Vorbis frame
// count, which the pure Go source plays so its work matches the decoder's.
func amnFile(t *testing.T, codec string) (raw []byte, name, sha string, frames int64) {
	f := amnFixtures[codec]
	path := filepath.Join("testdata", f.file)
	if p := os.Getenv("AMNESIA_FIXTURE"); p != "" {
		if codec != "vorbis" && codec != "pcm" {
			t.Fatalf("AMNESIA_FIXTURE is for vorbis and pcm, not %s", codec)
		}
		path = p
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b)
	sha = hex.EncodeToString(sum[:])
	if path == filepath.Join("testdata", f.file) && sha != f.sha {
		t.Fatalf("fixture %s: sha256 %s, want %s (FIXTURES.md)", f.file, sha, f.sha)
	}
	plain := b
	if codec == "vorbis" || codec == "pcm" {
		frames = lastGranulepos(t, b)
	}
	if codec == "vorbis" {
		plain = withSpotifyMetadata(b, frames)
	}
	raw = amnEncrypt(plain)
	d, _ := audio.NewAesAudioDecryptor(bytes.NewReader(raw), amnKey)
	got := make([]byte, len(raw))
	if _, err := d.ReadAt(got, 0); err != nil && err != io.EOF {
		t.Fatal(err)
	}
	if !bytes.Equal(got, plain) {
		t.Fatalf("%s: the decryptor does not give back the plain file", codec)
	}
	return raw, filepath.Base(path), sha, frames
}

// pulled is what the speaker got from a stream.
type pulled struct {
	audible int  // pairs with a sample louder than -80 dBFS
	ended   bool // Stream said there is no more
}

// amnPace, when > 0, paces the speaker at that multiple of real time
// (AMNESIA_PACE); 0 pulls as fast as the stream gives.
var amnPace float64

// amnStall is how long a pull may go without an audible pair before the
// probe fails.
var amnStall = 20 * time.Second

// amnPull pulls s as the speaker does, 512 pairs at a time, keeping nothing,
// until it ends or, when want > 0, until want audible pairs have come.
// While the prefetch queue is empty Stream gives silence: the pull then
// yields briefly to the fill goroutine. It fails once amnStall has passed
// since the last audible pull (or the start), paced or not.
func amnPull(t testing.TB, s beep.Streamer, want int) pulled {
	var got pulled
	buf := make([][2]float64, 512)
	start, pairs := time.Now(), 0
	deadline := time.Now().Add(amnStall)
	for want <= 0 || got.audible < want {
		if amnPace > 0 {
			due := start.Add(time.Duration(float64(pairs) / spotifySampleRate / amnPace * float64(time.Second)))
			time.Sleep(time.Until(due))
		}
		n, ok := s.Stream(buf)
		pairs += n
		loud := 0
		for i := range n {
			if math.Abs(buf[i][0]) > 1e-4 || math.Abs(buf[i][1]) > 1e-4 {
				loud++
			}
		}
		got.audible += loud
		if loud > 0 {
			deadline = time.Now().Add(amnStall)
		}
		if !ok {
			got.ended = true
			return got
		}
		if loud == 0 {
			if time.Now().After(deadline) {
				t.Fatalf("the stream gave nothing audible for %v", amnStall)
			}
			time.Sleep(200 * time.Microsecond)
		}
	}
	return got
}

// counts are what the cycles did, cumulatively.
type amnCounts struct {
	cycles, accepted, ended, discarded, seeks, stops, restarts int64
	closedMidDecode, closedAfterEnd                            int64
	minAudible, maxAudible                                     int
}

func (c *amnCounts) audible(n int) {
	if c.minAudible == 0 || n < c.minAudible {
		c.minAudible = n
	}
	c.maxAudible = max(c.maxAudible, n)
}

// fillEnded reports whether a prefetch stream's fill goroutine had reached
// the decoder's end when the stream was closed.
func fillEnded(s beep.StreamSeekCloser) bool {
	p, ok := s.(*prefetchedStream)
	if !ok {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.ended
}

func amnMarks(s string) []int {
	var out []int
	for _, f := range strings.Split(s, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(f))
		if err != nil {
			panic(err)
		}
		out = append(out, n)
	}
	return out
}

type amnSample struct {
	label string
	iter  int
	kind  string // natural: read as is; forced: after GC and FreeOSMemory
	vals  map[string]uint64
}

// vmHWM is the peak RSS since the previous sample: each sample resets it
// (/proc/self/clear_refs 5) after reading. Where that reset fails it is the
// peak since the process started; the meta line's vmHWMResets says which.
// The kernel's RSS counters are approximate, so is the interval peak.
var amnColumns = []string{
	"vmRSS", "vmHWM", "rssAnon", "pss", "pssAnon", "privateDirty", "anonHuge",
	"goLive", "goHeapObjects", "goTotal", "goReleased",
	"cInUse", "cArena", "cFree", "fds", "goroutines", "threads",
	"goHeapFree", "goHeapUnused", "goStacks", "goGoal", "goGCs", "cMmap",
}

func amnProcKB(path string, keys map[string]string, into map[string]uint64) {
	b, err := os.ReadFile(path)
	if err != nil {
		return
	}
	for _, l := range strings.Split(string(b), "\n") {
		f := strings.Fields(l)
		if len(f) < 2 {
			continue
		}
		if col, ok := keys[f[0]]; ok {
			v, _ := strconv.ParseUint(f[1], 10, 64)
			if col == "threads" {
				into[col] = v
			} else {
				into[col] = v * 1024
			}
		}
	}
}

// amnHWMResets counts the vmHWM resets that worked, of those tried, and
// keeps the first failure.
var amnHWMResets struct {
	ok, tried int
	err       string
}

func amnRead(label string, iter int, kind string) amnSample {
	if kind == "forced" {
		runtime.GC()
		runtime.GC()
		// vorbis-go frees some C arrays from finalizers on goroutines of
		// their own: let them run, then collect again.
		time.Sleep(200 * time.Millisecond)
		runtime.GC()
		time.Sleep(50 * time.Millisecond)
		debug.FreeOSMemory()
	}
	v := map[string]uint64{}
	amnProcKB("/proc/self/status", map[string]string{"VmRSS:": "vmRSS", "VmHWM:": "vmHWM", "RssAnon:": "rssAnon", "Threads:": "threads"}, v)
	amnProcKB("/proc/self/smaps_rollup", map[string]string{"Pss:": "pss", "Pss_Anon:": "pssAnon", "Private_Dirty:": "privateDirty", "AnonHugePages:": "anonHuge"}, v)
	ms := []metrics.Sample{
		{Name: "/gc/heap/live:bytes"},
		{Name: "/memory/classes/heap/objects:bytes"},
		{Name: "/memory/classes/total:bytes"},
		{Name: "/memory/classes/heap/released:bytes"},
		{Name: "/memory/classes/heap/free:bytes"},
		{Name: "/memory/classes/heap/unused:bytes"},
		{Name: "/memory/classes/heap/stacks:bytes"},
		{Name: "/gc/heap/goal:bytes"},
		{Name: "/gc/cycles/total:gc-cycles"},
	}
	metrics.Read(ms)
	for i, col := range []string{"goLive", "goHeapObjects", "goTotal", "goReleased", "goHeapFree", "goHeapUnused", "goStacks", "goGoal", "goGCs"} {
		if ms[i].Value.Kind() == metrics.KindUint64 {
			v[col] = ms[i].Value.Uint64()
		}
	}
	m := memprobe.ReadMalloc()
	v["cInUse"], v["cArena"], v["cFree"], v["cMmap"] = m.InUse(), m.Arena, m.Fordblks, m.Hblkhd
	ents, _ := os.ReadDir("/proc/self/fd")
	v["fds"] = uint64(len(ents))
	v["goroutines"] = uint64(runtime.NumGoroutine())
	amnHWMResets.tried++
	if err := os.WriteFile("/proc/self/clear_refs", []byte("5"), 0); err != nil {
		amnHWMResets.err = cmp.Or(amnHWMResets.err, err.Error())
	} else {
		amnHWMResets.ok++
	}
	return amnSample{label, iter, kind, v}
}

func amnSlope(xs []int, ys []uint64) float64 {
	n := float64(len(xs))
	var sx, sy, sxx, sxy float64
	for i := range xs {
		x, y := float64(xs[i]), float64(ys[i])
		sx, sy, sxx, sxy = sx+x, sy+y, sxx+x*x, sxy+x*y
	}
	if d := n*sxx - sx*sx; d != 0 {
		return (n*sxy - sx*sy) / d
	}
	return 0
}

// TestAmnesiaMemoryProbe runs one arm, AMNESIA_ARM=<codec>/<lifecycle>:
//
//	codec:     vorbis | mp3 | pcm (no native decoder) | none (idle only)
//	lifecycle: idle     nothing per cycle (process envelope)
//	           eof      play to the natural end, then Close
//	           noclose  as eof, with the accepted decoder never closed
//	                    (positive control: the pre-#168 Vorbis behaviour)
//	           replace  play 0.1 s, then Close (a Next mid-track)
//	           early    Close at the first audible pull (fill likely mid-decode)
//	           seek     play 0.1 s, seek forward, play to the end, Close
//	           stop     play 0.1 s, open the next (preload), Close both
//	           discard  the open is cancelled after librespot returned and
//	                    before it is accepted: the caller disposes
//	           abandon  the caller gives up while the worker is in librespot:
//	                    the worker disposes afterwards
//	           restart  a new session and provider each cycle: play 0.1 s,
//	                    close the provider (the bundle retires under the
//	                    accepted stream), play on to the end, Close
//
// AMNESIA_WARMUP cycles (default 50), then samples at the cumulative cycle
// counts in AMNESIA_MARKS (default 0,100,200,400), each after the cycle's
// work has settled; then AMNESIA_IDLE seconds (default 30) of idle and a
// last sample.
func TestAmnesiaMemoryProbe(t *testing.T) {
	arm := os.Getenv("AMNESIA_ARM")
	if arm == "" {
		t.Skip("AMNESIA_ARM unset: the memory probe is opt-in")
	}
	codec, life, ok := strings.Cut(arm, "/")
	if !ok {
		t.Fatalf("AMNESIA_ARM=%q, want codec/lifecycle", arm)
	}
	env := func(name, def string) string {
		if v := os.Getenv(name); v != "" {
			return v
		}
		return def
	}
	warm, _ := strconv.Atoi(env("AMNESIA_WARMUP", "50"))
	marks := amnMarks(env("AMNESIA_MARKS", "0,100,200,400"))
	idle, _ := strconv.Atoi(env("AMNESIA_IDLE", "30"))
	idleEvery, _ := strconv.Atoi(env("AMNESIA_IDLE_EVERY", "0"))
	amnPace, _ = strconv.ParseFloat(env("AMNESIA_PACE", "0"), 64)
	// AMNESIA_FORCE=0 reads the marks as found only, so no forced GC or
	// FreeOSMemory disturbs the run before the final idle sample.
	forceMarks := env("AMNESIA_FORCE", "1") != "0"

	k := &amnKit{t: t, codec: codec, done: map[*playback]chan struct{}{}, noClose: life == "noclose"}
	fixture, fixtureSHA := "", ""
	if codec != "none" {
		k.raw, fixture, fixtureSHA, k.pcmFrames = amnFile(t, codec)
	}
	cdn := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(k.raw))
	}))
	defer cdn.Close()
	k.url = cdn.URL + "/audio"
	k.install(t)

	// One signed-in session and provider for the process, except restart.
	newProvider := func() (*Session, *SpotifyProvider) {
		sess := goodSession()
		return sess, New(sess, "client", 320)
	}
	sess, prov := newProvider()
	defer func() { prov.Close() }()

	var c amnCounts
	const tenth = spotifySampleRate / 10
	seekTo := map[string]int{"vorbis": 66150, "mp3": 6615, "pcm": 66150}[codec]

	play := func(p *SpotifyProvider) beep.StreamSeekCloser {
		s, _, _, err := p.PlaybackStreamer(testTrackURI)
		if err != nil {
			t.Fatalf("cycle %d: PlaybackStreamer: %v", c.cycles, err)
		}
		if _, ok := s.(*prefetchedStream); !ok {
			t.Fatalf("PlaybackStreamer gave %T, want the prefetch stream", s)
		}
		c.accepted++
		return s
	}
	closeStream := func(s beep.StreamSeekCloser) {
		if fillEnded(s) {
			c.closedAfterEnd++
		} else {
			c.closedMidDecode++
		}
		if err := s.Close(); err != nil {
			t.Fatalf("cycle %d: Close: %v", c.cycles, err)
		}
	}
	toEnd := func(s beep.StreamSeekCloser, before int) {
		got := amnPull(t, s, 0)
		if !got.ended || before+got.audible == 0 {
			t.Fatalf("cycle %d: ended %v with %d audible pairs", c.cycles, got.ended, before+got.audible)
		}
		if err := s.Err(); err != nil {
			t.Fatalf("cycle %d: stream error %v", c.cycles, err)
		}
		c.ended++
		c.audible(before + got.audible)
	}
	unaccepted := func(how string) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		want := k.inputCloses.Load() + 1
		switch how {
		case "discard":
			k.setHook(func(p string) {
				if p == "caller-before-accept" {
					cancel()
				}
			})
		case "abandon":
			gaveUp := make(chan struct{})
			k.setHook(func(p string) {
				switch p {
				case "worker-before-publish":
					cancel()
					<-gaveUp
				case "caller-before-abandon":
					close(gaveUp)
				}
			})
		}
		st, _, err := sess.NewStream(ctx, testTrack, 320)
		k.setHook(nil)
		if st != nil || !errors.Is(err, context.Canceled) {
			t.Fatalf("cycle %d: %s open = %v, %v; want no stream and context.Canceled", c.cycles, how, st, err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for k.inputCloses.Load() < want {
			if time.Now().After(deadline) {
				t.Fatalf("cycle %d: the %s stream was not disposed", c.cycles, how)
			}
			time.Sleep(100 * time.Microsecond)
		}
		c.discarded++
	}

	cycle := func() {
		switch life {
		case "idle":
		case "eof", "noclose":
			s := play(prov)
			toEnd(s, 0)
			closeStream(s)
		case "replace":
			s := play(prov)
			c.audible(amnPull(t, s, tenth).audible)
			closeStream(s)
		case "early":
			s := play(prov)
			c.audible(amnPull(t, s, 1).audible)
			closeStream(s)
		case "seek":
			s := play(prov)
			got := amnPull(t, s, tenth)
			if err := s.Seek(seekTo); err != nil {
				t.Fatalf("cycle %d: Seek: %v", c.cycles, err)
			}
			c.seeks++
			toEnd(s, got.audible)
			closeStream(s)
		case "stop":
			cur := play(prov)
			amnPull(t, cur, tenth)
			next := play(prov) // preloaded: its fill is running
			closeStream(cur)
			closeStream(next)
			c.stops++
		case "discard", "abandon":
			unaccepted(life)
		case "restart":
			s2, p2 := newProvider()
			b := bundleOf(s2)
			s := play(p2)
			got := amnPull(t, s, tenth)
			p2.Close() // the bundle retires; the accepted stream plays on
			toEnd(s, got.audible)
			closeStream(s)
			select {
			case <-b.gone:
			case <-time.After(5 * time.Second):
				t.Fatalf("cycle %d: the retired bundle's tail did not end", c.cycles)
			}
			k.forget(b)
			c.restarts++
		default:
			t.Fatalf("lifecycle %q", life)
		}
		c.cycles++
	}

	// settle waits for the work the cycles started: build workers, bundle
	// tails, idle loopback connections, until the goroutines are back to
	// what they were.
	baseGoroutines := -1
	settle := func() (quiet bool) {
		builds.Wait()
		tails.Wait()
		http.DefaultTransport.(*http.Transport).CloseIdleConnections()
		cdn.CloseClientConnections()
		if baseGoroutines < 0 {
			time.Sleep(100 * time.Millisecond)
			baseGoroutines = runtime.NumGoroutine()
			return true
		}
		deadline := time.Now().Add(5 * time.Second)
		for runtime.NumGoroutine() > baseGoroutines {
			if time.Now().After(deadline) {
				return false
			}
			time.Sleep(10 * time.Millisecond)
		}
		return true
	}
	checkOwned := func() {
		opens, inputs := k.opens.Load(), k.inputCloses.Load()
		if opens != inputs {
			t.Errorf("after %d cycles: %d streams opened, %d inputs closed", c.cycles, opens, inputs)
		}
		if n := k.doubleCloses.Load(); n != 0 {
			t.Errorf("%d inputs were closed more than once", n)
		}
		if d := k.decoderCloses.Load(); life != "noclose" && codec != "pcm" && d != c.accepted {
			t.Errorf("after %d cycles: %d accepted decoders closed, want %d", c.cycles, d, c.accepted)
		}
		k.mu.Lock()
		live := len(k.done)
		k.mu.Unlock()
		if live > 1 {
			t.Errorf("%d bundles are still tracked, want at most the provider's one", live)
		}
	}

	for range warm {
		cycle()
	}
	settle()
	var samples []amnSample
	sample := func(label string, iter int) {
		quiet := settle()
		checkOwned()
		if !quiet {
			t.Errorf("at %s/%d: %d goroutines, %d when settled at the start", label, iter, runtime.NumGoroutine(), baseGoroutines)
		}
		samples = append(samples, amnRead(label, iter, "natural"))
		if forceMarks || label != "mark" {
			samples = append(samples, amnRead(label, iter, "forced"))
		}
	}
	done := 0
	start := time.Now()
	for _, m := range marks {
		for ; done < m; done++ {
			cycle()
		}
		sample("mark", done)
	}
	elapsed := time.Since(start)
	// Idle after the last Stop: nothing playing, nothing forced meanwhile,
	// with natural-only reads every AMNESIA_IDLE_EVERY seconds.
	slept := 0
	for ; idleEvery > 0 && slept+idleEvery < idle; slept += idleEvery {
		time.Sleep(time.Duration(idleEvery) * time.Second)
		samples = append(samples, amnRead(fmt.Sprintf("idle%ds", slept+idleEvery), done, "natural"))
	}
	time.Sleep(time.Duration(idle-slept) * time.Second)
	sample("idle", done)

	frames := "-" // mp3 and none play no Vorbis frame count
	if k.pcmFrames > 0 {
		frames = strconv.FormatInt(k.pcmFrames, 10)
	}
	fmt.Printf("AMN\tmeta\tarm=%s\twarmup=%d\tmarks=%v\tidle=%ds\tidleEvery=%ds\tpace=%g\tgomaxprocs=%d\tgo=%s\tgodebug=%s\tglibcTunables=%s\tcycleSeconds=%.3f\tfixture=%s\tfixtureSHA256=%s\tframes=%s\trawBytes=%d\tforce=%t\tvmHWMResets=%d/%d\tvmHWMResetErr=%s\n",
		arm, warm, marks, idle, idleEvery, amnPace, runtime.GOMAXPROCS(0), runtime.Version(), os.Getenv("GODEBUG"), os.Getenv("GLIBC_TUNABLES"), elapsed.Seconds()/float64(max(done, 1)), fixture, fixtureSHA, frames, len(k.raw), forceMarks, amnHWMResets.ok, amnHWMResets.tried, cmp.Or(amnHWMResets.err, "-"))
	fmt.Printf("AMN\tcounts\tcycles=%d\topens=%d\taccepted=%d\tended=%d\tdiscarded=%d\tseeks=%d\tstops=%d\trestarts=%d\tinputCloses=%d\tdecoderCloses=%d\tclosedMidDecode=%d\tclosedAfterEnd=%d\taudibleMin=%d\taudibleMax=%d\tbaseGoroutines=%d\n",
		c.cycles, k.opens.Load(), c.accepted, c.ended, c.discarded, c.seeks, c.stops, c.restarts, k.inputCloses.Load(), k.decoderCloses.Load(), c.closedMidDecode, c.closedAfterEnd, c.minAudible, c.maxAudible, baseGoroutines)
	fmt.Printf("AMN\theader\tlabel\titer\tkind\t%s\n", strings.Join(amnColumns, "\t"))
	for _, s := range samples {
		row := make([]string, len(amnColumns))
		for i, col := range amnColumns {
			row[i] = strconv.FormatUint(s.vals[col], 10)
		}
		fmt.Printf("AMN\tsample\t%s\t%d\t%s\t%s\n", s.label, s.iter, s.kind, strings.Join(row, "\t"))
	}
	// Slopes over the forced samples at the marks, bytes per cycle.
	var xs []int
	ys := map[string][]uint64{}
	for _, s := range samples {
		if s.label == "mark" && s.kind == "forced" {
			xs = append(xs, s.iter)
			for _, col := range amnColumns {
				ys[col] = append(ys[col], s.vals[col])
			}
		}
	}
	if len(xs) >= 2 && xs[len(xs)-1] > xs[0] {
		var parts []string
		for _, col := range []string{"cInUse", "goLive", "rssAnon", "pss", "vmRSS"} {
			parts = append(parts, fmt.Sprintf("%s=%.1f", col, amnSlope(xs, ys[col])))
		}
		fmt.Printf("AMN\tslope\t%s\t%s\n", arm, strings.Join(parts, "\t"))
	}
}
