package artwork

// ddsonic (#38): a local file's embedded picture, read by the tracked
// dhowden/tag replacement (third_party/dhowden-tag, patch 0001). The files
// are synthetic FLAC heads with no audio. local returns the decoded image
// (decode once, budgeted), so the embedded and folder covers are real PNGs
// of different sizes, told apart by their bounds.

import (
	"bytes"
	"encoding/binary"
	"image"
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
	audio := filepath.Join(dir, "song.flac")
	if err := os.WriteFile(audio, flacPictureFile(pngBytes(t, 3, 2)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cover.png"), pngBytes(t, 5, 4), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := local(audio)
	if err != nil || got == nil || got.Bounds() != image.Rect(0, 0, 3, 2) {
		t.Fatalf("local = %v, %v; want the embedded 3x2 cover", bounds(got), err)
	}
}

// A picture cut short is no picture: the folder's cover is used instead.
func TestTruncatedEmbeddedPictureFallsBackToTheFolderCover(t *testing.T) {
	dir := t.TempDir()
	whole := flacPictureFile(pngBytes(t, 3, 2))
	cut := whole[:len(whole)-16-8] // drops the comment block and half the picture's data
	audio := filepath.Join(dir, "song.flac")
	if err := os.WriteFile(audio, cut, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "cover.png"), pngBytes(t, 5, 4), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := local(audio)
	if err != nil || got == nil || got.Bounds() != image.Rect(0, 0, 5, 4) {
		t.Fatalf("local = %v, %v; want the folder 5x4 cover", bounds(got), err)
	}
}

// bounds reports an image's bounds for a failure message, nil included.
func bounds(img image.Image) any {
	if img == nil {
		return nil
	}
	return img.Bounds()
}
