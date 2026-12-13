package sourceprecision

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// wavFmt is a WAVE fmt chunk body: tag, channels, rate, bits, and for
// WAVE_FORMAT_EXTENSIBLE the valid bits and subformat tag.
type wavFmt struct {
	tag       uint16
	channels  uint16
	rate      uint32
	bits      uint16
	valid     uint16 // extensible only
	subformat uint16 // extensible only: 1 PCM, 3 IEEE float
	blockAlgn uint16 // 0: channels*bits/8
}

func (f wavFmt) body() []byte {
	var b bytes.Buffer
	align := f.blockAlgn
	if align == 0 {
		align = f.channels * ((f.bits + 7) / 8)
	}
	le := func(v any) { _ = binary.Write(&b, binary.LittleEndian, v) }
	le(f.tag)
	le(f.channels)
	le(f.rate)
	le(f.rate * uint32(align))
	le(align)
	le(f.bits)
	if f.tag == 0xfffe {
		le(uint16(22))
		le(f.valid)
		le(uint32(3)) // channel mask
		le(uint32(f.subformat))
		b.Write([]byte{0x00, 0x00, 0x10, 0x00, 0x80, 0x00, 0x00, 0xaa, 0x00, 0x38, 0x9b, 0x71})
	}
	return b.Bytes()
}

func chunk(id string, body []byte) []byte {
	b := append([]byte(id), binary.LittleEndian.AppendUint32(nil, uint32(len(body)))...)
	b = append(b, body...)
	if len(body)%2 == 1 {
		b = append(b, 0)
	}
	return b
}

func wav(chunks ...[]byte) []byte {
	body := []byte("WAVE")
	for _, c := range chunks {
		body = append(body, c...)
	}
	return chunk("RIFF", body)
}

func writeFile(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestWAVDistinguishesIntegerFromFloat(t *testing.T) {
	samples := chunk("data", make([]byte, 64))
	for _, tt := range []struct {
		name string
		fmt  wavFmt
		want string
	}{
		{"32-bit integer", wavFmt{tag: 1, channels: 2, rate: 48000, bits: 32}, "32-bit integer"},
		{"32-bit float", wavFmt{tag: 3, channels: 2, rate: 48000, bits: 32}, "32-bit float"},
		{"64-bit float", wavFmt{tag: 3, channels: 2, rate: 48000, bits: 64}, "64-bit float"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p, ok := File(writeFile(t, "a.wav", wav(chunk("fmt ", tt.fmt.body()), samples)))
			if !ok || p.String() != tt.want {
				t.Fatalf("File = %q, %v; want %q", p, ok, tt.want)
			}
		})
	}
}

// flac is a FLAC stream head: "fLaC" and a STREAMINFO block declaring rate,
// channels and bits, as the last metadata block.
func flac(rate, channels, bits int) []byte {
	si := make([]byte, 34)
	binary.BigEndian.PutUint16(si[0:2], 4096)
	binary.BigEndian.PutUint16(si[2:4], 4096)
	si[10] = byte(rate >> 12)
	si[11] = byte(rate >> 4)
	si[12] = byte(rate<<4) | byte(channels-1)<<1 | byte((bits-1)>>4)
	si[13] = byte((bits-1)&0x0f) << 4
	b := append([]byte("fLaC"), 0x80, 0, 0, 34)
	return append(append(b, si...), make([]byte, 16)...)
}

func TestFLACMatchesStreamInfo(t *testing.T) {
	for _, tt := range []struct {
		rate, bits int
		want       string
	}{
		{44100, 16, "16-bit integer"},
		{48000, 24, "24-bit integer"},
		{96000, 24, "24-bit integer"},
		{192000, 32, "32-bit integer"},
		{44100, 32, "32-bit integer"},
		{192000, 20, "20-bit integer"},
	} {
		t.Run(tt.want+"@"+strconv.Itoa(tt.rate), func(t *testing.T) {
			p, ok := File(writeFile(t, "a.flac", flac(tt.rate, 2, tt.bits)))
			if !ok || p.String() != tt.want {
				t.Fatalf("File = %q, %v; want %q", p, ok, tt.want)
			}
		})
	}
}

func TestWAVExtensibleDeclaredValidBits(t *testing.T) {
	samples := chunk("data", make([]byte, 64))
	junk := chunk("JUNK", make([]byte, 27)) // odd: padded
	for _, tt := range []struct {
		name string
		fmt  wavFmt
		want string
	}{
		{"24 of 32 integer", wavFmt{tag: 0xfffe, channels: 2, rate: 96000, bits: 32, valid: 24, subformat: 1}, "24-bit integer (32-bit container)"},
		{"20 of 24 integer", wavFmt{tag: 0xfffe, channels: 2, rate: 44100, bits: 24, valid: 20, subformat: 1}, "20-bit integer (24-bit container)"},
		{"32 of 32 integer", wavFmt{tag: 0xfffe, channels: 6, rate: 192000, bits: 32, valid: 32, subformat: 1}, "32-bit integer"},
		{"32 float", wavFmt{tag: 0xfffe, channels: 2, rate: 48000, bits: 32, valid: 32, subformat: 3}, "32-bit float"},
		{"64 float", wavFmt{tag: 0xfffe, channels: 2, rate: 192000, bits: 64, valid: 64, subformat: 3}, "64-bit float"},
		{"valid bits undeclared", wavFmt{tag: 0xfffe, channels: 2, rate: 48000, bits: 24, valid: 0, subformat: 1}, "24-bit integer"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p, ok := File(writeFile(t, "a.wav", wav(junk, chunk("LIST", []byte("INFOxxxx")), chunk("fmt ", tt.fmt.body()), samples)))
			if !ok || p.String() != tt.want {
				t.Fatalf("File = %q, %v; want %q", p, ok, tt.want)
			}
		})
	}
}

func TestUnknownStaysUnknown(t *testing.T) {
	samples := chunk("data", make([]byte, 64))
	fmtWAV := func(f wavFmt) []byte { return wav(chunk("fmt ", f.body()), samples) }
	ext := func(bits, valid, sub uint16) wavFmt {
		return wavFmt{tag: 0xfffe, channels: 2, rate: 48000, bits: bits, valid: valid, subformat: sub}
	}
	badGUID := fmtWAV(ext(24, 24, 1))
	badGUID[len(badGUID)-len(samples)-1] ^= 0xff
	flacWith := func(edit func([]byte)) []byte { b := flac(48000, 2, 24); edit(b); return b }
	for _, tt := range []struct {
		name string
		data []byte
	}{
		{"empty", nil},
		{"MP3", append([]byte("ID3\x04\x00\x00\x00\x00\x00\x00"), make([]byte, 64)...)},
		{"RIFF not WAVE", append([]byte("RIFF\x10\x00\x00\x00AVI "), make([]byte, 16)...)},
		{"RF64", append([]byte("RF64"), fmtWAV(wavFmt{tag: 1, channels: 2, rate: 48000, bits: 24})[4:]...)},
		{"no fmt chunk", wav(samples)},
		{"truncated fmt", fmtWAV(wavFmt{tag: 1, channels: 2, rate: 48000, bits: 24})[:30]},
		{"short fmt", wav(chunk("fmt ", make([]byte, 14)), samples)},
		{"ADPCM", fmtWAV(wavFmt{tag: 2, channels: 2, rate: 44100, bits: 4, blockAlgn: 2048})},
		{"mu-law", fmtWAV(wavFmt{tag: 7, channels: 1, rate: 8000, bits: 8})},
		{"PCM zero bits", fmtWAV(wavFmt{tag: 1, channels: 2, rate: 48000, bits: 0, blockAlgn: 4})},
		{"PCM 64-bit integer", fmtWAV(wavFmt{tag: 1, channels: 2, rate: 48000, bits: 64})},
		{"PCM zero channels", fmtWAV(wavFmt{tag: 1, channels: 0, rate: 48000, bits: 16, blockAlgn: 4})},
		{"PCM zero rate", fmtWAV(wavFmt{tag: 1, channels: 2, rate: 0, bits: 16})},
		{"PCM block align mismatch", fmtWAV(wavFmt{tag: 1, channels: 2, rate: 48000, bits: 24, blockAlgn: 8})},
		{"24-bit float", fmtWAV(wavFmt{tag: 3, channels: 2, rate: 48000, bits: 24})},
		{"extensible valid above container", fmtWAV(ext(24, 32, 1))},
		{"extensible container not bytes", fmtWAV(ext(20, 20, 1))},
		{"extensible partial float", fmtWAV(ext(32, 24, 3))},
		{"extensible unknown subformat", fmtWAV(ext(24, 24, 2))},
		{"extensible foreign GUID", badGUID},
		{"extensible without extension", wav(chunk("fmt ", wavFmt{tag: 0xfffe, channels: 2, rate: 48000, bits: 24}.body()), samples)},
		{"FLAC first block not STREAMINFO", flacWith(func(b []byte) { b[4] = 0x84 })},
		{"FLAC STREAMINFO wrong length", flacWith(func(b []byte) { b[7] = 33 })},
		{"FLAC zero rate", flac(0, 2, 24)},
		{"FLAC rate out of range", flac(700000, 2, 24)},
		{"FLAC 3-bit", flac(48000, 2, 3)},
		{"FLAC block size below 16", flacWith(func(b []byte) { b[8], b[9] = 0, 8 })},
		{"FLAC truncated", flac(48000, 2, 24)[:20]},
		{"FLAC behind ID3", append([]byte("ID3\x04\x00\x00\x00\x00\x00\x00"), flac(48000, 2, 24)...)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if p, ok := File(writeFile(t, "a.wav", tt.data)); ok || p != (Precision{}) {
				t.Fatalf("File = %q, %v; want unknown", p, ok)
			}
		})
	}
	t.Run("missing", func(t *testing.T) {
		if _, ok := File(filepath.Join(t.TempDir(), "none.flac")); ok {
			t.Fatal("missing file declared a precision")
		}
	})
	t.Run("directory", func(t *testing.T) {
		if _, ok := File(t.TempDir()); ok {
			t.Fatal("directory declared a precision")
		}
	})
}
