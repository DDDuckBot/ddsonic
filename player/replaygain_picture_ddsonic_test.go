package player

// ddsonic (#38): Volume Normalization's ReplayGain tags in files that also
// embed a picture, read by the tracked dhowden/tag replacement
// (third_party/dhowden-tag, patch 0001). The files are synthetic and carry
// tags only.

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"os"
	"testing"

	"github.com/dhowden/tag"
)

// pictureBody is a FLAC PICTURE block's body (also the payload of an Ogg
// METADATA_BLOCK_PICTURE comment): a front cover of mime, data.
func pictureBody(mime string, data []byte) []byte {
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

var pictureGainTags = []string{"REPLAYGAIN_TRACK_GAIN=-7.00 dB", "REPLAYGAIN_TRACK_PEAK=0.9", "REPLAYGAIN_ALBUM_GAIN=-4.00 dB", "REPLAYGAIN_ALBUM_PEAK=0.95"}

var pictureGain = replayGain{
	track: gainTag{gain: -7, peak: 0.9, hasGain: true, hasPeak: true},
	album: gainTag{gain: -4, peak: 0.95, hasGain: true, hasPeak: true},
}

// A FLAC file's picture block comes before its comments: the gains after it
// are read as without it.
func TestReplayGainAfterAFLACPicture(t *testing.T) {
	picture := pictureBody("image/png", []byte("\x89PNG\r\n\x1a\nsynthetic cover"))
	comments := flacComments(pictureGainTags...)[4:] // the comment block, from its header on
	data := []byte("fLaC")
	n := len(picture)
	data = append(data, 6, byte(n>>16), byte(n>>8), byte(n))
	data = append(append(data, picture...), comments...)

	if got := readReplayGain(writeTemp(t, "a.flac", data)); got != pictureGain {
		t.Fatalf("readReplayGain = %+v, want %+v", got, pictureGain)
	}
}

// An Ogg Vorbis file's picture is a METADATA_BLOCK_PICTURE comment: the
// gains beside it are read, and so is the picture, byte for byte.
func TestReplayGainBesideAnOggVorbisPicture(t *testing.T) {
	cover := []byte("\x89PNG\r\n\x1a\nsynthetic ogg cover")
	comments := append([]string{"TITLE=Song", "METADATA_BLOCK_PICTURE=" + base64.StdEncoding.EncodeToString(pictureBody("image/png", cover))}, pictureGainTags...)
	var pkt bytes.Buffer
	pkt.WriteString("\x03vorbis")
	binary.Write(&pkt, binary.LittleEndian, uint32(4))
	pkt.WriteString("test")
	binary.Write(&pkt, binary.LittleEndian, uint32(len(comments)))
	for _, c := range comments {
		binary.Write(&pkt, binary.LittleEndian, uint32(len(c)))
		pkt.WriteString(c)
	}
	ident := append([]byte("\x01vorbis"), make([]byte, 23)...)
	data := append(testOggPage(oggBOS, 1, 0, ident), testOggPage(0, 1, 1, pkt.Bytes())...)
	path := writeTemp(t, "a.ogg", data)

	if got := readReplayGain(path); got != pictureGain {
		t.Fatalf("readReplayGain = %+v, want %+v", got, pictureGain)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	m, err := tag.ReadFrom(f)
	if err != nil {
		t.Fatal(err)
	}
	if m.Title() != "Song" || m.Picture() == nil || !bytes.Equal(m.Picture().Data, cover) {
		t.Fatalf("title %q, picture %+v; want Song and the cover", m.Title(), m.Picture())
	}
}
