package spotify

// ddsonic (#107): librespot's real Vorbis decoder delivers the pages of the
// last, short input chunk (patches/go-librespot/0005-vorbis-short-final-chunk.patch,
// a backport of upstream go-librespot d96f5601708a7b3e25abe7ae378e912cc325ec47).
// The decoder reads its input in 4096-byte chunks; the pinned SDK turned the
// short last one into io.EOF and dropped the pages in it, the end of every
// track. The expected frame counts are the ones each fixture's last page
// declares in its header (testdata/FIXTURES.md), not anything the decoder
// computes.

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	librespot "github.com/devgianlu/go-librespot"
	librespotPlayer "github.com/devgianlu/go-librespot/player"
	"github.com/devgianlu/go-librespot/vorbis"
)

// The frames each fixture's last page declares: sine_stereo.ogg.bin's last
// chunk (bytes 12288-14429) is short and holds its last three pages, and
// tone.ogg.bin (5,072 bytes) is one full chunk and a short one.
var vorbisFixtureFrames = map[string]int64{
	sineStereoOgg:  sineStereoPairs,
	"tone.ogg.bin": 13230,
}

func fixtureBytes(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// lastGranulepos is the frame count an Ogg stream's last page declares.
func lastGranulepos(t *testing.T, data []byte) int64 {
	t.Helper()
	i := bytes.LastIndex(data, []byte("OggS"))
	if i < 0 || len(data) < i+14 {
		t.Fatal("no Ogg page")
	}
	return int64(binary.LittleEndian.Uint64(data[i+6 : i+14]))
}

// readToEnd reads d in reads of size floats until it ends, and returns the
// frames it delivered and the error it ended with.
func readToEnd(t *testing.T, d *vorbis.Decoder, size int) (frames int64, err error) {
	t.Helper()
	buf := make([]float32, size)
	for range 1 << 20 {
		n, err := d.Read(buf)
		frames += int64(n)
		if err != nil {
			return frames / int64(d.Channels), err
		}
	}
	t.Fatal("the decoder never ended")
	return 0, nil
}

// Every frame a stream declares comes out, whatever the size of the reads,
// and the stream ends with a clean io.EOF, which it keeps reporting.
func TestVorbisDecoderDeliversEveryFrame(t *testing.T) {
	for _, name := range []string{sineStereoOgg, "tone.ogg.bin"} {
		data := fixtureBytes(t, name)
		if got := lastGranulepos(t, data); got != vorbisFixtureFrames[name] {
			t.Fatalf("%s declares %d frames, FIXTURES.md %d", name, got, vorbisFixtureFrames[name])
		}
		for _, size := range []int{4096, 3000, 512, 2} {
			d, err := vorbis.New(&librespot.NullLogger{}, bytes.NewReader(data), nil, 1)
			if err != nil {
				t.Fatal(err)
			}
			frames, err := readToEnd(t, d, size)
			if err != io.EOF {
				t.Errorf("%s, reads of %d: ended with %v, want io.EOF", name, size, err)
			}
			if frames != vorbisFixtureFrames[name] {
				t.Errorf("%s, reads of %d: %d frames, want the %d its last page declares", name, size, frames, vorbisFixtureFrames[name])
			}
			for range 3 {
				if n, err := d.Read(make([]float32, 64)); n != 0 || err != io.EOF {
					t.Errorf("%s, reads of %d: a read after the end = %d, %v; want 0, io.EOF", name, size, n, err)
				}
			}
			d.Close()
		}
	}
}

// oggCRC is the Ogg page checksum: CRC-32, polynomial 0x04c11db7, not
// reflected, initial value and final xor 0.
func oggCRC(page []byte) uint32 {
	var crc uint32
	for _, b := range page {
		crc ^= uint32(b) << 24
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

// withSpotifyMetadata puts before an Ogg Vorbis stream the metadata page
// Spotify's files start with (packet type 0x81: a seek table and replay gain),
// which vorbis.ExtractMetadataPage reads and seeking needs. The seek table is
// linear: a position p of the frames maps to about p of the stream's bytes.
func withSpotifyMetadata(stream []byte, frames int64) []byte {
	var pkt bytes.Buffer
	pkt.WriteByte(0x81)
	// Seek table: type 0, samples, bytes, offset index 0 (offset 0), and 100
	// indexes of seekTableLookup's 655, so entry i is 655*(i+1) of 65536.
	seek := []byte{0}
	seek = binary.LittleEndian.AppendUint32(seek, uint32(frames))
	seek = binary.LittleEndian.AppendUint32(seek, uint32(len(stream)))
	seek = append(seek, 0)
	for range 100 {
		seek = append(seek, 127) // seekTableLookup[127] == 655
	}
	_ = binary.Write(&pkt, binary.LittleEndian, uint16(len(seek)))
	pkt.Write(seek)
	// Replay gain: type 1, track gain and peak, album gain and peak.
	gain := []byte{1}
	for _, v := range []float32{0, 1, 0, 1} {
		gain = binary.LittleEndian.AppendUint32(gain, math.Float32bits(v))
	}
	_ = binary.Write(&pkt, binary.LittleEndian, uint16(len(gain)))
	pkt.Write(gain)

	body := pkt.Bytes()
	var lacing []byte
	for left := len(body); ; left -= 255 {
		if left < 255 {
			lacing = append(lacing, byte(left))
			break
		}
		lacing = append(lacing, 255)
	}
	page := []byte("OggS")
	page = append(page, 0, 0x02)                              // version, beginning of stream
	page = append(page, make([]byte, 8)...)                   // granule position
	page = binary.LittleEndian.AppendUint32(page, 0x5d5d5d5d) // serial
	page = binary.LittleEndian.AppendUint32(page, 0)          // sequence
	page = append(page, 0, 0, 0, 0)                           // checksum
	page = append(page, byte(len(lacing)))
	page = append(page, lacing...)
	page = append(page, body...)
	binary.LittleEndian.PutUint32(page[22:26], oggCRC(page))
	return append(page, stream...)
}

// seekableSine opens sine_stereo.ogg.bin as librespot's player does a Spotify
// file: the metadata page extracted, the decoder over the rest.
func seekableSine(t *testing.T) *vorbis.Decoder {
	t.Helper()
	data := fixtureBytes(t, sineStereoOgg)
	file := withSpotifyMetadata(data, vorbisFixtureFrames[sineStereoOgg])
	r, meta, err := vorbis.ExtractMetadataPage(&librespot.NullLogger{}, bytes.NewReader(file), int64(len(file)))
	if err != nil {
		t.Fatal(err)
	}
	if r.Size() != int64(len(data)) {
		t.Fatalf("the stream after the metadata page is %d bytes, want %d", r.Size(), len(data))
	}
	d, err := vorbis.New(&librespot.NullLogger{}, r, meta, 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	return d
}

// sineEndMs is the end of sine_stereo.ogg.bin as the decoder's position
// reports it: its declared frames at 44.1 kHz, in whole milliseconds.
var sineEndMs = vorbisFixtureFrames[sineStereoOgg] * 1000 / 44100

// A seek lands on a byte offset from the seek table and the decoder reads on
// from there: it still reaches the stream's last frame, also after the end
// was reached once, and a seek into the last, short chunk ends cleanly.
func TestVorbisSeekStillReachesTheEnd(t *testing.T) {
	// 1700 ms is about byte 8166: one full chunk from there, then a short
	// one with the last three pages.
	t.Run("to the middle", func(t *testing.T) {
		d := seekableSine(t)
		if err := d.SetPositionMs(1700); err != nil {
			t.Fatal(err)
		}
		frames, err := readToEnd(t, d, 512)
		if err != io.EOF || frames == 0 {
			t.Fatalf("after the seek: %d frames, ended with %v; want some and io.EOF", frames, err)
		}
		if got := d.PositionMs(); got != sineEndMs {
			t.Fatalf("the stream ended at %d ms, want its end, %d ms", got, sineEndMs)
		}
	})

	t.Run("to the middle again after the end", func(t *testing.T) {
		d := seekableSine(t)
		if _, err := readToEnd(t, d, 4096); err != io.EOF {
			t.Fatalf("first play ended with %v", err)
		}
		if err := d.SetPositionMs(1700); err != nil {
			t.Fatal(err)
		}
		frames, err := readToEnd(t, d, 512)
		if err != io.EOF || frames == 0 {
			t.Fatalf("after the seek: %d frames, ended with %v; want some and io.EOF", frames, err)
		}
		if got := d.PositionMs(); got != sineEndMs {
			t.Fatalf("the replay ended at %d ms, want its end, %d ms", got, sineEndMs)
		}
	})

	// 2900 ms is about byte 13942, inside the last chunk, which is shorter
	// than a chunk from there: the seek reads to the end of the input.
	t.Run("into the last chunk", func(t *testing.T) {
		d := seekableSine(t)
		if err := d.SetPositionMs(2900); err != nil {
			t.Fatalf("seek: %v, want none", err)
		}
		if _, err := readToEnd(t, d, 512); err != io.EOF {
			t.Fatalf("after the seek the stream ended with %v, want io.EOF", err)
		}
		for range 3 {
			if n, err := d.Read(make([]float32, 64)); n != 0 || err != io.EOF {
				t.Fatalf("a read after the end = %d, %v; want 0, io.EOF", n, err)
			}
		}
	})
}

var errTailBroken = errors.New("the transport broke")

// brokenTail gives the last, short chunk's bytes with an error that is not
// the end of the input.
type brokenTail struct{ *bytes.Reader }

func (b brokenTail) Read(p []byte) (int, error) {
	n, err := b.Reader.Read(p)
	if n < len(p) && (err == nil || err == io.EOF) {
		err = errTailBroken
	}
	return n, err
}

// Only the end of the input is taken for one: a read of the last chunk that
// fails otherwise is the decoder's error, not a clean end.
func TestVorbisShortChunkWithAnErrorIsNotAnEnd(t *testing.T) {
	data := fixtureBytes(t, sineStereoOgg)
	d, err := vorbis.New(&librespot.NullLogger{}, brokenTail{bytes.NewReader(data)}, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	frames, err := readToEnd(t, d, 512)
	if !errors.Is(err, errTailBroken) {
		t.Fatalf("the stream ended with %v, want %v", err, errTailBroken)
	}
	if frames >= vorbisFixtureFrames[sineStereoOgg] {
		t.Fatalf("%d frames came out of a broken stream", frames)
	}
}

// tailGate holds the read of the input's last chunk until it is released,
// then fails it as a cancelled transport does.
type tailGate struct {
	*bytes.Reader
	from     int64
	entered  chan struct{}
	released chan struct{}
	once     sync.Once
}

func (g *tailGate) Read(p []byte) (int, error) {
	if off, _ := g.Seek(0, io.SeekCurrent); off >= g.from {
		g.once.Do(func() { close(g.entered) })
		<-g.released
		return 0, context.Canceled
	}
	return g.Reader.Read(p)
}

// An accepted stream closed while its decoder waits for the last, short
// chunk is closed as any other: the wait is cancelled, the decoder closed
// once after that, and the cancellation is not the stream's error.
func TestVorbisClosedDuringTheLastChunkRead(t *testing.T) {
	data := fixtureBytes(t, sineStereoOgg)
	for i := range vorbisCloseRepeats {
		var cancelled atomic.Bool
		got := recordCloses(t, &cancelled)
		in := &tailGate{Reader: bytes.NewReader(data), from: 3 * vorbis.DataChunkSize,
			entered: make(chan struct{}), released: make(chan struct{})}
		release := sync.OnceFunc(func() { close(in.released) })
		t.Cleanup(release)
		d, err := vorbis.New(&librespot.NullLogger{}, in, nil, 1)
		if err != nil {
			t.Fatal(err)
		}
		inner := newSpotifyStreamer(&librespotPlayer.Stream{Source: d}, func() {
			cancelled.Store(true)
			release()
		})
		s := newPlaybackStreamer(inner)
		pumped := pumpUntil(s, in.entered)
		awaitClosed(t, in.entered, "the last chunk's read")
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
			t.Fatalf("close #%d: %d closes, cancelled first %t, of %v; want one, after the cancellation, of the decoder", i+1, n, cancelledFirst, last)
		}
		if err := inner.Err(); err != nil {
			t.Fatalf("close #%d: the stream kept %v, want no error", i+1, err)
		}
	}
}

// endSignal reports when the input has given its last byte.
type endSignal struct {
	*bytes.Reader
	ended atomic.Bool
}

func (e *endSignal) Read(p []byte) (int, error) {
	n, err := e.Reader.Read(p)
	if e.Len() == 0 {
		e.ended.Store(true)
	}
	return n, err
}

// A decoder whose input has ended but which still holds the last chunk's
// pages is disposed of like any other: unaccepted, releaseDecoder closes it,
// and it reads no more.
func TestVorbisDisposedWithTheLastChunkPending(t *testing.T) {
	in := &endSignal{Reader: bytes.NewReader(fixtureBytes(t, sineStereoOgg))}
	d, err := vorbis.New(&librespot.NullLogger{}, in, nil, 1)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]float32, 2)
	for !in.ended.Load() {
		if _, err := d.Read(buf); err != nil {
			t.Fatalf("the decoder ended (%v) as its input did", err)
		}
	}
	// The last chunk is in; its pages are not yet all out.
	if n, err := d.Read(buf); n == 0 || err != nil {
		t.Fatalf("a read after the input ended = %d, %v; want its pending pages", n, err)
	}
	releaseDecoder(d)
	if _, err := d.Read(buf); err == nil {
		t.Fatal("the decoder reads after its disposal")
	}
}
