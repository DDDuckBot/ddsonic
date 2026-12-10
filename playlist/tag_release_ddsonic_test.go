package playlist

// ddsonic: the MusicBrainz release ID in a local file's own tags (#41), read
// by the tracked tag parser from synthetic heads of each supported
// container: metadata only, no audio.

import (
	"bytes"
	"encoding/binary"
	"testing"
)

const (
	tagRel   = "22222222-2222-4222-8222-222222222222"
	tagOther = "55555555-5555-4555-8555-555555555555"
)

// tagMP4Atom is an MP4 atom: size, name, body.
func tagMP4Atom(name string, body ...[]byte) []byte {
	b := bytes.Join(body, nil)
	out := binary.BigEndian.AppendUint32(nil, uint32(8+len(b)))
	return append(append(out, name...), b...)
}

// tagM4A is an M4A head holding iTunes freeform atoms, name→value, as
// Picard writes them.
func tagM4A(tags ...[2]string) []byte {
	var items [][]byte
	for _, t := range tags {
		items = append(items, tagMP4Atom("----",
			tagMP4Atom("mean", []byte{0, 0, 0, 0}, []byte("com.apple.iTunes")),
			tagMP4Atom("name", []byte{0, 0, 0, 0}, []byte(t[0])),
			tagMP4Atom("data", []byte{0, 0, 0, 1, 0, 0, 0, 0}, []byte(t[1]))))
	}
	return append(tagMP4Atom("ftyp", []byte("M4A \x00\x00\x00\x00M4A ")),
		tagMP4Atom("moov", tagMP4Atom("udta", tagMP4Atom("meta", []byte{0, 0, 0, 0}, tagMP4Atom("ilst", items...))))...)
}

// tagOggPage is one Ogg page holding packet.
func tagOggPage(seq uint32, packet []byte) []byte {
	out := []byte("OggS")
	out = append(out, 0, 0)
	out = binary.LittleEndian.AppendUint64(out, 0)
	out = binary.LittleEndian.AppendUint32(out, 1)
	out = binary.LittleEndian.AppendUint32(out, seq)
	out = binary.LittleEndian.AppendUint32(out, 0)
	out = append(out, 1, byte(len(packet)))
	out = append(out, packet...)
	binary.LittleEndian.PutUint32(out[22:], oggCRC(out)) // the parser checks it
	return out
}

// oggCRC is an Ogg page's checksum: CRC-32, polynomial 0x04c11db7, not
// reflected, initial value 0, over the page with its checksum zero.
func oggCRC(page []byte) uint32 {
	var crc uint32
	for _, b := range page {
		crc ^= uint32(b) << 24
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

// tagOpus is an Ogg Opus head whose OpusTags carry comments.
func tagOpus(comments ...string) []byte {
	head := append([]byte("OpusHead"), 1, 2, 0, 0, 0x80, 0xbb, 0, 0, 0, 0, 0)
	return append(tagOggPage(0, head), tagOggPage(1, append([]byte("OpusTags"), flacCommentBody(comments...)...))...)
}

func flacOnlyComments(comments ...string) []byte {
	return append([]byte("fLaC"), flacBlock(4, true, flacCommentBody(comments...))...)
}

// Each container the parser reads gives the release ID its tags name, as
// MusicBrainz Picard writes it, at playback; anything short of one valid
// release ID gives none. A recording ID, release-group ID or ISRC is not a
// release.
func TestPlaybackReadsTheTagReleaseID(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	upper := "22222222-2222-4222-8222-22222222222A"
	for _, tc := range []struct {
		name, file string
		data       []byte
		want       string
	}{
		{"flac vorbis comment", "a.flac", flacOnlyComments("TITLE=Song", "ARTIST=Band", "MUSICBRAINZ_ALBUMID="+tagRel), tagRel},
		{"flac lower-case key, upper-case value", "a.flac", flacOnlyComments("TITLE=Song", "musicbrainz_albumid="+upper), "22222222-2222-4222-8222-22222222222a"},
		{"opus comment", "a.opus", tagOpus("TITLE=Song", "MUSICBRAINZ_ALBUMID="+tagRel), tagRel},
		{"mp3 TXXX", "a.mp3", id3v23([2]string{"TIT2", "Song"}, [2]string{"TXXX", "MusicBrainz Album Id\x00" + tagRel}), tagRel},
		{"aiff ID3 chunk", "a.aiff", form("AIFF", chunk("COMM", make([]byte, 18)), chunk("ID3 ", id3v23([2]string{"TIT2", "Song"}, [2]string{"TXXX", "MusicBrainz Album Id\x00" + tagRel}))), tagRel},
		{"m4a freeform atom", "a.m4a", tagM4A([2]string{"MusicBrainz Album Id", tagRel}), tagRel},
		{"untitled file keeps it", "Band - Song.flac", flacOnlyComments("MUSICBRAINZ_ALBUMID=" + tagRel), tagRel},
		{"recording and group IDs only", "a.flac", flacOnlyComments("TITLE=Song", "MUSICBRAINZ_TRACKID="+tagRel, "MUSICBRAINZ_RELEASEGROUPID="+tagOther, "ISRC=USXXX0000001"), ""},
		{"mp3 release-group ID only", "a.mp3", id3v23([2]string{"TIT2", "Song"}, [2]string{"TXXX", "MusicBrainz Release Group Id\x00" + tagOther}), ""},
		{"not an ID", "a.flac", flacOnlyComments("TITLE=Song", "MUSICBRAINZ_ALBUMID=not-an-id"), ""},
		{"two joined", "a.m4a", tagM4A([2]string{"MusicBrainz Album Id", tagRel + ";" + tagOther}), ""},
		{"two that disagree", "a.mp3", id3v23([2]string{"TIT2", "Song"}, [2]string{"TXXX", "MusicBrainz Album Id\x00" + tagRel}, [2]string{"TXXX", "MUSICBRAINZ_ALBUMID\x00" + tagOther}), ""},
		{"no tags", "a.flac", []byte("not audio"), ""},
	} {
		path := writeTagFile(t, tc.file, tc.data)
		got := RefreshEmbeddedMetadata(Track{Path: path, Title: "Kept"})
		if got.TagReleaseID() != tc.want {
			t.Errorf("%s: release ID %q, want %q", tc.name, got.TagReleaseID(), tc.want)
		}
		if got.Title != "Kept" {
			t.Errorf("%s: the track's own fields changed: %+v", tc.name, got)
		}
	}
}

// A library scan does not read it: only the playing track carries it, and
// nothing persists it.
func TestScanDoesNotReadTheTagReleaseID(t *testing.T) {
	path := writeTagFile(t, "a.flac", flacOnlyComments("TITLE=Song", "MUSICBRAINZ_ALBUMID="+tagRel))
	if got := readTags(path); got.TagReleaseID() != "" || got.Title != "Song" {
		t.Errorf("scan: %+v, release ID %q", got, got.TagReleaseID())
	}
}

// The release-group ID a file's tags name is read the same way, apart from
// the release ID: a recording ID or ISRC is neither. Two spellings or ID3
// frames that disagree give none; within a Vorbis comment block or an MP4
// item list the parser keeps one value per key, so a repeated key is
// whichever it kept, still matched against MusicBrainz's answer.
func TestPlaybackReadsTheTagReleaseGroupID(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, tc := range []struct {
		name, file string
		data       []byte
		rel, group string
	}{
		{"flac both", "a.flac", flacOnlyComments("TITLE=Song", "MUSICBRAINZ_ALBUMID="+tagRel, "MUSICBRAINZ_RELEASEGROUPID="+tagOther), tagRel, tagOther},
		{"opus group only", "a.opus", tagOpus("TITLE=Song", "MUSICBRAINZ_RELEASEGROUPID="+tagOther), "", tagOther},
		{"mp3 TXXX", "a.mp3", id3v23([2]string{"TIT2", "Song"}, [2]string{"TXXX", "MusicBrainz Release Group Id\x00" + tagOther}), "", tagOther},
		{"m4a freeform atom", "a.m4a", tagM4A([2]string{"MusicBrainz Album Id", tagRel}, [2]string{"MusicBrainz Release Group Id", tagOther}), tagRel, tagOther},
		{"recording ID and ISRC only", "a.flac", flacOnlyComments("TITLE=Song", "MUSICBRAINZ_TRACKID="+tagRel, "ISRC=USXXX0000001"), "", ""},
		{"two ID3 frames that disagree", "a.mp3", id3v23([2]string{"TIT2", "Song"}, [2]string{"TXXX", "MusicBrainz Release Group Id\x00" + tagRel}, [2]string{"TXXX", "MUSICBRAINZ_RELEASEGROUPID\x00" + tagOther}), "", ""},
		{"two spellings that disagree", "a.flac", flacOnlyComments("TITLE=Song", "MUSICBRAINZ_RELEASEGROUPID="+tagRel, "musicbrainz release group id="+tagOther), "", ""},
		{"not an ID", "a.flac", flacOnlyComments("TITLE=Song", "MUSICBRAINZ_RELEASEGROUPID=not-an-id"), "", ""},
	} {
		path := writeTagFile(t, tc.file, tc.data)
		got := RefreshEmbeddedMetadata(Track{Path: path, Title: "Kept"})
		if got.TagReleaseID() != tc.rel || got.TagReleaseGroupID() != tc.group {
			t.Errorf("%s: release %q, group %q; want %q, %q", tc.name, got.TagReleaseID(), got.TagReleaseGroupID(), tc.rel, tc.group)
		}
	}
	if got := readTags(writeTagFile(t, "b.flac", flacOnlyComments("TITLE=Song", "MUSICBRAINZ_RELEASEGROUPID="+tagOther))); got.TagReleaseGroupID() != "" {
		t.Errorf("scan read the group ID %q", got.TagReleaseGroupID())
	}
}
