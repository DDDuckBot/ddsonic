package playlist

// ddsonic: the MusicBrainz release and release-group IDs in a local file's
// own tags (Final Feathers, #41), as MusicBrainz Picard and other taggers
// write them: Vorbis comments MUSICBRAINZ_ALBUMID and
// MUSICBRAINZ_RELEASEGROUPID (FLAC, Ogg Vorbis, Ogg Opus), ID3v2 TXXX
// frames "MusicBrainz Album Id" and "MusicBrainz Release Group Id" (MP3,
// AIFF, DSF), or MP4 freeform atoms of those names (M4A). They are read
// with the rest of the embedded metadata the parser already reads at
// playback, kept on the playing Track only, and used on this machine only:
// Track Info's lookup takes the release as verified, or the group as
// confirmed, only when the recording MusicBrainz identified by artist and
// title lists it (or a release in it). Recording IDs and ISRCs are not
// read: neither alone names an album.
//
// The parser keeps each Vorbis comment and MP4 freeform name once (Vorbis
// names folded to lower case), the last value read; ID3 frames it keeps
// apart. So two values that disagree count as none when they are two ID3
// frames or two spellings of the name, and a name repeated exactly is the
// value the parser kept.

import (
	"regexp"
	"slices"
	"strings"

	"github.com/dhowden/tag"
)

var tagMBID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// tagReleaseID is the one MusicBrainz release ID raw names.
func tagReleaseID(raw map[string]any) string {
	return tagMBIDNamed(raw, "musicbrainz_albumid", "musicbrainz album id")
}

// tagReleaseGroupID is the one MusicBrainz release-group ID raw names.
func tagReleaseGroupID(raw map[string]any) string {
	return tagMBIDNamed(raw, "musicbrainz_releasegroupid", "musicbrainz release group id")
}

// tagMBIDNamed is the one MusicBrainz ID raw names under names (lower
// case), matched without regard to case, canonical lowercase; "" when it
// names none, names different ones, or a value (several joined, say) that
// is not one ID.
func tagMBIDNamed(raw map[string]any, names ...string) string {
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
		if !slices.Contains(names, strings.ToLower(strings.TrimSpace(key))) {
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
