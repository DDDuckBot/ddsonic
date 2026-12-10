package musicbrainz

import (
	"context"
	"net/url"
	"strconv"
	"strings"
)

// browseLimit is the one page of a recording's releases representativeAlbum
// asks for: MusicBrainz's largest browse page. A recording with more
// releases is not resolved; nothing pages on.
const browseLimit = 100

// representativeAlbum names the representative album of recording recID
// under the owner-approved convention (#38): the album whose art stands for
// the recording, not a claim about the edition a station plays. One browse
// of the recording's releases, with their release groups, is sent; the
// reply must hold every release (its count no larger than what it
// returned). Then:
//
//   - one release group (editions of one album) is that album;
//   - otherwise exactly one original studio album (primary type Album, no
//     secondary type) is, when every other group is an appearance: a
//     compilation (secondary type Compilation), a single or an EP;
//   - anything else (two studio albums, a live, soundtrack or remix album,
//     a group of unknown type, only appearances) is ambiguous.
//
// It never picks the first, most popular or most relevant release.
func (c *Client) representativeAlbum(ctx context.Context, res Resolution, recID string) (Resolution, error) {
	var page mbReleaseBrowse
	found, err := c.getJSON(ctx, endpoint(c.base, url.Values{
		"recording": {recID}, "inc": {"release-groups"},
		"limit": {strconv.Itoa(browseLimit)}, "fmt": {"json"},
	}, "release"), &page)
	if err != nil {
		return res, err
	}
	switch {
	case !found:
		res.Reason = ReasonNotFound
		return res, nil
	case page.Count == nil || *page.Count > len(page.Releases):
		res.Reason = ReasonReleaseIncomplete
		return res, nil
	case len(page.Releases) == 0:
		res.Reason = ReasonReleaseNoMatch
		return res, nil
	}
	var groups []mbReleaseGroup
	seen := map[string]bool{}
	for _, rel := range page.Releases {
		id, ok := canonicalID(rel.ReleaseGroup.ID)
		if !ok || id == "" {
			res.Reason = ReasonGroupUnknown
			return res, nil
		}
		if !seen[id] {
			seen[id] = true
			g := rel.ReleaseGroup
			g.ID = id
			groups = append(groups, g)
		}
	}
	var album *mbReleaseGroup
	if len(groups) == 1 {
		album = &groups[0]
	} else {
		for i := range groups {
			g := &groups[i]
			switch {
			case isAppearance(*g):
			case strings.EqualFold(g.PrimaryType, "Album") && len(g.SecondaryTypes) == 0 && album == nil:
				album = g
			default:
				res.Reason = ReasonReleaseAmbiguous
				return res, nil
			}
		}
	}
	if album == nil {
		res.Reason = ReasonReleaseAmbiguous
		return res, nil
	}
	res.Match = MatchReleaseGroup
	res.ReleaseGroup = &VerifiedReleaseGroup{id: album.ID, title: album.Title}
	return res, nil
}

// isAppearance reports whether g is where a recording appears besides its
// album: a compilation, or a single or EP with no other secondary type.
func isAppearance(g mbReleaseGroup) bool {
	if mayCollect(g) {
		return true
	}
	p := strings.ToLower(g.PrimaryType)
	return (p == "single" || p == "ep") && len(g.SecondaryTypes) == 0
}
