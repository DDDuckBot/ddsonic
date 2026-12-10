package artwork

// ddsonic (#38): a local file's embedded picture, read by the tracked
// dhowden/tag replacement (third_party/dhowden-tag, patch 0001). The files
// are synthetic FLAC heads with no audio.

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

// flacPictureFile is a FLAC head of one PICTURE block, a front cover of
// data, followed by an empty comment block.
func flacPictureFile(data []byte) []byte {
	var p bytes.Buffer
	binary.Write(&p, binary.BigEndian, uint32(3))
	binary.Write(&p, binary.BigEndian, uint32(len("image/png")))
	p.WriteString("image/png")
	binary.Write(&p, binary.BigEndian, uint32(0))
	binary.Write(&p, binary.BigEndian, [4]uint32{1, 1, 24, 0})
	binary.Write(&p, binary.BigEndian, uint32(len(data)))
	p.Write(data)
	n := p.Len()
	out := append([]byte("fLaC"), 6, byte(n>>16), byte(n>>8), byte(n))
	out = append(out, p.Bytes()...)
	comments := []byte{4, 0, 0, 0, 't', 'e', 's', 't', 0, 0, 0, 0}
	return append(append(out, 0x84, 0, 0, byte(len(comments))), comments...)
}

func TestEmbeddedPictureIsUsed(t *testing.T) {
	dir := t.TempDir()
	cover := []byte("\x89PNG\r\n\x1a\nembedded cover")
	audio := filepath.Join(dir, "song.flac")
	if err := os.WriteFile(audio, flacPictureFile(cover), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cover.png"), []byte("folder cover"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := local(audio)
	if err != nil || !bytes.Equal(got, cover) {
		t.Fatalf("local = %q, %v; want the embedded cover", got, err)
	}
}

// A picture cut short is no picture: the folder's cover is used instead.
func TestTruncatedEmbeddedPictureFallsBackToTheFolderCover(t *testing.T) {
	dir := t.TempDir()
	whole := flacPictureFile([]byte("0123456789abcdef"))
	cut := whole[:len(whole)-16-8] // drops the comment block and half the picture's data
	audio := filepath.Join(dir, "song.flac")
	if err := os.WriteFile(audio, cut, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cover.png"), []byte("folder cover"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := local(audio)
	if err != nil || string(got) != "folder cover" {
		t.Fatalf("local = %q, %v; want the folder cover", got, err)
	}
}
