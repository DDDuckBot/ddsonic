package musicbrainz

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// VerifiedReleaseGroup is an album the resolver has confirmed for a track:
// its representative cover can stand for the track without naming an edition.
// Only this package makes one, so ReleaseGroupFrontCover is only ever asked
// for a confirmed album.
type VerifiedReleaseGroup struct{ id, title string }

func (g *VerifiedReleaseGroup) ID() string    { return g.id }
func (g *VerifiedReleaseGroup) Title() string { return g.title }

// ResolveAlbum identifies the album (MusicBrainz release group) that q's track
// is on, for representative album art. It never picks an edition, a first or
// most popular result, or an album a recording merely might be on; anything
// short of one album is a Resolution without a ReleaseGroup.
//
//   - A release ID the service confirms (and, if q also names a recording,
//     that recording lists) names its own release group.
//   - A release-group ID the service confirms names itself. Given with a
//     release ID, the release must be in it.
//   - A recording ID with q.Album names a group only when its complete
//     release list, narrowed to releases titled q.Album, lies in exactly
//     one group. Editions of one album agree; an album and a compilation
//     do not.
//   - A recording ID without q.Album names its representative album
//     (representativeAlbum): one bounded browse of its releases.
//   - Otherwise artist, title and album are all required. In a reply that
//     holds every match (a count no larger than what it returned), exactly
//     one release group with that exact title must be one the artist could
//     be on: credited exactly, credited more widely with the artist,
//     credited to names the artist line names, or any compilation. That one
//     must be credited to the artist exactly. Then a recording with that
//     exact title and artist must be listed on it.
//
// It shares Resolve's disabled sources, ID rules, folding, gate and bounds.
// Resolve itself is unchanged and never sets ReleaseGroup.
func (c *Client) ResolveAlbum(ctx context.Context, q Query) (Resolution, error) {
	res := Resolution{FetchedAt: c.now()}
	if c.disabled[strings.ToLower(strings.TrimSpace(q.Source))] {
		res.Reason = ReasonSourceDisabled
		return res, nil
	}
	relID, relOK := canonicalID(q.ReleaseID)
	recID, recOK := canonicalID(q.RecordingID)
	groupID, groupOK := canonicalID(q.ReleaseGroupID)
	if (q.ReleaseID != "" && !relOK) || (q.RecordingID != "" && !recOK) || (q.ReleaseGroupID != "" && !groupOK) {
		res.Reason = ReasonInvalidID
		return res, nil
	}
	switch {
	case relID != "":
		res, err := c.resolveRelease(ctx, res, relID, recID)
		if err != nil || res.Release == nil {
			return res, err
		}
		id, ok := canonicalID(res.Release.groupID)
		switch {
		case !ok || id == "":
			res.Reason = ReasonGroupUnknown
		case groupID != "" && id != groupID:
			// The source names a release outside the group it names.
			res.Match, res.Recording, res.Release = MatchNone, nil, nil
			res.Reason = ReasonUnassociated
		default:
			res.ReleaseGroup = &VerifiedReleaseGroup{id: id, title: res.Release.groupTitle}
			res.definitive = true
		}
		return res, nil
	case groupID != "":
		var g mbReleaseGroup
		reason, err := c.lookup(ctx, "release-group", groupID, "", &g)
		if err != nil || reason != ReasonNone {
			res.Reason = reason
			return res, err
		}
		res.Match = MatchReleaseGroup
		res.ReleaseGroup = &VerifiedReleaseGroup{id: groupID, title: g.Title}
		res.definitive = true
		return res, nil
	case recID != "" && strings.TrimSpace(q.Album) == "":
		return c.representativeAlbum(ctx, res, recID)
	case recID != "":
		var r mbRecording
		reason, err := c.lookup(ctx, "recording", recID, "artist-credits releases release-groups", &r)
		if err != nil || reason != ReasonNone {
			res.Reason = reason
			return res, err
		}
		return withReleaseGroup(res, r.recording(), q.Album), nil
	}
	return c.searchAlbum(ctx, res, q)
}

// withReleaseGroup records rec and names its album: the one release group
// holding every release of rec (titled album, if album is given).
func withReleaseGroup(res Resolution, rec *Recording, album string) Resolution {
	res.Match = MatchRecording
	res.Recording = rec
	if rec.releasesIncomplete {
		res.Reason = ReasonReleaseIncomplete
		return res
	}
	want := normalize(album)
	var group *VerifiedReleaseGroup
	for _, r := range rec.Releases {
		if want != "" && normalize(r.Title) != want {
			continue
		}
		id, ok := canonicalID(r.groupID)
		switch {
		case !ok || id == "":
			res.Reason = ReasonGroupUnknown
			return res
		case group == nil:
			group = &VerifiedReleaseGroup{id: id, title: r.groupTitle}
		case group.id != id:
			res.Reason = ReasonReleaseAmbiguous
			return res
		}
	}
	if group == nil {
		res.Reason = ReasonReleaseNoMatch
		return res
	}
	res.ReleaseGroup = group
	return res
}

// searchAlbum is ResolveAlbum's text path: two searches, each through the
// gate. Only the album search is sent unless it names exactly one album.
func (c *Client) searchAlbum(ctx context.Context, res Resolution, q Query) (Resolution, error) {
	if strings.TrimSpace(q.Artist) == "" || strings.TrimSpace(q.Title) == "" || strings.TrimSpace(q.Album) == "" {
		res.Reason = ReasonMissingInput
		return res, nil
	}
	artist, title, album := normalize(q.Artist), normalize(q.Title), normalize(q.Album)

	var groups mbReleaseGroupSearch
	found, err := c.getJSON(ctx, endpoint(c.base, url.Values{
		"query": {`releasegroup:"` + luceneQuote(q.Album) + `" AND artist:"` + luceneQuote(q.Artist) + `"`},
		"limit": {strconv.Itoa(searchLimit)}, "fmt": {"json"},
	}, "release-group"), &groups)
	if err != nil {
		return res, err
	}
	if !found {
		res.Reason = ReasonNoMatch
		return res, nil
	}
	// Uniqueness is decided over every same-title group the artist could be
	// on, not only those credited to the artist exactly: a credit naming the
	// artist with others (composer and performers, artist & guest), a credit
	// the artist line names, any compilation, and a group with a malformed
	// ID all compete. Groups told apart only by disambiguation compete too,
	// since the title and credit are all the station gives.
	var plausible []mbReleaseGroup
	seen := map[string]bool{}
	for _, g := range groups.ReleaseGroups {
		if normalize(g.Title) != album || !(sharesArtist(g.ArtistCredit, artist) || mayCollect(g)) {
			continue
		}
		if id, ok := canonicalID(g.ID); ok && id != "" {
			if seen[id] {
				continue
			}
			seen[id] = true
		}
		plausible = append(plausible, g)
	}
	res.Candidates = len(plausible)
	switch {
	case groups.Count == nil || *groups.Count > len(groups.ReleaseGroups):
		// An exact match may be among the groups the reply left out.
		res.Reason = ReasonSearchIncomplete
		return res, nil
	case len(plausible) == 0:
		res.Reason = ReasonNoMatch
		return res, nil
	case len(plausible) > 1:
		res.Reason = ReasonAmbiguous
		return res, nil
	case !creditMatches(plausible[0].ArtistCredit, artist):
		// The only group with the title is credited more widely, or is
		// another artist's compilation: not this artist's album as named.
		res.Reason = ReasonNoMatch
		return res, nil
	}
	id, ok := canonicalID(plausible[0].ID)
	if !ok || id == "" {
		res.Reason = ReasonGroupUnknown
		return res, nil
	}
	group := &VerifiedReleaseGroup{id: id, title: plausible[0].Title}

	var recs mbRecordingSearch
	found, err = c.getJSON(ctx, endpoint(c.base, url.Values{
		"query": {`recording:"` + luceneQuote(q.Title) + `" AND artist:"` + luceneQuote(q.Artist) + `" AND rgid:` + group.id},
		"limit": {strconv.Itoa(searchLimit)}, "fmt": {"json"},
	}, "recording"), &recs)
	if err != nil {
		return res, err
	}
	if found {
		for i := range recs.Recordings {
			r := &recs.Recordings[i]
			if normalize(r.Title) == title && creditMatches(r.ArtistCredit, artist) && listsGroup(r, group.id) {
				res.Match = MatchReleaseGroup
				res.ReleaseGroup = group
				return res, nil
			}
		}
	}
	res.Reason = ReasonNotOnAlbum
	return res, nil
}

// variousArtistsID is MusicBrainz's special-purpose "Various Artists" artist.
const variousArtistsID = "89ad4ac3-39f7-470e-963a-56509c546377"

// sharesArtist reports whether credits could include artist (normalized):
// the credit matches it exactly, one credited name is it, the artist line
// names one of the credited names, or the whole credit names the artist. It
// errs towards yes, since a yes only makes a group compete.
func sharesArtist(credits []mbArtistCredit, artist string) bool {
	if creditMatches(credits, artist) || containsPhrase(normalize(creditString(credits)), artist) {
		return true
	}
	for _, ac := range credits {
		names := []string{ac.Name, ac.Artist.Name, ac.Artist.SortName}
		for _, al := range ac.Artist.Aliases {
			names = append(names, al.Name, al.SortName)
		}
		for _, n := range names {
			if n := normalize(n); n != "" && (n == artist || containsPhrase(artist, n)) {
				return true
			}
		}
	}
	return false
}

// mayCollect reports whether g is a compilation, or credited to Various
// Artists, so it may hold any artist's track under the same title.
func mayCollect(g mbReleaseGroup) bool {
	for _, t := range g.SecondaryTypes {
		if strings.EqualFold(t, "Compilation") {
			return true
		}
	}
	for _, ac := range g.ArtistCredit {
		if strings.EqualFold(ac.Artist.ID, variousArtistsID) || normalize(ac.Artist.Name) == "various artists" {
			return true
		}
	}
	return false
}

// containsPhrase reports whether needle occurs in hay as whole words: each
// end is the end of hay or a character that is not a letter or digit.
func containsPhrase(hay, needle string) bool {
	if needle == "" {
		return false
	}
	for i := 0; ; {
		j := strings.Index(hay[i:], needle)
		if j < 0 {
			return false
		}
		start, end := i+j, i+j+len(needle)
		before, _ := utf8.DecodeLastRuneInString(hay[:start])
		after, _ := utf8.DecodeRuneInString(hay[end:])
		if (start == 0 || !isWordRune(before)) && (end == len(hay) || !isWordRune(after)) {
			return true
		}
		_, size := utf8.DecodeRuneInString(hay[start:])
		i = start + size
	}
}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// listsGroup reports whether one of r's listed releases is in group id.
func listsGroup(r *mbRecording, id string) bool {
	for _, rel := range r.Releases {
		if got, ok := canonicalID(rel.ReleaseGroup.ID); ok && got == id {
			return true
		}
	}
	return false
}

// AlbumResolver returns a Resolver that answers with ResolveAlbum, so a
// Session can follow album lookups with its identity, admission and cache.
// Give it its own Session: a Session's cache is keyed by Query alone.
func (c *Client) AlbumResolver() Resolver { return albumResolver{c} }

type albumResolver struct{ c *Client }

func (a albumResolver) Resolve(ctx context.Context, q Query) (Resolution, error) {
	return a.c.ResolveAlbum(ctx, q)
}
