package player

import (
	"encoding/binary"
	"io"
	"sync/atomic"
)

// ddsonic: Ogg FLAC stations.
//
// An HTTP Ogg stream is opened for the chained Vorbis decoder. When its
// first page is instead the head of an Ogg FLAC stream, the Vorbis decoder
// would refuse it and the URL would be opened a second time for ffmpeg,
// which then plays another response than the one inspected, and reports
// nothing of its source. So the first page is read before choosing: a
// checksummed Ogg FLAC head sends this same body, its first page included,
// to the piped ffmpeg decoder, and anything else goes to the Vorbis decoder
// unchanged, with the existing fallback.
//
// The source reported is what the STREAMINFO of the logical stream being
// read declares. The reader follows the page headers of the body it passes
// to ffmpeg: a chained stream's next head replaces it (or clears it, if it
// is not FLAC), and any page it cannot follow (not Ogg, interleaved logical
// streams) clears it for good. ffmpeg's output is the device format and is
// never reported as the source.

const (
	oggHeaderSize = 27
	oggFlagBOS    = 0x02
	oggFlagEOS    = 0x04
)

// oggFLACReader passes an Ogg body through unchanged while following its
// page headers. Before it is handed on, prime reads the first page; those
// bytes are then read back first.
type oggFLACReader struct {
	rc      io.ReadCloser
	pending []byte // read by prime, not yet passed on
	readErr error  // the read error that ended prime, after pending

	watching bool   // the pages are still being followed
	page     []byte // the page header being read; a head page's whole page
	need     int    // len(page) at which the page can be looked at again
	skip     int    // payload bytes of the current page still to pass
	pages    int    // pages read
	serial   uint32 // the logical stream being read
	open     bool   // it has begun and not ended

	source atomic.Pointer[SourceFormat]
}

func newOggFLACReader(rc io.ReadCloser) *oggFLACReader {
	return &oggFLACReader{rc: rc, watching: true, need: oggHeaderSize}
}

// prime reads at least the first page and reports whether it is the
// checksummed head of an Ogg FLAC stream.
func (r *oggFLACReader) prime() bool {
	buf := make([]byte, 512)
	for r.watching && r.pages == 0 && r.readErr == nil {
		n, err := r.rc.Read(buf)
		r.pending = append(r.pending, buf[:n]...)
		r.feed(buf[:n])
		r.readErr = err
	}
	return r.pages > 0 && r.source.Load() != nil
}

func (r *oggFLACReader) Read(p []byte) (int, error) {
	if len(r.pending) > 0 {
		n := copy(p, r.pending)
		r.pending = r.pending[n:]
		return n, nil
	}
	if r.readErr != nil {
		return 0, r.readErr
	}
	n, err := r.rc.Read(p)
	r.feed(p[:n])
	return n, err
}

func (r *oggFLACReader) Close() error { return r.rc.Close() }

// detected is the source the logical stream being read declares.
func (r *oggFLACReader) detected() SourceFormat {
	if f := r.source.Load(); f != nil {
		return *f
	}
	return SourceFormat{}
}

// stopWatching passes the rest through without following it.
func (r *oggFLACReader) stopWatching() {
	r.watching = false
	r.page = nil
}

// lose stops following a body that is no longer understood, and with it
// reporting any source.
func (r *oggFLACReader) lose() {
	r.stopWatching()
	r.source.Store(nil)
}

func (r *oggFLACReader) feed(b []byte) {
	for len(b) > 0 && r.watching {
		if r.skip > 0 {
			k := min(r.skip, len(b))
			r.skip -= k
			b = b[k:]
			continue
		}
		k := min(r.need-len(r.page), len(b))
		r.page = append(r.page, b[:k]...)
		b = b[k:]
		if len(r.page) == r.need {
			r.advance()
		}
	}
}

// advance looks at the page read so far: it asks for more of it, or ends it.
func (r *oggFLACReader) advance() {
	p := r.page
	if string(p[:4]) != "OggS" || p[4] != 0 {
		r.lose()
		return
	}
	hdr := oggHeaderSize + int(p[26])
	if len(p) < hdr {
		r.need = hdr
		return
	}
	body := 0
	for _, l := range p[oggHeaderSize:hdr] {
		body += int(l)
	}
	bos := p[5]&oggFlagBOS != 0
	if bos && len(p) < hdr+body {
		r.need = hdr + body
		return
	}
	r.endPage(p, hdr)
	if !r.watching {
		return
	}
	if !bos {
		r.skip = body
	}
	r.page = r.page[:0]
	r.need = oggHeaderSize
}

// endPage accounts for one page: hdr is its header size, and a head page
// is whole.
func (r *oggFLACReader) endPage(p []byte, hdr int) {
	r.pages++
	flags, serial := p[5], binary.LittleEndian.Uint32(p[14:18])
	if flags&oggFlagBOS != 0 {
		if r.open || !oggPageChecksumOK(p) {
			r.lose() // interleaved logical streams, or a damaged head
			return
		}
		r.serial, r.open = serial, true
		if f, ok := oggFLACHead(p[oggHeaderSize:hdr], p[hdr:]); ok {
			r.source.Store(&f)
		} else {
			r.source.Store(nil)
		}
	} else if !r.open || serial != r.serial {
		r.lose()
		return
	}
	if flags&oggFlagEOS != 0 {
		r.open = false
	}
}

// oggFLACHead is the source a head page declares, when its one packet is an
// Ogg FLAC mapping header (version 1) with a valid STREAMINFO.
func oggFLACHead(lacing, pkt []byte) (SourceFormat, bool) {
	// The head page carries exactly the first packet.
	if len(lacing) == 0 || lacing[len(lacing)-1] == 255 {
		return SourceFormat{}, false
	}
	for _, l := range lacing[:len(lacing)-1] {
		if l != 255 {
			return SourceFormat{}, false
		}
	}
	if len(pkt) < 51 || pkt[0] != 0x7f || string(pkt[1:5]) != "FLAC" || pkt[5] != 1 ||
		string(pkt[9:13]) != "fLaC" || pkt[13]&0x7f != 0 ||
		int(pkt[14])<<16|int(pkt[15])<<8|int(pkt[16]) != 34 {
		return SourceFormat{}, false
	}
	si := pkt[17:51]
	rate := int(si[10])<<12 | int(si[11])<<4 | int(si[12])>>4
	channels := int(si[12]>>1&0x07) + 1
	bits := (int(si[12]&0x01)<<4 | int(si[13])>>4) + 1
	if rate <= 0 || rate > 655350 || bits < 4 {
		return SourceFormat{}, false
	}
	return SourceFormat{Codec: "Ogg FLAC", SampleRate: rate, Channels: channels, BitDepth: bits}, true
}

var oggCRCTable = func() (t [256]uint32) {
	for i := range t {
		c := uint32(i) << 24
		for range 8 {
			if c&0x80000000 != 0 {
				c = c<<1 ^ 0x04c11db7
			} else {
				c <<= 1
			}
		}
		t[i] = c
	}
	return t
}()

// oggPageChecksumOK checks a whole page against its checksum field.
func oggPageChecksumOK(p []byte) bool {
	var crc uint32
	for i, b := range p {
		if i >= 22 && i < 26 {
			b = 0
		}
		crc = crc<<8 ^ oggCRCTable[byte(crc>>24)^b]
	}
	return crc == binary.LittleEndian.Uint32(p[22:26])
}

// buildOggFLACPipeline decodes an Ogg FLAC station's body, primed by ogg,
// with the piped ffmpeg decoder, reporting the source its pages declare.
func (p *Player) buildOggFLACPipeline(ogg *oggFLACReader, path string, src sourceResult) (*trackPipeline, error) {
	decoder, format, err := decodeFFmpegPipeStream(ogg, p.sr, p.bitDepth, src.live)
	if err != nil {
		ogg.Close()
		return nil, err
	}
	if err := decoder.waitForInitialAudio(ffmpegPipeTimeout); err != nil {
		return nil, err
	}
	return p.prefetchNetworkPipeline(&trackPipeline{
		decoder:       decoder,
		stream:        decoder,
		format:        format,
		path:          path,
		contentLength: src.contentLength,
		live:          src.live,
		source:        ogg.detected,
	}, src.prefetch), nil
}
