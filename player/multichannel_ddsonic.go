package player

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"math/bits"
	"strconv"
	"strings"

	"github.com/gopxl/beep/v2"
	"github.com/jfreymuth/oggvorbis"
	"github.com/mewkiz/flac"
	"github.com/mewkiz/flac/frame"
	"github.com/mewkiz/flac/meta"
)

// ddsonic: multichannel sources on the stereo output (#330 F8).
//
// The built-in FLAC and WAV decoders read only a source's first two
// channels, so a centre or surround channel was lost without a word. A
// source with more than two channels now plays every channel:
//
//   - natively, where its layout is admitted here (below);
//   - otherwise, where the source reliably states its layout, through the
//     existing optional FFmpeg path when FFmpeg is installed, as other
//     sources the built-in decoders refuse do. Without FFmpeg it fails with
//     an unsupported channel layout error;
//   - never where the layout is unknown: that unsupported channel layout
//     error is never handed on to FFmpeg, which would have to guess it.
//
// Mono and stereo sources keep their decoders unchanged.
//
// Layouts are read from the source, never from its channel count alone
// where the format leaves the count ambiguous:
//
//   - FLAC: the channel order RFC 9639 (9.1.3) defines for 3 to 8 channels,
//     or the WAVEFORMATEXTENSIBLE_CHANNEL_MASK Vorbis comment (8.6.2) when
//     one is given. An unreadable mask, or one naming other than the stream's
//     channel count, leaves the layout unknown.
//   - WAV: the WAVE_FORMAT_EXTENSIBLE channel mask. A plain PCM header, a
//     zero mask, or a mask naming other than the channel count leaves the
//     layout unknown. A WAV of a known layout whose sample encoding is not
//     read here (float, for one) is FFmpeg's in the same way.
//   - Vorbis: the order Vorbis I (4.3.9) defines for 1 to 8 channels. No
//     native downmix of it is verified here, so above stereo it is FFmpeg's.
//     A chained station whose first logical stream is above stereo goes to
//     FFmpeg as one the Vorbis decoder refused did; a later logical stream
//     above stereo ends the station with the layout error, since switching
//     decoders partway through a live body is not done here.
//
// The admitted layouts are 3.0 (L R C), 5.1 with back or side surrounds,
// and 7.1. Stereo downmix policy, after ITU-R BS.775: the front left and
// right go to their own side at unity, the centre to both at -3 dB, each
// surround to its own side at -3 dB, and the LFE is left out (it carries no
// direction, and BS.775's downmix omits it). The matrix is then scaled so
// that each output's coefficients sum to 1, so a full-scale source can never
// exceed full scale: front channels are 4.6 dB lower than unity for 3.0,
// 7.7 dB for 5.1 and 9.9 dB for 7.1.

// Speaker positions, as the bits of a WAVE_FORMAT_EXTENSIBLE channel mask.
const (
	spFL  uint32 = 0x1
	spFR  uint32 = 0x2
	spFC  uint32 = 0x4
	spLFE uint32 = 0x8
	spBL  uint32 = 0x10
	spBR  uint32 = 0x20
	spBC  uint32 = 0x100
	spSL  uint32 = 0x200
	spSR  uint32 = 0x400
)

// admittedLayouts are the channel masks with a verified stereo reproduction.
var admittedLayouts = map[uint32]bool{
	spFL | spFR | spFC:                                     true, // 3.0
	spFL | spFR | spFC | spLFE | spBL | spBR:               true, // 5.1
	spFL | spFR | spFC | spLFE | spSL | spSR:               true, // 5.1 (side)
	spFL | spFR | spFC | spLFE | spBL | spBR | spSL | spSR: true, // 7.1
}

// errUnsupportedLayout marks a source whose channels have no admitted native
// stereo reproduction. errUnknownLayout, which it includes, marks one whose
// layout the source does not reliably state: no decoder is tried for that.
// A source of a reliable layout is the existing FFmpeg path's, when FFmpeg
// is installed (buildPipeline).
var (
	errUnsupportedLayout = errors.New("unsupported channel layout")
	errUnknownLayout     = errors.New("unknown channel layout")
)

// layoutError is an unsupported channel layout of one source.
type layoutError struct {
	codec    string
	channels int
	why      string
	unknown  bool // the source does not reliably state its layout
}

func (e *layoutError) Error() string {
	return fmt.Sprintf("%v: %d-channel %s, %s", errUnsupportedLayout, e.channels, e.codec, e.why)
}

func (e *layoutError) Is(target error) bool {
	return target == errUnsupportedLayout || (e.unknown && target == errUnknownLayout)
}

// fallbackError is the error of an FFmpeg fallback that failed (FFmpeg not
// installed, for one) for a source the built-in decoder refused with
// nativeErr. A refused layout keeps its own error, which says what could not
// be played, with FFmpeg's.
func fallbackError(nativeErr, ffmpegErr error) error {
	if errors.Is(nativeErr, errUnsupportedLayout) {
		return fmt.Errorf("decode: %w (FFmpeg: %v)", nativeErr, ffmpegErr)
	}
	return fmt.Errorf("decode: %w", ffmpegErr)
}

// unknownLayout is the error of a source whose layout is not reliably stated.
func unknownLayout(codec string, channels int, why string) error {
	return &layoutError{codec, channels, why, true}
}

// downmix is a stereo matrix: the left and right gain of each source channel.
type downmix struct {
	left, right []float64
}

// stereoDownmix is the matrix for the speakers in order, the position of each
// source channel, or an unsupported layout error.
func stereoDownmix(codec string, order []uint32) (downmix, error) {
	var mask uint32
	for _, sp := range order {
		mask |= sp
	}
	if bits.OnesCount32(mask) != len(order) {
		return downmix{}, unknownLayout(codec, len(order), "repeated speaker positions")
	}
	if !admittedLayouts[mask] {
		return downmix{}, &layoutError{codec, len(order), fmt.Sprintf("speaker mask 0x%x", mask), false}
	}
	const minus3dB = 1 / math.Sqrt2
	m := downmix{left: make([]float64, len(order)), right: make([]float64, len(order))}
	var sum float64
	for i, sp := range order {
		switch sp {
		case spFL:
			m.left[i] = 1
		case spFR:
			m.right[i] = 1
		case spFC:
			m.left[i], m.right[i] = minus3dB, minus3dB
		case spBL, spSL:
			m.left[i] = minus3dB
		case spBR, spSR:
			m.right[i] = minus3dB
		case spLFE: // left out
		}
		sum += m.left[i] // the admitted layouts are symmetric
	}
	for i := range order {
		m.left[i] /= sum
		m.right[i] /= sum
	}
	return m, nil
}

// maskOrder is the speakers of mask in channel order, lowest bit first.
func maskOrder(mask uint32) []uint32 {
	var order []uint32
	for b := uint32(1); b != 0; b <<= 1 {
		if mask&b != 0 {
			order = append(order, b)
		}
	}
	return order
}

// flacDefaultOrders are RFC 9639's channel orders for 3 to 8 channels.
var flacDefaultOrders = map[int][]uint32{
	3: {spFL, spFR, spFC},
	4: {spFL, spFR, spBL, spBR},
	5: {spFL, spFR, spFC, spBL, spBR},
	6: {spFL, spFR, spFC, spLFE, spBL, spBR},
	7: {spFL, spFR, spFC, spLFE, spBC, spSL, spSR},
	8: {spFL, spFR, spFC, spLFE, spBL, spBR, spSL, spSR},
}

// flacDownmix is the matrix for a FLAC stream of channels channels whose
// Vorbis comments are tags.
func flacDownmix(channels int, tags [][2]string) (downmix, error) {
	order := flacDefaultOrders[channels]
	for _, tag := range tags {
		if !strings.EqualFold(tag[0], "WAVEFORMATEXTENSIBLE_CHANNEL_MASK") {
			continue
		}
		v := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(tag[1])), "0x")
		mask, err := strconv.ParseUint(v, 16, 32)
		if err != nil {
			return downmix{}, unknownLayout("FLAC", channels, fmt.Sprintf("unreadable channel mask %q", tag[1]))
		}
		order = maskOrder(uint32(mask))
		if len(order) != channels {
			return downmix{}, unknownLayout("FLAC", channels, fmt.Sprintf("channel mask 0x%x names %d speakers", mask, len(order)))
		}
	}
	if order == nil {
		return downmix{}, unknownLayout("FLAC", channels, "no defined channel order")
	}
	return stereoDownmix("FLAC", order)
}

// peekSource lets parse read the head of rc and returns a reader that
// gives the decoder that follows the whole source again: rc itself,
// rewound, when it can seek (a seeking decoder needs the io.Seeker), or
// the bytes parse read followed by the rest of rc.
func peekSource(rc io.ReadCloser, parse func(io.Reader)) (io.ReadCloser, error) {
	if rs, ok := rc.(io.ReadSeeker); ok {
		start, err := rs.Seek(0, io.SeekCurrent)
		if err != nil {
			return nil, err
		}
		parse(rs)
		if _, err := rs.Seek(start, io.SeekStart); err != nil {
			return nil, err
		}
		return rc, nil
	}
	var head bytes.Buffer
	parse(io.TeeReader(rc, &head))
	return replayReader{io.MultiReader(&head, rc), rc}, nil
}

type replayReader struct {
	io.Reader
	io.Closer
}

// decodeFLAC decodes a FLAC source: mono and stereo through beep's decoder,
// more channels through flacMultichannel where their layout is admitted.
// A head that is not FLAC is left to beep's decoder to report.
func decodeFLAC(rc io.ReadCloser, beepDecode func(io.Reader) (beep.StreamSeekCloser, beep.Format, error)) (beep.StreamSeekCloser, beep.Format, error) {
	var head *flac.Stream
	rc, err := peekSource(rc, func(r io.Reader) {
		head, _ = flac.Parse(r) // every metadata block, not the frames
	})
	if err != nil {
		rc.Close()
		return nil, beep.Format{}, fmt.Errorf("flac: %w", err)
	}
	if head == nil || head.Info == nil || head.Info.NChannels <= 2 {
		return beepDecode(rc)
	}
	var tags [][2]string
	for _, b := range head.Blocks {
		if vc, ok := b.Body.(*meta.VorbisComment); ok {
			tags = append(tags, vc.Tags...)
		}
	}
	m, err := flacDownmix(int(head.Info.NChannels), tags)
	if err != nil {
		rc.Close()
		return nil, beep.Format{}, err
	}
	return newFLACMultichannel(rc, m)
}

// flacMultichannel streams a FLAC source of more than two channels through
// a stereo downmix, from the pinned decoder's frames. Its length, position,
// seeking and end follow beep's FLAC decoder (gopxl/beep v2.1.1 flac),
// including that decoder's handling of the last frame of a fixed block size
// stream, whose start mewkiz/flac v1.0.14 misreports.
type flacMultichannel struct {
	r          io.Reader
	stream     *flac.Stream
	frame      *frame.Frame
	posInFrame int
	err        error
	seekable   bool
	fixed      bool
	m          downmix
}

func newFLACMultichannel(rc io.ReadCloser, m downmix) (beep.StreamSeekCloser, beep.Format, error) {
	d := &flacMultichannel{r: rc, m: m}
	var err error
	if rs, ok := rc.(io.ReadSeeker); ok {
		d.stream, err = flac.NewSeek(rs)
		d.seekable = true
	} else {
		d.stream, err = flac.New(rc)
	}
	if err == nil {
		d.frame, err = d.parseNext()
	}
	if err != nil {
		rc.Close()
		return nil, beep.Format{}, fmt.Errorf("flac: %w", err)
	}
	d.fixed = d.frame.HasFixedBlockSize
	return d, beep.Format{
		SampleRate:  beep.SampleRate(d.stream.Info.SampleRate),
		NumChannels: int(d.stream.Info.NChannels),
		Precision:   int(d.stream.Info.BitsPerSample / 8),
	}, nil
}

func (d *flacMultichannel) Stream(samples [][2]float64) (n int, ok bool) {
	if d.err != nil || d.frame == nil {
		return 0, false
	}
	q := 1 / float64(int64(1)<<(d.stream.Info.BitsPerSample-1))
	for len(samples) > 0 {
		left := int(d.frame.BlockSize) - d.posInFrame
		if left <= 0 {
			f, err := d.parseNext()
			d.frame = f
			if err != nil {
				d.frame = nil
				if err == io.EOF {
					return n, n > 0
				}
				d.err = fmt.Errorf("flac: %w", err)
				return 0, false
			}
			d.posInFrame = 0
			continue
		}
		k := min(left, len(samples))
		for i := range k {
			var l, r float64
			for c, sub := range d.frame.Subframes {
				v := float64(sub.Samples[d.posInFrame+i]) * q
				l += d.m.left[c] * v
				r += d.m.right[c] * v
			}
			samples[i] = [2]float64{l, r}
		}
		d.posInFrame += k
		n += k
		samples = samples[k:]
	}
	return n, true
}

// checkFrame rejects a frame that disagrees with the STREAMINFO the matrix
// and scale were chosen from. mewkiz/flac v1.0.14 does not compare them, and
// a frame of more channels than the matrix would index past it. A frame
// header's zero rate or depth means "as STREAMINFO".
func (d *flacMultichannel) checkFrame(f *frame.Frame) error {
	info := d.stream.Info
	switch {
	case len(f.Subframes) != len(d.m.left):
		return fmt.Errorf("flac: frame of %d channels in a stream whose STREAMINFO declares %d", len(f.Subframes), len(d.m.left))
	case f.BitsPerSample != 0 && f.BitsPerSample != info.BitsPerSample:
		return fmt.Errorf("flac: frame of %d bits per sample in a stream whose STREAMINFO declares %d", f.BitsPerSample, info.BitsPerSample)
	case f.SampleRate != 0 && f.SampleRate != info.SampleRate:
		return fmt.Errorf("flac: frame at %d Hz in a stream whose STREAMINFO declares %d Hz", f.SampleRate, info.SampleRate)
	}
	for _, sub := range f.Subframes {
		if len(sub.Samples) < int(f.BlockSize) {
			return fmt.Errorf("flac: subframe of %d samples in a frame of %d", len(sub.Samples), f.BlockSize)
		}
	}
	return nil
}

// parseNext is the stream's next frame, checked.
func (d *flacMultichannel) parseNext() (*frame.Frame, error) {
	f, err := d.stream.ParseNext()
	if err != nil {
		return nil, err
	}
	if err := d.checkFrame(f); err != nil {
		return nil, err
	}
	return f, nil
}

func (d *flacMultichannel) Err() error { return d.err }

func (d *flacMultichannel) Len() int { return int(d.stream.Info.NSamples) }

func (d *flacMultichannel) Position() int {
	if d.frame == nil {
		return d.Len()
	}
	if d.fixed {
		return int(d.frame.Num)*int(d.stream.Info.BlockSizeMax) + d.posInFrame
	}
	return int(d.frame.SampleNumber()) + d.posInFrame
}

func (d *flacMultichannel) Seek(p int) error {
	if !d.seekable {
		return errors.New("flac: seek: source is not seekable")
	}
	if d.fixed {
		// The last frame: seek before it and read up to it.
		last := d.Len() - int(d.stream.Info.BlockSizeMax)
		if p >= last {
			if _, err := d.stream.Seek(uint64(max(last-1, 0))); err != nil {
				return fmt.Errorf("flac: %w", err)
			}
			for {
				f, err := d.parseNext()
				if err != nil {
					return fmt.Errorf("flac: %w", err)
				}
				d.frame = f
				start := f.Num * uint64(d.stream.Info.BlockSizeMax)
				if start+uint64(f.BlockSize) >= d.stream.Info.NSamples {
					d.posInFrame = p - int(start)
					return nil
				}
			}
		}
	}
	pos, err := d.stream.Seek(uint64(p))
	if err != nil {
		return fmt.Errorf("flac: %w", err)
	}
	d.posInFrame = p - int(pos)
	d.frame, err = d.parseNext()
	if err != nil {
		return fmt.Errorf("flac: %w", err)
	}
	return nil
}

func (d *flacMultichannel) Close() error {
	if c, ok := d.r.(io.Closer); ok {
		if err := c.Close(); err != nil {
			return fmt.Errorf("flac: %w", err)
		}
	}
	return nil
}

// wavHead is what a WAV header says about its samples.
type wavHead struct {
	formatType  uint16
	channels    int
	sampleRate  int
	blockAlign  int
	bits        int
	mask        uint32
	extensible  bool
	pcm         bool  // integer PCM: format 1, or the extensible PCM subformat
	dataOffset  int64 // of the first sample, from the start of the file
	dataSize    int64
	foundFmt    bool
	reachedData bool
}

var ksdataformatPCM = [16]byte{1, 0, 0, 0, 0, 0, 0x10, 0, 0x80, 0, 0, 0xaa, 0, 0x38, 0x9b, 0x71}

// parseWAVHead reads a RIFF WAVE header up to the start of its data chunk.
// It reports what it could read; a header it cannot follow has no data.
func parseWAVHead(r io.Reader) wavHead {
	var h wavHead
	var riff [12]byte
	if _, err := io.ReadFull(r, riff[:]); err != nil || string(riff[:4]) != "RIFF" || string(riff[8:]) != "WAVE" {
		return h
	}
	off := int64(12)
	for {
		var ch [8]byte
		if _, err := io.ReadFull(r, ch[:]); err != nil {
			return h
		}
		size := int64(binary.LittleEndian.Uint32(ch[4:]))
		off += 8
		if string(ch[:4]) == "data" {
			h.dataOffset, h.dataSize, h.reachedData = off, size, true
			return h
		}
		body := size + size&1 // chunks are padded to even sizes
		if string(ch[:4]) == "fmt " {
			if size < 16 || size > 1<<16 {
				return h
			}
			b := make([]byte, body)
			if _, err := io.ReadFull(r, b); err != nil {
				return h
			}
			le := binary.LittleEndian
			h.foundFmt = true
			h.formatType = le.Uint16(b)
			h.channels = int(le.Uint16(b[2:]))
			h.sampleRate = int(le.Uint32(b[4:]))
			h.blockAlign = int(le.Uint16(b[12:]))
			h.bits = int(le.Uint16(b[14:]))
			h.pcm = h.formatType == 1
			if h.formatType == 0xFFFE && size >= 40 {
				h.extensible = true
				h.mask = le.Uint32(b[20:])
				h.pcm = [16]byte(b[24:40]) == ksdataformatPCM
			}
		} else if _, err := io.CopyN(io.Discard, r, body); err != nil {
			return h
		}
		off += body
	}
}

// wavDownmix is the matrix for a WAV header of more than two channels.
func wavDownmix(h wavHead) (downmix, error) {
	switch {
	case !h.extensible:
		return downmix{}, unknownLayout("WAV", h.channels, "no channel mask")
	case h.mask == 0:
		return downmix{}, unknownLayout("WAV", h.channels, "an empty channel mask")
	}
	order := maskOrder(h.mask)
	if len(order) != h.channels {
		return downmix{}, unknownLayout("WAV", h.channels, fmt.Sprintf("channel mask 0x%x names %d speakers", h.mask, len(order)))
	}
	return stereoDownmix("WAV", order)
}

// decodeWAV decodes a WAV source: mono and stereo through beep's decoder,
// more channels through wavMultichannel where their layout is admitted. A
// multichannel encoding wavMultichannel does not read (float, or other
// than 8, 16 or 24-bit integer PCM) is refused with an ordinary error, so a
// local file's existing FFmpeg fallback still applies to it; its layout has
// been read from its mask by then.
func decodeWAV(rc io.ReadCloser, beepDecode func(io.Reader) (beep.StreamSeekCloser, beep.Format, error)) (beep.StreamSeekCloser, beep.Format, error) {
	var h wavHead
	rc, err := peekSource(rc, func(r io.Reader) { h = parseWAVHead(r) })
	if err != nil {
		rc.Close()
		return nil, beep.Format{}, fmt.Errorf("wav: %w", err)
	}
	if !h.foundFmt || !h.reachedData || h.channels <= 2 {
		return beepDecode(rc)
	}
	m, err := wavDownmix(h)
	if err != nil {
		rc.Close()
		return nil, beep.Format{}, err
	}
	if !h.pcm || (h.bits != 8 && h.bits != 16 && h.bits != 24) || h.blockAlign != h.channels*h.bits/8 {
		rc.Close()
		return nil, beep.Format{}, fmt.Errorf("wav: %d-channel %d-bit sample encoding not read natively", h.channels, h.bits)
	}
	if _, err := io.CopyN(io.Discard, rc, h.dataOffset); err != nil {
		rc.Close()
		return nil, beep.Format{}, fmt.Errorf("wav: %w", err)
	}
	return &wavMultichannel{r: rc, h: h, m: m}, beep.Format{
		SampleRate:  beep.SampleRate(h.sampleRate),
		NumChannels: h.channels,
		Precision:   h.bits / 8,
	}, nil
}

// wavMultichannel streams integer PCM of more than two channels through a
// stereo downmix. Samples are read as beep's WAV decoder reads them
// (gopxl/beep v2.1.1 wav), and its length, position and seeking are in the
// same whole frames.
type wavMultichannel struct {
	r   io.ReadCloser
	h   wavHead
	m   downmix
	pos int64 // bytes of data read
	buf []byte
	err error
}

func (d *wavMultichannel) Stream(samples [][2]float64) (int, bool) {
	if d.err != nil || d.pos >= d.h.dataSize {
		return 0, false
	}
	align := int64(d.h.blockAlign)
	want := min(int64(len(samples))*align, (d.h.dataSize-d.pos)/align*align)
	if int64(cap(d.buf)) < want {
		d.buf = make([]byte, want)
	}
	p := d.buf[:want]
	got, err := io.ReadFull(d.r, p)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		d.err = fmt.Errorf("wav: %w", err)
	}
	n := got / d.h.blockAlign
	width := d.h.bits / 8
	for j := range n {
		frame := p[j*d.h.blockAlign:]
		var l, r float64
		for c := range d.h.channels {
			s := frame[c*width:]
			var v float64
			switch width {
			case 1:
				v = float64(s[0])/(1<<8)*2 - 1
			case 2:
				v = float64(int16(binary.LittleEndian.Uint16(s))) / (1 << 15)
			case 3:
				v = float64(int32(uint32(s[0])<<8|uint32(s[1])<<16|uint32(s[2])<<24)>>8) / (1 << 23)
			}
			l += d.m.left[c] * v
			r += d.m.right[c] * v
		}
		samples[j] = [2]float64{l, r}
	}
	d.pos += int64(n) * align
	if n == 0 {
		d.pos = d.h.dataSize // a truncated file ends here
		return 0, false
	}
	return n, true
}

func (d *wavMultichannel) Err() error { return d.err }

func (d *wavMultichannel) Len() int { return int(d.h.dataSize / int64(d.h.blockAlign)) }

func (d *wavMultichannel) Position() int { return int(d.pos / int64(d.h.blockAlign)) }

func (d *wavMultichannel) Seek(p int) error {
	rs, ok := d.r.(io.Seeker)
	if !ok {
		return errors.New("wav: seek: source is not seekable")
	}
	if p < 0 || p > d.Len() {
		return fmt.Errorf("wav: seek position %v out of range [%v, %v]", p, 0, d.Len())
	}
	pos := int64(p) * int64(d.h.blockAlign)
	if _, err := rs.Seek(d.h.dataOffset+pos, io.SeekStart); err != nil {
		return fmt.Errorf("wav: seek error: %w", err)
	}
	d.pos = pos
	return nil
}

func (d *wavMultichannel) Close() error {
	if err := d.r.Close(); err != nil {
		return fmt.Errorf("wav: %w", err)
	}
	return nil
}

// vorbisLayout refuses a Vorbis stream above stereo natively: its channel
// order is defined (Vorbis I 4.3.9) up to 8 channels, so the error leaves it
// to FFmpeg, but no native downmix of it has been verified with real
// decoded samples here.
func vorbisLayout(channels int) error {
	if channels <= 2 {
		return nil
	}
	if channels > 8 {
		return unknownLayout("Vorbis", channels, "no defined channel order")
	}
	return &layoutError{"Vorbis", channels, "no verified native stereo reproduction", false}
}

// decodeVorbis decodes an Ogg Vorbis source of at most two channels through
// beep's decoder. A head that is not Vorbis is left to it to report.
func decodeVorbis(rc io.ReadCloser, beepDecode func(io.ReadCloser) (beep.StreamSeekCloser, beep.Format, error)) (beep.StreamSeekCloser, beep.Format, error) {
	channels := 0
	rc, err := peekSource(rc, func(r io.Reader) {
		// Hidden from io.Seeker: the headers are enough, not the length.
		if v, err := oggvorbis.NewReader(struct{ io.Reader }{r}); err == nil {
			channels = v.Channels()
		}
	})
	if err != nil {
		rc.Close()
		return nil, beep.Format{}, fmt.Errorf("ogg/vorbis: %w", err)
	}
	if err := vorbisLayout(channels); err != nil {
		rc.Close()
		return nil, beep.Format{}, err
	}
	return beepDecode(rc)
}
