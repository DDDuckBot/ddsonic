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
// nowhere. So are the album's MusicBrainz release and release-group IDs, in
// the comments MusicBrainz Picard writes (MUSICBRAINZ_ALBUMID,
// MUSICBRAINZ_RELEASEGROUPID; Pretty Good Duck). Nothing else is taken: a
// recording ID (MUSICBRAINZ_TRACKID) or ISRC names no album, and embedded
// pictures (METADATA_BLOCK_PICTURE) are not read.

// maxReportedAlbum bounds an album name, in bytes.
const maxReportedAlbum = 512

// vorbisCommentAlbumReport is the report of one logical stream's comments: the
// displayed title, vorbisCommentTitle's, and its album. The album is the one
// ALBUM value, trimmed; none when the stream has no ALBUM, two different
// ones, or one that is blank, too long, not UTF-8 or holds a control
// character.
func vorbisCommentAlbumReport(comments []string) streamReport {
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

// vorbisCommentReport is the comments' report with its album identity.
func vorbisCommentReport(comments []string) streamReport {
	r := vorbisCommentAlbumReport(comments)
	r.AlbumID = AlbumID{
		Release:      vorbisCommentMBID(comments, "MUSICBRAINZ_ALBUMID"),
		ReleaseGroup: vorbisCommentMBID(comments, "MUSICBRAINZ_RELEASEGROUPID"),
	}
	return r
}

// vorbisCommentMBID is the one MusicBrainz ID the comments give field,
// lowercase, or "": none, two different ones, or a value that is not one.
func vorbisCommentMBID(comments []string, field string) string {
	var id string
	for _, c := range comments {
		k, v, ok := strings.Cut(c, "=")
		if !ok || !strings.EqualFold(k, field) {
			continue
		}
		v = strings.ToLower(strings.TrimSpace(v))
		if !isMBID(v) || (id != "" && v != id) {
			return ""
		}
		id = v
	}
	return id
}

// isMBID reports whether s is a lowercase MusicBrainz ID (a UUID).
func isMBID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
				return false
			}
		}
	}
	return true
}

func isControl(c rune) bool { return c < 0x20 || c == 0x7f || (c >= 0x80 && c < 0xa0) }
