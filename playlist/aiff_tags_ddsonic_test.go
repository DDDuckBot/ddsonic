package playlist

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

// id3v23 builds an ID3v2.3 tag holding the given text frames.
func id3v23(frames ...[2]string) []byte {
	var body bytes.Buffer
	for _, f := range frames {
		data := append([]byte{0}, f[1]...) // ISO-8859-1 text
		body.WriteString(f[0])
		_ = binary.Write(&body, binary.BigEndian, uint32(len(data)))
		body.Write([]byte{0, 0})
		body.Write(data)
	}
	return append(id3Header(body.Len()), body.Bytes()...)
}

// id3Header is a v2.3 header claiming size bytes of frames.
func id3Header(size int) []byte {
	return []byte{'I', 'D', '3', 3, 0, 0,
		byte(size>>21) & 0x7f, byte(size>>14) & 0x7f, byte(size>>7) & 0x7f, byte(size) & 0x7f}
}

// chunk is one IFF chunk, padded to an even length.
func chunk(id string, data []byte) []byte {
	b := append([]byte(id), 0, 0, 0, 0)
	binary.BigEndian.PutUint32(b[4:], uint32(len(data)))
	b = append(b, data...)
	if len(data)%2 == 1 {
		b = append(b, 0)
	}
	return b
}

// form wraps chunks in a FORM container of the given type.
func form(kind string, chunks ...[]byte) []byte {
	body := []byte(kind)
	for _, c := range chunks {
		body = append(body, c...)
	}
	return chunk("FORM", body)
}

var aiffTags = id3v23(
	[2]string{"TIT2", "Duck Song"},
	[2]string{"TPE1", "Daphnis"},
	[2]string{"TALB", "Pond"},
	[2]string{"TCON", "Ambient"},
)

func writeAIFF(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	return path
}

func TestTrackFromPathReadsAIFFID3Chunk(t *testing.T) {
	comm := chunk("COMM", make([]byte, 18))
	tests := []struct {
		name string
		file string
		data []byte
	}{
		{"AIFF, ID3 after odd-sized SSND", "a.aiff",
			form("AIFF", comm, chunk("SSND", make([]byte, 1001)), chunk("ID3 ", aiffTags))},
		{"AIFF-C, lower-case id3 before SSND", "b.aifc",
			form("AIFC", chunk("FVER", make([]byte, 4)), comm, chunk("id3 ", aiffTags), chunk("SSND", make([]byte, 64)))},
		{".aif extension", "c.aif",
			form("AIFF", comm, chunk("ID3 ", aiffTags))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := TrackFromPath(writeAIFF(t, tt.file, tt.data))
			if got.Title != "Duck Song" || got.Artist != "Daphnis" || got.Album != "Pond" || got.Genre != "Ambient" {
				t.Fatalf("track = %+v, want Duck Song / Daphnis / Pond / Ambient", got)
			}
		})
	}
}

func TestTrackFromPathFallsBackToFilenameForUnreadableAIFF(t *testing.T) {
	comm := chunk("COMM", make([]byte, 18))
	whole := form("AIFF", comm, chunk("ID3 ", aiffTags))
	id3 := chunk("ID3 ", aiffTags)
	binary.BigEndian.PutUint32(id3[4:8], 1<<20) // ID3 chunk size past EOF
	overrun := form("AIFF", comm, id3)
	huge := form("AIFF", comm, chunk("ID3 ", append(id3Header(256<<20-1), make([]byte, 32)...)))

	tests := []struct {
		name string
		data []byte
	}{
		{"no ID3 chunk", form("AIFF", comm, chunk("SSND", make([]byte, 16)))},
		{"ID3 chunk overruns file", overrun},
		{"truncated file", whole[:len(whole)-10]},
		{"ID3 header claims 256 MiB in a small chunk", huge},
		{"not a FORM file", append([]byte("RIFF"), whole[4:]...)},
		{"FORM of another type", form("8SVX", comm, chunk("ID3 ", aiffTags))},
		{"empty file", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := TrackFromPath(writeAIFF(t, "Daphnis - Fallback.aiff", tt.data))
			if got.Title != "Fallback" || got.Artist != "Daphnis" || got.Album != "" {
				t.Fatalf("track = %+v, want filename fallback Daphnis / Fallback", got)
			}
		})
	}
}
