package musicbrainz

import (
	"context"
	"errors"
	"net"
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
//   - exactly one original studio album (primary type Album, no secondary
//     type) is the album, whether it is the only group (editions of one
//     album) or every other group is an appearance: a compilation
//     (secondary type Compilation, or Various Artists), a single or an EP;
//   - a sole group of any other type (a single, EP, compilation, live,
//     remix or untyped group) is no album: uniqueness promotes nothing
//     (ReasonNoStudioAlbum);
//   - anything else (two studio albums, a live, soundtrack or remix album
//     beside one, a group of unknown type, only appearances) is ambiguous.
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
	if len(groups) == 1 && !isStudioAlbum(groups[0]) {
		res.Reason = ReasonNoStudioAlbum
		return res, nil
	}
	var album *mbReleaseGroup
	for i := range groups {
		g := &groups[i]
		switch {
		case isStudioAlbum(*g) && album == nil:
			album = g
		case isAppearance(*g):
		default:
			res.Reason = ReasonReleaseAmbiguous
			return res, nil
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

// isStudioAlbum reports whether g is an original studio album: primary
// type Album with no secondary type, not credited to Various Artists.
func isStudioAlbum(g mbReleaseGroup) bool {
	return strings.EqualFold(g.PrimaryType, "Album") && len(g.SecondaryTypes) == 0 && !mayCollect(g)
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

// FailureCategory names a lookup or cover failure in fixed words, for a
// log line that must carry neither the request's address nor the song,
// album or IDs in it: "cancelled", "timeout", "service throttled or
// unavailable", "service error", "response too large", "invalid reply",
// "redirect refused", "network failure", or "lookup failure".
func FailureCategory(err error) string {
	var status statusError
	var netErr net.Error
	switch {
	case err == nil:
		return ""
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
		return "timeout"
	case errors.Is(err, ErrRateLimited):
		return "service throttled or unavailable"
	case errors.As(err, &status):
		return "service error"
	case errors.Is(err, ErrResponseTooLarge):
		return "response too large"
	case errors.Is(err, ErrRedirectRefused):
		return "redirect refused"
	case errors.Is(err, errInvalidReply):
		return "invalid reply"
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		return "network failure"
	}
	return "lookup failure"
}
