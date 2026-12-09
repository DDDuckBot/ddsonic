package player

import (
	"bytes"
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"testing/iotest"
	"time"

	"github.com/gopxl/beep/v2"
)

// ddsonic: Ogg FLAC stations. Offline: the stations are local test servers
// serving synthesized Ogg pages, and ffmpeg is a shell fixture that records
// its arguments and the bytes it was fed. No real ffmpeg is needed.

// testOggCRC is the Ogg page checksum (CRC-32, polynomial 0x04c11db7, no
// reflection, zero initial value), computed bit by bit.
func testOggCRC(b []byte) uint32 {
	var crc uint32
	for _, c := range b {
		crc ^= uint32(c) << 24
		for range 8 {
			if crc&0x80000000 != 0 {
				crc = crc<<1 ^ 0x04c11db7
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}

const (
	oggContinued = 0x01
	oggBOS       = 0x02
	oggEOS       = 0x04
)

// testOggPage is one Ogg page carrying the given complete packets.
func testOggPage(flags byte, serial, seq uint32, packets ...[]byte) []byte {
	var lacing, payload []byte
	for _, pkt := range packets {
		n := len(pkt)
		for n >= 255 {
			lacing = append(lacing, 255)
			n -= 255
		}
		lacing = append(lacing, byte(n))
		payload = append(payload, pkt...)
	}
	h := []byte("OggS")
	h = append(h, 0, flags)
	h = binary.LittleEndian.AppendUint64(h, 0)
	h = binary.LittleEndian.AppendUint32(h, serial)
	h = binary.LittleEndian.AppendUint32(h, seq)
	h = binary.LittleEndian.AppendUint32(h, 0) // checksum, filled below
	h = append(h, byte(len(lacing)))
	page := append(append(h, lacing...), payload...)
	binary.LittleEndian.PutUint32(page[22:], testOggCRC(page))
	return page
}

// testOggFLACHead is the first packet of an Ogg FLAC stream: the mapping
// header and STREAMINFO of rate, channels and bits per sample.
func testOggFLACHead(rate, channels, bits int) []byte {
	pkt := []byte{0x7f, 'F', 'L', 'A', 'C', 1, 0, 0, 1, 'f', 'L', 'a', 'C', 0, 0, 0, 34}
	pkt = binary.BigEndian.AppendUint16(pkt, 4096) // min block
	pkt = binary.BigEndian.AppendUint16(pkt, 4096) // max block
	pkt = append(pkt, 0, 0, 0, 0, 0, 0)            // min, max frame size: unknown
	packed := uint64(rate)<<44 | uint64(channels-1)<<41 | uint64(bits-1)<<36
	pkt = binary.BigEndian.AppendUint64(pkt, packed) // total samples: unknown (live)
	return append(pkt, make([]byte, 16)...)          // MD5: unset
}

// testOggFLACStream is a short Ogg FLAC logical stream: its head page, the
// comment header and some audio pages. The audio is filler: the ffmpeg
// fixture does not decode it.
func testOggFLACStream(serial uint32, rate, channels, bits int, eos bool) []byte {
	comment := append([]byte{0x84, 0, 0, 8}, make([]byte, 8)...) // last block, VORBIS_COMMENT
	out := testOggPage(oggBOS, serial, 0, testOggFLACHead(rate, channels, bits))
	out = append(out, testOggPage(0, serial, 1, comment)...)
	for i := range 4 {
		flags := byte(0)
		if eos && i == 3 {
			flags = oggEOS
		}
		out = append(out, testOggPage(flags, serial, uint32(2+i), bytes.Repeat([]byte{0xff, 0xf8, byte(i)}, 300))...)
	}
	return out
}

// oggStation serves body once per request as a live chunked stream of
// contentType with no length, counting requests.
func oggStation(t *testing.T, contentType string, body []byte) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", contentType)
		w.WriteHeader(http.StatusOK)
		for i := 0; i < len(body); i += 100 {
			_, _ = w.Write(body[i:min(i+100, len(body))])
			w.(http.Flusher).Flush()
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &requests
}

// fakeStreamFFmpeg installs an ffmpeg fixture that records its arguments,
// writes one PCM frame, copies its stdin to a file and then stays running
// like a live decode. It returns the paths of the arguments and stdin.
func fakeStreamFFmpeg(t *testing.T) (argsPath, stdinPath string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX shell fixtures")
	}
	dir := t.TempDir()
	argsPath = filepath.Join(dir, "ffmpeg-args")
	stdinPath = filepath.Join(dir, "ffmpeg-stdin")
	writeExecutable(t, filepath.Join(dir, "ffmpeg"), `#!/bin/sh
printf '%s\n' "$*" >> "$FFMPEG_ARGS"
printf '\000\100\000\300'
cat > "$FFMPEG_STDIN"
exec sleep 30
`)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FFMPEG_ARGS", argsPath)
	t.Setenv("FFMPEG_STDIN", stdinPath)
	return argsPath, stdinPath
}

func readFileEventually(t *testing.T, path string, want []byte) []byte {
	t.Helper()
	var got []byte
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		got, _ = os.ReadFile(path)
		if bytes.Equal(got, want) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	return got
}

// An extensionless application/ogg station whose stream is FLAC in Ogg:
// one connection, its own body fed to ffmpeg whole, and the source reported
// from that body's STREAMINFO, apart from the output format.
func TestOggFLACStationDecodesItsOwnBodyAndReportsItsSource(t *testing.T) {
	argsPath, stdinPath := fakeStreamFFmpeg(t)
	body := testOggFLACStream(7, 48000, 2, 24, false)
	srv, requests := oggStation(t, "application/ogg", body)
	url := srv.URL + "/stream"

	p := &Player{sr: beep.SampleRate(44100), bitDepth: 16}
	tp, err := p.buildPipeline(url)
	if err != nil {
		t.Fatalf("buildPipeline: %v", err)
	}
	defer tp.close()

	if _, ok := tp.decoder.(*ffmpegPipeStreamer); !ok {
		t.Fatalf("decoder = %T, want the piped ffmpeg decoder", tp.decoder)
	}
	if got := readFileEventually(t, stdinPath, body); !bytes.Equal(got, body) {
		t.Fatalf("ffmpeg was fed %d bytes, want the station's %d bytes unchanged", len(got), len(body))
	}
	args, _ := os.ReadFile(argsPath)
	if lines := strings.Count(string(args), "\n"); lines != 1 || !strings.Contains(string(args), "-i pipe:0") || strings.Contains(string(args), url) {
		t.Fatalf("ffmpeg runs = %q, want one run reading stdin, never the URL", args)
	}
	if n := requests.Load(); n != 1 {
		t.Fatalf("station requests = %d, want 1", n)
	}

	p.current = tp
	path, got, ok := p.DetectedSource()
	want := SourceFormat{Codec: "Ogg FLAC", SampleRate: 48000, Channels: 2, BitDepth: 24}
	if !ok || path != url || got != want {
		t.Fatalf("DetectedSource = %q %+v %v, want %q %+v true", path, got, ok, url, want)
	}
	if tp.format.SampleRate != 44100 || tp.format.NumChannels != 2 || tp.format.Precision != 2 {
		t.Fatalf("output format = %+v, want the device's 44.1 kHz stereo s16", tp.format)
	}
}

// Anything that is not a checksummed Ogg FLAC head keeps the existing path:
// the Vorbis decoder is tried on the body, then ffmpeg opens the URL, and no
// source is reported for either.
func TestOggStationsThatAreNotOggFLACKeepTheFallback(t *testing.T) {
	head := testOggFLACHead(48000, 2, 24)
	corrupt := testOggPage(oggBOS, 7, 0, head)
	corrupt[22] ^= 0xff
	zeroRate := testOggFLACHead(48000, 2, 24)
	zeroRate[17+10], zeroRate[17+11], zeroRate[17+12] = 0, 0, zeroRate[17+12]&0x0f
	vorbis := append([]byte{1}, []byte("vorbis")...)
	vorbis = append(vorbis, make([]byte, 23)...)
	for _, tt := range []struct {
		name string
		body []byte
	}{
		{"Vorbis head", testOggPage(oggBOS, 7, 0, vorbis)},
		{"damaged checksum", corrupt},
		{"no sample rate", testOggPage(oggBOS, 7, 0, zeroRate)},
		{"head page with two packets", testOggPage(oggBOS, 7, 0, head, []byte{0x84, 0, 0, 0})},
		{"mapping version 2", testOggPage(oggBOS, 7, 0, append(append([]byte{}, head[:5]...), append([]byte{2}, head[6:]...)...))},
		{"not Ogg", []byte("this is not an Ogg stream at all, just text")},
		{"truncated head", testOggPage(oggBOS, 7, 0, head)[:40]},
	} {
		t.Run(tt.name, func(t *testing.T) {
			argsPath, _ := fakeStreamFFmpeg(t)
			srv, requests := oggStation(t, "application/ogg", tt.body)
			url := srv.URL + "/stream"

			p := &Player{sr: beep.SampleRate(44100), bitDepth: 16}
			tp, err := p.buildPipeline(url)
			if err != nil {
				t.Fatalf("buildPipeline: %v", err)
			}
			defer tp.close()
			args, _ := os.ReadFile(argsPath)
			if !strings.Contains(string(args), "-i "+url+" ") {
				t.Fatalf("ffmpeg runs = %q, want the existing URL fallback", args)
			}
			// The fixture ffmpeg does not fetch the URL it is given.
			if n := requests.Load(); n != 1 {
				t.Fatalf("station requests from the player = %d, want 1", n)
			}
			p.current = tp
			if path, got, ok := p.DetectedSource(); ok {
				t.Fatalf("DetectedSource = %q %+v, want nothing", path, got)
			}
		})
	}
}

// What the Vorbis decoder is given is the body, first page included.
func TestOggReaderReadsBackWhatItPrimed(t *testing.T) {
	vorbis := append([]byte{1}, []byte("vorbis")...)
	body := append(testOggPage(oggBOS, 3, 0, append(vorbis, make([]byte, 23)...)), bytes.Repeat([]byte{9}, 2000)...)
	r := newOggFLACReader(io.NopCloser(iotest.HalfReader(bytes.NewReader(body))))
	if r.prime() {
		t.Fatal("a Vorbis head was taken for Ogg FLAC")
	}
	r.stopWatching()
	got, err := io.ReadAll(r)
	if err != nil || !bytes.Equal(got, body) {
		t.Fatalf("read back %d bytes (%v), want the %d bytes sent", len(got), err, len(body))
	}
}

// The source follows the logical stream being read, through pages split
// across reads, and is dropped once the body can no longer be followed.
func TestOggFLACSourceFollowsTheStreamRead(t *testing.T) {
	first := testOggFLACStream(1, 48000, 2, 24, true)
	second := testOggFLACStream(2, 44100, 1, 16, true)
	vorbis := append([]byte{1}, []byte("vorbis")...)
	vorbisHead := testOggPage(oggBOS, 3, 0, append(vorbis, make([]byte, 23)...))
	open := testOggFLACStream(4, 96000, 2, 24, false)
	interleaved := testOggPage(oggBOS, 5, 0, testOggFLACHead(44100, 2, 16))

	hi := SourceFormat{Codec: "Ogg FLAC", SampleRate: 48000, Channels: 2, BitDepth: 24}
	lo := SourceFormat{Codec: "Ogg FLAC", SampleRate: 44100, Channels: 1, BitDepth: 16}
	hd := SourceFormat{Codec: "Ogg FLAC", SampleRate: 96000, Channels: 2, BitDepth: 24}
	steps := []struct {
		name  string
		bytes []byte
		want  SourceFormat
	}{
		{"first stream", first, hi},
		{"chained FLAC stream", second, lo},
		{"chained Vorbis stream", vorbisHead, SourceFormat{}},
		{"Vorbis stream continues", testOggPage(oggEOS, 3, 1, []byte{1, 2, 3}), SourceFormat{}},
		{"FLAC again", open, hd},
		{"interleaved head", interleaved, SourceFormat{}},
		{"FLAC after losing track", testOggFLACStream(6, 48000, 2, 24, false), SourceFormat{}},
	}
	var body []byte
	for _, s := range steps {
		body = append(body, s.bytes...)
	}
	r := newOggFLACReader(io.NopCloser(iotest.OneByteReader(bytes.NewReader(body))))
	if !r.prime() {
		t.Fatal("the first head was not taken for Ogg FLAC")
	}
	if got := r.detected(); got != hi {
		t.Fatalf("after prime: %+v, want %+v", got, hi)
	}
	read := 0
	for _, s := range steps {
		chunk := make([]byte, len(s.bytes))
		if _, err := io.ReadFull(r, chunk); err != nil {
			t.Fatalf("%s: %v", s.name, err)
		}
		if !bytes.Equal(chunk, body[read:read+len(chunk)]) {
			t.Fatalf("%s: bytes changed in passing", s.name)
		}
		read += len(chunk)
		if got := r.detected(); got != s.want {
			t.Fatalf("%s: detected %+v, want %+v", s.name, got, s.want)
		}
	}
}

func TestOggFLACSourceDroppedOnGarbage(t *testing.T) {
	body := append(testOggFLACStream(1, 48000, 2, 24, false), []byte("garbage, not a page header......")...)
	r := newOggFLACReader(io.NopCloser(bytes.NewReader(body)))
	if !r.prime() {
		t.Fatal("not taken for Ogg FLAC")
	}
	if got, err := io.ReadAll(r); err != nil || !bytes.Equal(got, body) {
		t.Fatalf("read %d bytes (%v), want %d unchanged", len(got), err, len(body))
	}
	if got := r.detected(); got != (SourceFormat{}) {
		t.Fatalf("after garbage: %+v, want nothing", got)
	}
}
