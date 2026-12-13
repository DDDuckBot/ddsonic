package player

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/gopxl/beep/v2"
	beepflac "github.com/gopxl/beep/v2/flac"
	beepvorbis "github.com/gopxl/beep/v2/vorbis"
	beepwav "github.com/gopxl/beep/v2/wav"
	"github.com/mewkiz/flac"
	"github.com/mewkiz/flac/frame"
	"github.com/mewkiz/flac/meta"
)

// ddsonic: multichannel sources reproduced on the stereo output (#330 F8).
//
// Each fixture is a generated 24-bit, 48 kHz, 12,000-frame file with a
// 440 Hz sine at a quarter of full scale in one channel and silence in every
// other, the same shape as the coordinator's FFmpeg-made layout fixtures.
// The expected left and right gains are worked from the policy, not from
// the code: centre and surrounds at -3 dB (1/sqrt2), LFE left out, then the
// whole matrix scaled so that one output's coefficients sum to 1:
//
//	3.0: 1 + 1/sqrt2            -> front 0.585786..., centre 0.414213...
//	5.1: 1 + 1/sqrt2 + 1/sqrt2  -> front 0.414213..., centre/back 0.292893...
//	7.1: 1 + 3/sqrt2            -> front 0.320377..., centre/back/side 0.226540...

const (
	layoutRate   = 48000
	layoutFrames = 12000
	layoutBlock  = 4096
	layoutPeak   = 1 << 21 // a quarter of 24-bit full scale
)

const (
	g30Front  = 0.585786437626905
	g30Centre = 0.41421356237309503
	g51Front  = 0.4142135623730951
	g51Other  = 0.2928932188134525
	g71Front  = 0.32037724101704074
	g71Other  = 0.2265409196609864
)

// layoutSample is the active channel's integer sample at frame i.
func layoutSample(i int) int32 {
	return int32(math.Round(layoutPeak * math.Sin(2*math.Pi*440*float64(i)/layoutRate)))
}

// layoutFLAC writes a FLAC file with channels channels, the tone in active
// and silence elsewhere, through the pinned mewkiz encoder. A non-empty mask
// is written as the WAVEFORMATEXTENSIBLE_CHANNEL_MASK Vorbis comment.
func layoutFLAC(t *testing.T, channels, active int, mask string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "layout.flac")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	info := &meta.StreamInfo{
		BlockSizeMin:  layoutBlock,
		BlockSizeMax:  layoutBlock,
		SampleRate:    layoutRate,
		NChannels:     uint8(channels),
		BitsPerSample: 24,
		NSamples:      layoutFrames,
	}
	var blocks []*meta.Block
	if mask != "" {
		blocks = append(blocks, &meta.Block{
			// Any non-zero Length: the encoder writes an empty block for
			// zero and computes the real length otherwise.
			Header: meta.Header{Type: meta.TypeVorbisComment, Length: 1},
			Body: &meta.VorbisComment{
				Vendor: "ddsonic test",
				Tags:   [][2]string{{"WAVEFORMATEXTENSIBLE_CHANNEL_MASK", mask}},
			},
		})
	}
	enc, err := flac.NewEncoder(f, info, blocks...)
	if err != nil {
		t.Fatal(err)
	}
	for start := 0; start < layoutFrames; start += layoutBlock {
		n := min(layoutBlock, layoutFrames-start)
		fr := &frame.Frame{Header: frame.Header{
			HasFixedBlockSize: true,
			BlockSize:         uint16(n),
			SampleRate:        layoutRate,
			Channels:          frame.Channels(channels - 1),
			BitsPerSample:     24,
		}}
		for c := range channels {
			s := make([]int32, n)
			if c == active {
				for i := range s {
					s[i] = layoutSample(start + i)
				}
			}
			fr.Subframes = append(fr.Subframes, &frame.Subframe{
				SubHeader: frame.SubHeader{Pred: frame.PredVerbatim},
				Samples:   s,
				NSamples:  n,
			})
		}
		if err := enc.WriteFrame(fr); err != nil {
			t.Fatal(err)
		}
	}
	if err := enc.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

// layoutPlayer plays at the fixtures' rate, so nothing is resampled.
func layoutPlayer() *Player {
	return &Player{gapless: &gaplessStreamer{}, sr: layoutRate, bitDepth: 16, resampleQuality: 1}
}

// drainLayout reads every frame the stream gives.
func drainLayout(t *testing.T, s beep.Streamer) [][2]float64 {
	t.Helper()
	var out [][2]float64
	buf := make([][2]float64, 1000)
	for len(out) <= layoutFrames {
		n, ok := s.Stream(buf)
		out = append(out, buf[:n]...)
		if !ok {
			return out
		}
	}
	t.Fatalf("stream gave more than %d frames", layoutFrames)
	return nil
}

// checkGains compares the stream's left and right against gainL and gainR
// times the active channel's tone, from frame first on.
func checkGains(t *testing.T, got [][2]float64, first int, gainL, gainR float64) {
	t.Helper()
	if want := layoutFrames - first; len(got) != want {
		t.Fatalf("got %d frames, want %d", len(got), want)
	}
	for i, fr := range got {
		x := float64(layoutSample(first+i)) / (1 << 23)
		if math.Abs(fr[0]-gainL*x) > 1e-9 || math.Abs(fr[1]-gainR*x) > 1e-9 {
			t.Fatalf("frame %d = (%.9f, %.9f), want (%.9f, %.9f)", first+i, fr[0], fr[1], gainL*x, gainR*x)
		}
	}
}

type layoutCase struct {
	name         string
	channels     int
	active       int
	gainL, gainR float64
}

// The FLAC default orders (RFC 9639 9.1.3): 3 = L R C;
// 6 = L R C LFE BL BR; 8 = L R C LFE BL BR SL SR.
var flacLayoutCases = []layoutCase{
	{"3.0 left", 3, 0, g30Front, 0},
	{"3.0 right", 3, 1, 0, g30Front},
	{"3.0 centre", 3, 2, g30Centre, g30Centre},
	{"5.1 left", 6, 0, g51Front, 0},
	{"5.1 centre", 6, 2, g51Other, g51Other},
	{"5.1 LFE", 6, 3, 0, 0},
	{"5.1 back left", 6, 4, g51Other, 0},
	{"5.1 back right", 6, 5, 0, g51Other},
	{"7.1 right", 8, 1, 0, g71Front},
	{"7.1 centre", 8, 2, g71Other, g71Other},
	{"7.1 LFE", 8, 3, 0, 0},
	{"7.1 back left", 8, 4, g71Other, 0},
	{"7.1 side right", 8, 7, 0, g71Other},
}

func TestMultichannelFLACReachesBothSpeakers(t *testing.T) {
	for _, tc := range flacLayoutCases {
		t.Run(tc.name, func(t *testing.T) {
			tp, err := layoutPlayer().buildPipeline(layoutFLAC(t, tc.channels, tc.active, ""))
			if err != nil {
				t.Fatalf("buildPipeline() error = %v", err)
			}
			defer tp.close()
			checkGains(t, drainLayout(t, tp.stream), 0, tc.gainL, tc.gainR)
		})
	}
}

// A FLAC channel mask comment replaces the default order: 0x60F is
// L R C LFE SL SR, so channel 4 is the side left.
func TestMultichannelFLACFollowsItsChannelMask(t *testing.T) {
	tp, err := layoutPlayer().buildPipeline(layoutFLAC(t, 6, 4, "0x60F"))
	if err != nil {
		t.Fatalf("buildPipeline() error = %v", err)
	}
	defer tp.close()
	checkGains(t, drainLayout(t, tp.stream), 0, g51Other, 0)
}

// useFakeFFmpeg puts an ffmpeg on PATH that records each run and plays
// silence, or, when present is false, leaves none on PATH. It reports
// whether it ran. PATH holds nothing else, so the scripts use only shell
// builtins.
func useFakeFFmpeg(t *testing.T, present bool) func() bool {
	t.Helper()
	dir := t.TempDir()
	ran := filepath.Join(dir, "ran")
	if present {
		writeExecutable(t, filepath.Join(dir, "ffmpeg"), "#!/bin/sh\n: >'"+ran+"'\nprintf '\\000\\000\\000\\000'\n")
		writeExecutable(t, filepath.Join(dir, "ffprobe"), "#!/bin/sh\n: >'"+ran+"'\nprintf '0.25\\n'\n")
	}
	t.Setenv("PATH", dir)
	return func() bool {
		_, err := os.Stat(ran)
		return err == nil
	}
}

// refusesLayout checks that path is refused with an unsupported channel
// layout error, with and without FFmpeg, and never handed to FFmpeg.
func refusesLayout(t *testing.T, path string) {
	t.Helper()
	for _, present := range []bool{true, false} {
		ran := useFakeFFmpeg(t, present)
		tp, err := layoutPlayer().buildPipeline(path)
		if err == nil {
			tp.close()
			t.Fatalf("FFmpeg present %v: buildPipeline() succeeded, want an unsupported layout error", present)
		}
		if !errors.Is(err, errUnsupportedLayout) {
			t.Fatalf("FFmpeg present %v: error = %v, want an unsupported layout error", present, err)
		}
		if ran() {
			t.Fatalf("FFmpeg present %v: FFmpeg ran for an unsupported layout", present)
		}
	}
}

// fallsBackToFFmpeg checks that a source of a reliable layout with no
// admitted native downmix goes to the existing FFmpeg path when FFmpeg is
// installed, and without it fails with an unsupported channel layout error.
func fallsBackToFFmpeg(t *testing.T, path string) {
	t.Helper()
	ran := useFakeFFmpeg(t, true)
	tp, err := layoutPlayer().buildPipeline(path)
	if err != nil {
		t.Fatalf("FFmpeg present: buildPipeline() error = %v, want FFmpeg's pipeline", err)
	}
	decoder := tp.decoder
	tp.close()
	switch decoder.(type) {
	case *localFFmpegStreamer, *ffmpegPipeStreamer:
	default:
		t.Fatalf("FFmpeg present: decoder %T, want FFmpeg's", decoder)
	}
	if !ran() {
		t.Fatal("FFmpeg present: FFmpeg did not run")
	}

	useFakeFFmpeg(t, false)
	tp, err = layoutPlayer().buildPipeline(path)
	if err == nil {
		tp.close()
		t.Fatal("FFmpeg absent: buildPipeline() succeeded, want an unsupported layout error")
	}
	if !errors.Is(err, errUnsupportedLayout) {
		t.Fatalf("FFmpeg absent: error = %v, want an unsupported layout error", err)
	}
}

// A FLAC layout the format defines, by its channel order or a readable mask
// comment naming its channels, but with no admitted downmix, is FFmpeg's.
func TestMultichannelFLACReliableLayoutsGoToFFmpeg(t *testing.T) {
	for _, tc := range []struct {
		name     string
		channels int
		mask     string
	}{
		{"quad by default order", 4, ""},
		{"5.0 by default order", 5, ""},
		{"6.1 by default order", 7, ""},
		{"2.1 mask", 3, "0xB"},
		{"5.0 mask", 5, "0x37"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fallsBackToFFmpeg(t, layoutFLAC(t, tc.channels, 0, tc.mask))
		})
	}
}

// A FLAC mask comment that cannot be read, or names other than its channels,
// leaves the layout unknown: refused, FFmpeg or not.
func TestMultichannelFLACRefusesUnknownLayouts(t *testing.T) {
	for _, tc := range []struct {
		name     string
		channels int
		mask     string
	}{
		{"mask naming fewer speakers", 8, "0x3F"},
		{"mask naming more speakers", 3, "0x3F"},
		{"unreadable mask", 6, "5.1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			refusesLayout(t, layoutFLAC(t, tc.channels, 0, tc.mask))
		})
	}
}

// layoutWAV writes a 24-bit WAV file with channels channels, the tone in
// active and silence elsewhere. A mask of -1 writes a plain PCM header with
// no mask; any other writes WAVE_FORMAT_EXTENSIBLE with that mask.
func layoutWAV(t *testing.T, channels, active int, mask int64) string {
	t.Helper()
	le := binary.LittleEndian
	align := 3 * channels
	var data []byte
	for i := range layoutFrames {
		for c := range channels {
			var v int32
			if c == active {
				v = layoutSample(i)
			}
			data = append(data, byte(v), byte(v>>8), byte(v>>16))
		}
	}
	var fmtc []byte
	if mask < 0 {
		fmtc = le.AppendUint16(fmtc, 1) // WAVE_FORMAT_PCM
	} else {
		fmtc = le.AppendUint16(fmtc, 0xFFFE) // WAVE_FORMAT_EXTENSIBLE
	}
	fmtc = le.AppendUint16(fmtc, uint16(channels))
	fmtc = le.AppendUint32(fmtc, layoutRate)
	fmtc = le.AppendUint32(fmtc, uint32(layoutRate*align))
	fmtc = le.AppendUint16(fmtc, uint16(align))
	fmtc = le.AppendUint16(fmtc, 24)
	if mask >= 0 {
		fmtc = le.AppendUint16(fmtc, 22) // cbSize
		fmtc = le.AppendUint16(fmtc, 24) // valid bits
		fmtc = le.AppendUint32(fmtc, uint32(mask))
		// KSDATAFORMAT_SUBTYPE_PCM 00000001-0000-0010-8000-00aa00389b71
		fmtc = append(fmtc, 1, 0, 0, 0, 0, 0, 0x10, 0, 0x80, 0, 0, 0xaa, 0, 0x38, 0x9b, 0x71)
	}
	var b []byte
	b = append(b, "RIFF"...)
	b = le.AppendUint32(b, uint32(4+8+len(fmtc)+8+len(data)))
	b = append(b, "WAVEfmt "...)
	b = le.AppendUint32(b, uint32(len(fmtc)))
	b = append(b, fmtc...)
	b = append(b, "data"...)
	b = le.AppendUint32(b, uint32(len(data)))
	b = append(b, data...)
	path := filepath.Join(t.TempDir(), "layout.wav")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestMultichannelWAVReachesBothSpeakersByItsMask(t *testing.T) {
	for _, tc := range []struct {
		layoutCase
		mask int64
	}{
		{layoutCase{"3.0 centre", 3, 2, g30Centre, g30Centre}, 0x7},
		{layoutCase{"3.0 left", 3, 0, g30Front, 0}, 0x7},
		{layoutCase{"5.1 centre", 6, 2, g51Other, g51Other}, 0x3F},
		{layoutCase{"5.1 LFE", 6, 3, 0, 0}, 0x3F},
		{layoutCase{"5.1 back left", 6, 4, g51Other, 0}, 0x3F},
		{layoutCase{"5.1 side right", 6, 5, 0, g51Other}, 0x60F},
		{layoutCase{"7.1 centre", 8, 2, g71Other, g71Other}, 0x63F},
		{layoutCase{"7.1 LFE", 8, 3, 0, 0}, 0x63F},
		{layoutCase{"7.1 back left", 8, 4, g71Other, 0}, 0x63F},
		{layoutCase{"7.1 side right", 8, 7, 0, g71Other}, 0x63F},
		{layoutCase{"7.1 right", 8, 1, 0, g71Front}, 0x63F},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tp, err := layoutPlayer().buildPipeline(layoutWAV(t, tc.channels, tc.active, tc.mask))
			if err != nil {
				t.Fatalf("buildPipeline() error = %v", err)
			}
			defer tp.close()
			checkGains(t, drainLayout(t, tp.stream), 0, tc.gainL, tc.gainR)
		})
	}
}

// A WAV channel count alone does not say which speaker each channel is for:
// without a mask naming its channels, its layout is unknown and refused.
func TestMultichannelWAVRefusesUnknownLayouts(t *testing.T) {
	for _, tc := range []struct {
		name     string
		channels int
		mask     int64
	}{
		{"plain PCM header", 6, -1},
		{"zero mask", 6, 0},
		{"mask naming fewer speakers", 8, 0x3F},
	} {
		t.Run(tc.name, func(t *testing.T) {
			refusesLayout(t, layoutWAV(t, tc.channels, 0, tc.mask))
		})
	}
}

// A WAV mask naming its channels in a layout with no admitted downmix is
// FFmpeg's.
func TestMultichannelWAVReliableLayoutsGoToFFmpeg(t *testing.T) {
	for _, tc := range []struct {
		name     string
		channels int
		mask     int64
	}{
		{"quad", 4, 0x33},
		{"2.1", 3, 0xB},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fallsBackToFFmpeg(t, layoutWAV(t, tc.channels, 0, tc.mask))
		})
	}
}

// A downmixed local file keeps its source format, length, seeking and end:
// a seek lands on the exact frame, including in the last frame of a fixed
// block size FLAC stream, and the stream ends after exactly its length.
func TestMultichannelLocalFileSeeksAndEnds(t *testing.T) {
	for _, tc := range []struct {
		name     string
		path     func(t *testing.T) string
		channels int
		gain     float64
	}{
		{"FLAC 7.1 centre", func(t *testing.T) string { return layoutFLAC(t, 8, 2, "") }, 8, g71Other},
		{"WAV 5.1 centre", func(t *testing.T) string { return layoutWAV(t, 6, 2, 0x3F) }, 6, g51Other},
	} {
		for _, at := range []int{5000, 10000, 0} {
			t.Run(fmt.Sprintf("%s from %d", tc.name, at), func(t *testing.T) {
				tp, err := layoutPlayer().buildPipeline(tc.path(t))
				if err != nil {
					t.Fatalf("buildPipeline() error = %v", err)
				}
				defer tp.close()
				want := beep.Format{SampleRate: layoutRate, NumChannels: tc.channels, Precision: 3}
				if tp.format != want || !tp.seekable || tp.decoder.Len() != layoutFrames {
					t.Fatalf("format %+v, seekable %v, Len %d; want %+v, seekable, %d",
						tp.format, tp.seekable, tp.decoder.Len(), want, layoutFrames)
				}
				drainLayout(t, tp.stream) // to the end first, then back
				if err := tp.decoder.Seek(at); err != nil {
					t.Fatalf("Seek(%d) error = %v", at, err)
				}
				if got := tp.decoder.Position(); got != at {
					t.Fatalf("Position() after Seek(%d) = %d", at, got)
				}
				checkGains(t, drainLayout(t, tp.stream), at, tc.gain, tc.gain)
				if got := tp.decoder.Position(); got != layoutFrames {
					t.Fatalf("Position() at the end = %d, want %d", got, layoutFrames)
				}
				if err := tp.decoder.Err(); err != nil {
					t.Fatalf("Err() = %v", err)
				}
			})
		}
	}
}

// onlyReader hides every method of a source but Read and Close, as an HTTP
// body or SSH pipe has none.
type onlyReader struct{ io.ReadCloser }

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// A source that cannot seek is read from its start once: the head read for
// its layout is given back to the decoder. A live station's reported source
// format is the source's own, its channels included.
func TestMultichannelUnseekableSource(t *testing.T) {
	for _, tc := range []struct {
		name, ext, contentType string
		path                   func(t *testing.T) string
		channels               int
	}{
		{"FLAC 5.1 back right", ".flac", "audio/flac", func(t *testing.T) string { return layoutFLAC(t, 6, 5, "") }, 6},
		{"WAV 7.1 side right", ".wav", "audio/wav", func(t *testing.T) string { return layoutWAV(t, 8, 7, 0x63F) }, 8},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := readFile(t, tc.path(t))
			d, _, err := decodeWithExt(onlyReader{io.NopCloser(bytes.NewReader(body))}, tc.ext, "", layoutRate, 16)
			if err != nil {
				t.Fatalf("decodeWithExt() error = %v", err)
			}
			defer d.Close()
			gain := map[int]float64{6: g51Other, 8: g71Other}[tc.channels]
			checkGains(t, drainLayout(t, d), 0, 0, gain)

			srv := liveStation(t, tc.contentType, body, "")
			tp, err := layoutPlayer().buildPipeline(srv.URL + "/live" + tc.ext)
			if err != nil {
				t.Fatalf("buildPipeline() error = %v", err)
			}
			defer tp.close()
			want := SourceFormat{Codec: strings.ToUpper(tc.ext[1:]), SampleRate: layoutRate, Channels: tc.channels}
			if tp.source == nil {
				t.Fatal("no source format reported")
			}
			if got := tp.source(); got != want {
				t.Fatalf("source = %+v, want %+v", got, want)
			}
		})
	}
}

// Mono and stereo sources play exactly as beep's own decoders play them,
// from a file and from a source that cannot seek.
func TestMonoAndStereoKeepTheirDecoders(t *testing.T) {
	for _, tc := range []struct {
		name, ext string
		path      func(t *testing.T) string
		decode    func(io.Reader) (beep.StreamSeekCloser, beep.Format, error)
	}{
		{"FLAC mono", ".flac", func(t *testing.T) string { return layoutFLAC(t, 1, 0, "") }, beepflac.Decode},
		{"FLAC stereo right", ".flac", func(t *testing.T) string { return layoutFLAC(t, 2, 1, "") }, beepflac.Decode},
		{"WAV mono", ".wav", func(t *testing.T) string { return layoutWAV(t, 1, 0, -1) }, beepwav.Decode},
		{"WAV stereo left", ".wav", func(t *testing.T) string { return layoutWAV(t, 2, 0, -1) }, beepwav.Decode},
		{"WAV extensible stereo", ".wav", func(t *testing.T) string { return layoutWAV(t, 2, 1, 0x3) }, beepwav.Decode},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := tc.path(t)
			body := readFile(t, path)
			ref, refFormat, err := tc.decode(bytes.NewReader(body))
			if err != nil {
				t.Fatalf("beep decode error = %v", err)
			}
			want := drainLayout(t, ref)

			tp, err := layoutPlayer().buildPipeline(path)
			if err != nil {
				t.Fatalf("buildPipeline() error = %v", err)
			}
			defer tp.close()
			if tp.format != refFormat || tp.decoder.Len() != ref.Len() || !tp.seekable {
				t.Fatalf("format %+v Len %d seekable %v; beep: %+v Len %d", tp.format, tp.decoder.Len(), tp.seekable, refFormat, ref.Len())
			}
			if got := drainLayout(t, tp.stream); !slices.Equal(got, want) {
				t.Fatalf("local samples differ from beep's (%d and %d frames)", len(got), len(want))
			}
			if err := tp.decoder.Seek(10000); err != nil {
				t.Fatalf("Seek error = %v", err)
			}
			if got := drainLayout(t, tp.stream); !slices.Equal(got, want[10000:]) {
				t.Fatal("samples after a seek differ from beep's")
			}

			d, f, err := decodeWithExt(onlyReader{io.NopCloser(bytes.NewReader(body))}, tc.ext, "", layoutRate, 16)
			if err != nil {
				t.Fatalf("decodeWithExt() error = %v", err)
			}
			defer d.Close()
			if got := drainLayout(t, d); f != refFormat || !slices.Equal(got, want) {
				t.Fatalf("unseekable source: format %+v, %d frames; differ from beep's", f, len(got))
			}
		})
	}
}

// synthVorbisChannels is synthVorbisStream's silent stream with channels
// channels: the one mapping's single submap serves them all, and each audio
// packet's floors are all unused.
func synthVorbisChannels(serial uint32, channels int) []byte {
	ident := vorbisIdentHeader()
	ident[11] = byte(channels) // after "\x01vorbis" and the version
	silent := []byte{0, 0}
	var s []byte
	s = append(s, synthOggPage(0x02, 0, serial, 0, ident)...)
	s = append(s, synthOggPage(0x00, 0, serial, 1, vorbisCommentHeader(nil), vorbisSetupHeader())...)
	s = append(s, synthOggPage(0x04, 384, serial, 2, silent, silent, silent, silent)...)
	return s
}

// Vorbis I (4.3.9) defines the channel order of 1 to 8 channels, but no
// native downmix of it is verified here: a Vorbis file or station above
// stereo is FFmpeg's, as a station the Vorbis decoder refused was before.
func TestMultichannelVorbisGoesToFFmpeg(t *testing.T) {
	for _, channels := range []int{3, 6, 8} {
		t.Run(fmt.Sprintf("%d channels", channels), func(t *testing.T) {
			body := synthVorbisChannels(1, channels)
			path := filepath.Join(t.TempDir(), "layout.ogg")
			if err := os.WriteFile(path, body, 0o600); err != nil {
				t.Fatal(err)
			}
			fallsBackToFFmpeg(t, path)
			fallsBackToFFmpeg(t, liveStation(t, "audio/ogg", body, "").URL+"/live.ogg")
		})
	}
}

// A station whose next logical stream is above stereo ends with that error
// after the stream before it has played.
func TestChainedVorbisEndsAtAMultichannelLink(t *testing.T) {
	body := append(synthVorbisStream(1, "TITLE=One"), synthVorbisChannels(2, 6)...)
	cs, _, err := newChainedOggStreamer(io.NopCloser(bytes.NewReader(body)), 44100, 1, nil)
	if err != nil {
		t.Fatalf("newChainedOggStreamer() error = %v", err)
	}
	var frames int
	buf := make([][2]float64, 100)
	for range 100 {
		n, ok := cs.Stream(buf)
		frames += n
		if !ok {
			break
		}
	}
	if frames != 384 {
		t.Errorf("played %d frames of the stereo link, want 384", frames)
	}
	if !errors.Is(cs.Err(), errUnsupportedLayout) {
		t.Fatalf("Err() = %v, want an unsupported layout error", cs.Err())
	}
}

// The coordinator's FFmpeg-made layout fixtures, when
// DDSONIC_LAYOUT_FIXTURES names their directory: real encoder output for
// the same tone and layouts. FFmpeg's sine source may differ from
// layoutSample by a least significant bit, so the tolerance is 2^-22.
func TestMultichannelStockFixtures(t *testing.T) {
	dir := os.Getenv("DDSONIC_LAYOUT_FIXTURES")
	if dir == "" {
		t.Skip("DDSONIC_LAYOUT_FIXTURES is not set")
	}
	gains := map[string][2]float64{
		"3.0-fc": {g30Centre, g30Centre},
		"5.1-fc": {g51Other, g51Other}, "5.1-bl": {g51Other, 0}, "5.1-lfe": {0, 0},
		"7.1-fc": {g71Other, g71Other}, "7.1-bl": {g71Other, 0}, "7.1-lfe": {0, 0}, "7.1-sr": {0, g71Other},
	}
	for name, g := range gains {
		for _, ext := range []string{".flac", ".wav"} {
			t.Run(name+ext, func(t *testing.T) {
				tp, err := layoutPlayer().buildPipeline(filepath.Join(dir, name+ext))
				if err != nil {
					t.Fatalf("buildPipeline() error = %v", err)
				}
				defer tp.close()
				got := drainLayout(t, tp.stream)
				if len(got) != layoutFrames {
					t.Fatalf("got %d frames, want %d", len(got), layoutFrames)
				}
				var peak float64
				for i, fr := range got {
					x := float64(layoutSample(i)) / (1 << 23)
					if math.Abs(fr[0]-g[0]*x) > 1.0/(1<<22) || math.Abs(fr[1]-g[1]*x) > 1.0/(1<<22) {
						t.Fatalf("frame %d = (%.9f, %.9f), want (%.9f, %.9f)", i, fr[0], fr[1], g[0]*x, g[1]*x)
					}
					peak = max(peak, math.Abs(fr[0]), math.Abs(fr[1]))
				}
				t.Logf("%s%s: %d frames, output peak %.9f", name, ext, len(got), peak)
			})
		}
	}
}

// A local mono Vorbis file still opens with beep's decoder after its head
// has been read, with the same format and length.
func TestMonoVorbisKeepsItsDecoder(t *testing.T) {
	body := synthVorbisStream(1, "TITLE=One")
	path := filepath.Join(t.TempDir(), "mono.ogg")
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
	ref, refFormat, err := beepvorbis.Decode(io.NopCloser(bytes.NewReader(body)))
	if err != nil {
		t.Fatalf("beep decode error = %v", err)
	}
	want := drainLayout(t, ref)
	p := &Player{gapless: &gaplessStreamer{}, sr: refFormat.SampleRate, bitDepth: 16}
	tp, err := p.buildPipeline(path)
	if err != nil {
		t.Fatalf("buildPipeline() error = %v", err)
	}
	defer tp.close()
	if tp.format != refFormat || tp.decoder.Len() != ref.Len() || !tp.seekable {
		t.Fatalf("format %+v Len %d seekable %v; beep: %+v Len %d", tp.format, tp.decoder.Len(), tp.seekable, refFormat, ref.Len())
	}
	if got := drainLayout(t, tp.stream); len(want) == 0 || !slices.Equal(got, want) {
		t.Fatalf("got %d frames, beep %d; differ", len(got), len(want))
	}
}

// A float WAV of an admitted layout is one the built-in decoder does not
// read; its mask is reliable, so it keeps the existing FFmpeg fallback, and
// without FFmpeg it fails as other such files do.
func TestMultichannelFloatWAVKeepsTheFFmpegFallback(t *testing.T) {
	b := readFile(t, layoutWAV(t, 6, 2, 0x3F))
	const fmtBody = 20                                // after "RIFF", its size, "WAVE", "fmt " and its size
	binary.LittleEndian.PutUint16(b[fmtBody+14:], 32) // bits per sample
	b[fmtBody+24] = 3                                 // KSDATAFORMAT_SUBTYPE_IEEE_FLOAT
	path := filepath.Join(t.TempDir(), "float.wav")
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}

	ran := useFakeFFmpeg(t, true)
	tp, err := layoutPlayer().buildPipeline(path)
	if err != nil {
		t.Fatalf("FFmpeg present: buildPipeline() error = %v", err)
	}
	_, isFFmpeg := tp.decoder.(*localFFmpegStreamer)
	tp.close()
	if !isFFmpeg || !ran() {
		t.Fatalf("FFmpeg present: decoder %T, FFmpeg ran %v; want FFmpeg's", tp.decoder, ran())
	}

	useFakeFFmpeg(t, false)
	_, err = layoutPlayer().buildPipeline(path)
	if err == nil || errors.Is(err, errUnsupportedLayout) || !strings.Contains(err.Error(), "ffmpeg is required") {
		t.Fatalf("FFmpeg absent: error = %v, want the ffmpeg-required error", err)
	}
}

// patchStreamInfo rewrites the sample rate, channel count and bits per
// sample a FLAC file's STREAMINFO declares, leaving its frames as they
// were encoded. The file must have STREAMINFO as its first block.
func patchStreamInfo(t *testing.T, path string, rate, channels, bits int) {
	t.Helper()
	b := readFile(t, path)
	const at = 4 + 4 + 10 // "fLaC", the block header, min/max block and frame sizes
	x := binary.BigEndian.Uint64(b[at:])
	x = x&(1<<36-1) | uint64(rate)<<44 | uint64(channels-1)<<41 | uint64(bits-1)<<36
	binary.BigEndian.PutUint64(b[at:], x)
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// A FLAC stream whose frames disagree with its STREAMINFO is refused by the
// decoder before any of its samples are mixed, not indexed past its matrix.
// Like any other file the built-in decoder refuses, it then goes to FFmpeg
// when that is installed; without FFmpeg it fails to open.
func TestMultichannelFLACRefusesFramesUnlikeItsStreamInfo(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		frameChannels        int
		rate, channels, bits int // what STREAMINFO is made to declare
	}{
		{"more channels in the frames", 8, layoutRate, 6, 24},
		{"fewer channels in the frames", 6, layoutRate, 8, 24},
		{"another bit depth in the frames", 6, layoutRate, 6, 16},
		{"another sample rate in the frames", 6, 44100, 6, 24},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := layoutFLAC(t, tc.frameChannels, 2, "")
			patchStreamInfo(t, path, tc.rate, tc.channels, tc.bits)

			f, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			d, _, err := decodeWithExt(f, ".flac", path, layoutRate, 16)
			if err == nil {
				defer d.Close()
				got := drainLayout(t, d) // the old decoder panics here
				t.Fatalf("decodeWithExt() succeeded and played %d frames, want an error", len(got))
			}
			if !strings.Contains(err.Error(), "STREAMINFO") {
				t.Fatalf("decodeWithExt() error = %v, want one naming the STREAMINFO disagreement", err)
			}

			useFakeFFmpeg(t, false)
			if tp, err := layoutPlayer().buildPipeline(path); err == nil {
				tp.close()
				t.Fatal("buildPipeline() without FFmpeg succeeded, want an error")
			}
		})
	}
}
