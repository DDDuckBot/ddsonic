package playlist

// ddsonic: the MusicBrainz release ID in a local file's own tags (Final
// Feathers, #41), as MusicBrainz Picard and other taggers write it: a
// Vorbis comment MUSICBRAINZ_ALBUMID (FLAC, Ogg Vorbis, Ogg Opus), an ID3v2
// TXXX frame "MusicBrainz Album Id" (MP3, AIFF, DSF), or an MP4 freeform
// atom "MusicBrainz Album Id" (M4A). It is read with the rest of the
// embedded metadata the parser already reads at playback, kept on the
// playing Track only, and used on this machine only: Track Info's lookup
// takes it as a release only when the recording MusicBrainz identified by
// artist and title lists it. Recording IDs, ISRCs and release-group IDs
// are not read: none of them alone names the edition whose cover to show.

import (
	"regexp"
	"strings"

	"github.com/dhowden/tag"
)

var tagMBID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// tagReleaseID is the one MusicBrainz release ID raw names, matched without
// regard to case, canonical lowercase; "" when it names none, names
// different ones, or a value (several joined, say) that is not one ID.
func tagReleaseID(raw map[string]any) string {
	id := ""
	for k, v := range raw {
		var key, val string
		switch v := v.(type) {
		case *tag.Comm: // ID3v2: TXXX, TXXX_0, …; TXX in v2.2
			if !strings.HasPrefix(k, "TXX") {
				continue
			}
			key, val = v.Description, v.Text
		case string: // Vorbis comments, MP4 freeform atoms
			key, val = k, v
		default:
			continue
		}
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "musicbrainz_albumid", "musicbrainz album id":
		default:
			continue
		}
		val = strings.ToLower(strings.Trim(val, "\x00 \t"))
		if !tagMBID.MatchString(val) || (id != "" && id != val) {
			return ""
		}
		id = val
	}
	return id
}
