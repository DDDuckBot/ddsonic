package player

import (
	"strings"
	"unicode/utf8"
)

// ddsonic: the album a chained Ogg Vorbis station names for its current song
// (Cover Duck, #38). ALBUM is a field the Vorbis comment specification
// documents, read from the same comment header as TITLE and ARTIST, so it
// belongs to the same logical stream, the same song, as the title. It is
// carried beside the title for a later, separate identification and shown
// nowhere. Nothing else is taken: a field's identifiers (MusicBrainz IDs,
// ISRC) and embedded pictures (METADATA_BLOCK_PICTURE) are not read.

// maxReportedAlbum bounds an album name, in bytes.
const maxReportedAlbum = 512

// vorbisCommentReport is the report of one logical stream's comments: the
// displayed title, vorbisCommentTitle's, and its album. The album is the one
// ALBUM value, trimmed; none when the stream has no ALBUM, two different
// ones, or one that is blank, too long, not UTF-8 or holds a control
// character.
func vorbisCommentReport(comments []string) streamReport {
	r := streamReport{Title: vorbisCommentTitle(comments), from: reportOgg}
	var album string
	seen := false
	for _, c := range comments {
		k, v, ok := strings.Cut(c, "=")
		if !ok || !strings.EqualFold(k, "ALBUM") {
			continue
		}
		v = strings.TrimSpace(v)
		if seen && v != album {
			return r // two albums: neither
		}
		album, seen = v, true
	}
	if album == "" || len(album) > maxReportedAlbum || !utf8.ValidString(album) || strings.ContainsFunc(album, isControl) {
		return r
	}
	r.Album = album
	return r
}

func isControl(c rune) bool { return c < 0x20 || c == 0x7f || (c >= 0x80 && c < 0xa0) }
