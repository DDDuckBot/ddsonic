package playlist

// ddsonic (#38): library scanning of files with an embedded picture, read by
// the tracked dhowden/tag replacement (third_party/dhowden-tag, patch 0001).
// The files are synthetic FLAC heads of metadata blocks only, with no audio.

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/dhowden/tag"
)

// flacBlock is one FLAC metadata block: its header, then body.
func flacBlock(typ byte, last bool, body []byte) []byte {
	if last {
		typ |= 0x80
	}
	n := len(body)
	return append([]byte{typ, byte(n >> 16), byte(n >> 8), byte(n)}, body...)
}

// flacPictureBody is a PICTURE block's body: a front cover of mime, data.
func flacPictureBody(mime string, data []byte) []byte {
	var b bytes.Buffer
	binary.Write(&b, binary.BigEndian, uint32(3))
	binary.Write(&b, binary.BigEndian, uint32(len(mime)))
	b.WriteString(mime)
	binary.Write(&b, binary.BigEndian, uint32(0)) // no description
	binary.Write(&b, binary.BigEndian, [4]uint32{1, 1, 24, 0})
	binary.Write(&b, binary.BigEndian, uint32(len(data)))
	b.Write(data)
	return b.Bytes()
}

// flacCommentBody is a VORBIS_COMMENT block's body.
func flacCommentBody(comments ...string) []byte {
	var b bytes.Buffer
	binary.Write(&b, binary.LittleEndian, uint32(4))
	b.WriteString("test")
	binary.Write(&b, binary.LittleEndian, uint32(len(comments)))
	for _, c := range comments {
		binary.Write(&b, binary.LittleEndian, uint32(len(c)))
		b.WriteString(c)
	}
	return b.Bytes()
}

// flacWithPicture is a FLAC head with the picture block before the
// comments, so the comments are read only after the picture.
func flacWithPicture(picture []byte, comments ...string) []byte {
	out := []byte("fLaC")
	out = append(out, flacBlock(6, false, flacPictureBody("image/png", picture))...)
	return append(out, flacBlock(4, true, flacCommentBody(comments...))...)
}

func writeTagFile(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// A scanned file keeps its tags, and its embedded picture is cached byte
// for byte.
func TestScanKeepsTagsAndEmbeddedPicture(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	picture := []byte("\x89PNG\r\n\x1a\nsynthetic cover bytes")
	path := writeTagFile(t, "song.flac", flacWithPicture(picture, "TITLE=Song", "ARTIST=Band", "ALBUM=Record", "TRACKNUMBER=4"))

	tr, ok := readTagsWithOptions(path, true)
	if !ok || tr.Title != "Song" || tr.Artist != "Band" || tr.Album != "Record" || tr.TrackNumber != 4 {
		t.Fatalf("tags = %+v (ok %v), want Song, Band, Record, track 4", tr, ok)
	}
	if tr.AlbumArtURL == "" {
		t.Fatal("the embedded picture was not cached")
	}
	cached, err := os.ReadFile(filepath.Join(os.Getenv("HOME"), ".local", "share", "ddsonic", albumArtCacheDir, filepath.Base(tr.AlbumArtURL)))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(cached, picture) {
		t.Fatalf("cached picture = %q, want %q", cached, picture)
	}
}

// A valid picture larger than the reader's up-front allocation is read
// whole, through the incremental branch patch 0001 now uses, and the
// comments after it are still read.
func TestPictureOverTheUpfrontLimitIsReadWhole(t *testing.T) {
	picture := make([]byte, 11<<20) // readBytesMaxUpfront is 10 MiB
	for i := range picture {
		picture[i] = byte(i * 7)
	}
	f, err := os.Open(writeTagFile(t, "big.flac", flacWithPicture(picture, "TITLE=Song")))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	m, err := tag.ReadFrom(f)
	if err != nil {
		t.Fatal(err)
	}
	if m.Picture() == nil || !bytes.Equal(m.Picture().Data, picture) {
		t.Fatal("the large picture was not read whole")
	}
	if m.Picture().MIMEType != "image/png" || m.Title() != "Song" {
		t.Fatalf("mime %q, title %q; want image/png, Song", m.Picture().MIMEType, m.Title())
	}
}

// A file whose picture is cut short is scanned by its name, as any file
// whose tags cannot be read.
func TestTruncatedPictureFallsBackToTheFileName(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	whole := flacWithPicture([]byte("0123456789abcdef"), "TITLE=Song")
	cut := whole[:len("fLaC")+4+len(flacPictureBody("image/png", nil))+8] // half the picture's data
	path := writeTagFile(t, "Band - Song.flac", cut)

	tr, ok := readTagsWithOptions(path, true)
	if want := TrackFromFilename(path); !ok || !reflect.DeepEqual(tr, want) {
		t.Fatalf("readTags = %+v (ok %v), want the file-name track %+v", tr, ok, want)
	}
}
