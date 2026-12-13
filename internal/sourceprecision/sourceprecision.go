// Package sourceprecision reads the PCM precision a local WAV or FLAC file
// declares in its own header (ddsonic, #330).
//
// Only the file's own declaration counts: a WAV fmt chunk or a FLAC
// STREAMINFO block. Nothing is inferred from a decoder, FFmpeg, the
// application's transport, the mixer or the device. A header that is
// missing, unsupported or inconsistent yields nothing. Reads are bounded: a
// few small reads at fixed offsets, whatever the file's size.
package sourceprecision

import (
	"encoding/binary"
	"io"
	"os"
	"strconv"
	"syscall"
)

// Precision is a source's declared sample precision.
type Precision struct {
	Bits      int  // significant bits per sample
	Container int  // bits per stored sample, when wider than Bits
	Float     bool // IEEE floating point, else integer
}

// String names the precision, e.g. "24-bit integer" or "32-bit float".
func (p Precision) String() string {
	if p.Bits <= 0 {
		return ""
	}
	kind := " integer"
	if p.Float {
		kind = " float"
	}
	s := strconv.Itoa(p.Bits) + "-bit" + kind
	if p.Container > p.Bits {
		s += " (" + strconv.Itoa(p.Container) + "-bit container)"
	}
	return s
}

// File reads the precision path declares. Only a regular file is opened,
// so a FIFO or device never blocks the caller.
func File(path string) (Precision, bool) {
	if fi, err := os.Stat(path); err != nil || !fi.Mode().IsRegular() {
		return Precision{}, false
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return Precision{}, false
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return Precision{}, false // replaced since the first check
	}
	var magic [4]byte
	if _, err := f.ReadAt(magic[:], 0); err != nil {
		return Precision{}, false
	}
	if string(magic[:]) == "fLaC" {
		return readFLAC(f)
	}
	return readWAV(f)
}

// readFLAC reads the STREAMINFO block, which a FLAC stream must declare
// first.
func readFLAC(r io.ReaderAt) (Precision, bool) {
	var b [4 + 4 + 34]byte
	if _, err := r.ReadAt(b[:], 0); err != nil {
		return Precision{}, false
	}
	// The first block header: not last or last, type 0, length 34.
	if b[4]&0x7f != 0 || b[5] != 0 || b[6] != 0 || b[7] != 34 {
		return Precision{}, false
	}
	si := b[8:]
	minBlock := int(binary.BigEndian.Uint16(si[0:2]))
	maxBlock := int(binary.BigEndian.Uint16(si[2:4]))
	rate := int(si[10])<<12 | int(si[11])<<4 | int(si[12])>>4
	bits := (int(si[12]&0x01)<<4 | int(si[13])>>4) + 1
	if minBlock < 16 || maxBlock < minBlock || rate <= 0 || rate > 655350 || bits < 4 {
		return Precision{}, false
	}
	return Precision{Bits: bits}, true
}

const (
	wavPCM        = 1
	wavFloat      = 3
	wavExtensible = 0xfffe
	maxWAVChunks  = 64 // chunks walked looking for fmt
)

// The KSDATAFORMAT subtype GUID tail shared by PCM and IEEE float: the
// subformat is the leading format tag.
var ksSubtypeTail = [12]byte{0x00, 0x00, 0x10, 0x00, 0x80, 0x00, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71}

// readWAV reads the fmt chunk of a RIFF WAVE file, walking at most
// maxWAVChunks chunk headers without reading their bodies.
func readWAV(r io.ReaderAt) (Precision, bool) {
	var hdr [12]byte
	if _, err := r.ReadAt(hdr[:], 0); err != nil || string(hdr[0:4]) != "RIFF" || string(hdr[8:12]) != "WAVE" {
		return Precision{}, false
	}
	off := int64(12)
	for range maxWAVChunks {
		var ch [8]byte
		if _, err := r.ReadAt(ch[:], off); err != nil {
			return Precision{}, false
		}
		size := int64(binary.LittleEndian.Uint32(ch[4:8]))
		if string(ch[0:4]) == "fmt " {
			return wavFormat(r, off+8, size)
		}
		off += 8 + size + size&1
	}
	return Precision{}, false
}

// wavFormat reads a fmt chunk body of size bytes at off.
func wavFormat(r io.ReaderAt, off, size int64) (Precision, bool) {
	if size < 16 {
		return Precision{}, false
	}
	var body [40]byte
	n := min(size, int64(len(body)))
	if _, err := r.ReadAt(body[:n], off); err != nil {
		return Precision{}, false
	}
	tag := binary.LittleEndian.Uint16(body[0:2])
	channels := int(binary.LittleEndian.Uint16(body[2:4]))
	rate := binary.LittleEndian.Uint32(body[4:8])
	align := int(binary.LittleEndian.Uint16(body[12:14]))
	bits := int(binary.LittleEndian.Uint16(body[14:16]))
	if channels == 0 || rate == 0 || bits == 0 || align != channels*((bits+7)/8) {
		return Precision{}, false
	}
	switch tag {
	case wavPCM:
		if bits > 32 {
			return Precision{}, false
		}
		return Precision{Bits: bits}, true
	case wavFloat:
		if bits != 32 && bits != 64 {
			return Precision{}, false
		}
		return Precision{Bits: bits, Float: true}, true
	case wavExtensible:
		if n < 40 || binary.LittleEndian.Uint16(body[16:18]) < 22 || bits%8 != 0 {
			return Precision{}, false
		}
		valid := int(binary.LittleEndian.Uint16(body[18:20]))
		if valid == 0 {
			valid = bits // not declared: the container's
		}
		if valid > bits {
			return Precision{}, false
		}
		sub := binary.LittleEndian.Uint32(body[24:28])
		if [12]byte(body[28:40]) != ksSubtypeTail {
			return Precision{}, false
		}
		p := Precision{Bits: valid}
		if valid < bits {
			p.Container = bits
		}
		switch {
		case sub == wavPCM && bits <= 32:
			return p, true
		case sub == wavFloat && valid == bits && (bits == 32 || bits == 64):
			p.Float = true
			return p, true
		}
	}
	return Precision{}, false
}
