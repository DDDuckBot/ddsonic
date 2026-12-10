package player

// ddsonic: a synthetic Ogg Vorbis stream, built here bit by bit so that no
// recorded or third-party audio is needed (player/testdata/README.md). Each
// logical stream is a minimal valid Vorbis I stream: mono, 44.1 kHz, 256-
// sample blocks, one codebook, one floor 1 and one residue that never code
// anything, and silent audio packets whose floors are all unused. Its
// comment header holds the comments a test asks for. Logical streams with
// distinct serial numbers, each ending in an EOS page, concatenate into a
// chained stream, as an Icecast Ogg station sends.

import (
	"bytes"
	"encoding/binary"
)

// vorbisBits packs bits least significant first, as Vorbis I does.
type vorbisBits struct {
	out  []byte
	used uint // bits used in the last byte
}

func (b *vorbisBits) put(v uint64, n uint) {
	for i := uint(0); i < n; i++ {
		if b.used == 0 {
			b.out = append(b.out, 0)
		}
		if v>>i&1 != 0 {
			b.out[len(b.out)-1] |= 1 << b.used
		}
		b.used = (b.used + 1) % 8
	}
}

func vorbisIdentHeader() []byte {
	var h bytes.Buffer
	h.WriteString("\x01vorbis")
	binary.Write(&h, binary.LittleEndian, uint32(0))     // version
	h.WriteByte(1)                                       // channels
	binary.Write(&h, binary.LittleEndian, uint32(44100)) // rate
	binary.Write(&h, binary.LittleEndian, [3]uint32{})   // bitrates
	h.WriteByte(0x88)                                    // blocksizes 2^8, 2^8
	h.WriteByte(1)                                       // framing
	return h.Bytes()
}

func vorbisCommentHeader(comments []string) []byte {
	var h bytes.Buffer
	h.WriteString("\x03vorbis")
	const vendor = "ddsonic synthetic fixture"
	binary.Write(&h, binary.LittleEndian, uint32(len(vendor)))
	h.WriteString(vendor)
	binary.Write(&h, binary.LittleEndian, uint32(len(comments)))
	for _, c := range comments {
		binary.Write(&h, binary.LittleEndian, uint32(len(c)))
		h.WriteString(c)
	}
	h.WriteByte(1) // framing
	return h.Bytes()
}

func vorbisSetupHeader() []byte {
	var b vorbisBits
	b.put(0, 8) // one codebook
	b.put(0x564342, 24)
	b.put(1, 16)  // dimensions
	b.put(2, 24)  // entries
	b.put(0, 1)   // not ordered
	b.put(0, 1)   // not sparse
	b.put(0, 5)   // entry 0: length 1
	b.put(0, 5)   // entry 1: length 1
	b.put(0, 4)   // no lookup
	b.put(0, 6)   // one time-domain transform
	b.put(0, 16)  // ... of type 0
	b.put(0, 6)   // one floor
	b.put(1, 16)  // ... of type 1
	b.put(1, 5)   // one partition
	b.put(0, 4)   // ... of class 0
	b.put(0, 3)   // class 0: dimension 1
	b.put(0, 2)   // ... no subclasses
	b.put(0, 8)   // ... subclass book none
	b.put(1, 2)   // multiplier 2
	b.put(8, 4)   // range bits
	b.put(128, 8) // X list
	b.put(0, 6)   // one residue
	b.put(0, 16)  // ... of type 0
	b.put(0, 24)  // begin
	b.put(0, 24)  // end
	b.put(0, 24)  // partition size 1
	b.put(0, 6)   // one classification
	b.put(0, 8)   // classbook 0
	b.put(0, 3)   // cascade: no books
	b.put(0, 1)   // ... no high bits
	b.put(0, 6)   // one mapping
	b.put(0, 16)  // ... of type 0
	b.put(0, 1)   // one submap
	b.put(0, 1)   // no coupling
	b.put(0, 2)   // reserved
	b.put(0, 8)   // submap 0: unused time config
	b.put(0, 8)   // ... floor 0
	b.put(0, 8)   // ... residue 0
	b.put(0, 6)   // one mode
	b.put(0, 1)   // short blocks
	b.put(0, 16)  // window type
	b.put(0, 16)  // transform type
	b.put(0, 8)   // mapping 0
	b.put(1, 1)   // framing
	return append([]byte("\x05vorbis"), b.out...)
}

// oggCRC is the Ogg page checksum: CRC-32, polynomial 0x04c11db7, MSB first.
func oggCRC(data []byte) uint32 {
	var crc uint32
	for _, c := range data {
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

// synthOggPage frames packets, each under 255 bytes, as one page.
func synthOggPage(flags byte, granule int64, serial, seq uint32, packets ...[]byte) []byte {
	var lacing, body []byte
	for _, p := range packets {
		if len(p) >= 255 {
			panic("synthetic Ogg packet too long")
		}
		lacing = append(lacing, byte(len(p)))
		body = append(body, p...)
	}
	var h bytes.Buffer
	h.WriteString("OggS")
	h.WriteByte(0)
	h.WriteByte(flags)
	binary.Write(&h, binary.LittleEndian, granule)
	binary.Write(&h, binary.LittleEndian, serial)
	binary.Write(&h, binary.LittleEndian, seq)
	binary.Write(&h, binary.LittleEndian, uint32(0)) // checksum, set below
	h.WriteByte(byte(len(lacing)))
	h.Write(lacing)
	h.Write(body)
	page := h.Bytes()
	binary.LittleEndian.PutUint32(page[22:], oggCRC(page))
	return page
}

// synthVorbisStream is one logical Ogg Vorbis stream with comments and
// four silent audio packets (384 samples).
func synthVorbisStream(serial uint32, comments ...string) []byte {
	silent := []byte{0} // audio packet, mode 0, every floor unused
	var s []byte
	s = append(s, synthOggPage(0x02, 0, serial, 0, vorbisIdentHeader())...)
	s = append(s, synthOggPage(0x00, 0, serial, 1, vorbisCommentHeader(comments), vorbisSetupHeader())...)
	s = append(s, synthOggPage(0x04, 384, serial, 2, silent, silent, silent, silent)...)
	return s
}
