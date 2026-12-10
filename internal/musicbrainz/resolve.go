package musicbrainz

import (
	"context"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Query is what a track's source says about it. Resolve reads it and never
// changes it: source tags stay as they are, and anything MusicBrainz says comes
// back separately in a Resolution.
type Query struct {
	Source      string // where the track came from, e.g. "local", "spotify"
	Artist      string
	Title       string
	Album       string
	RecordingID string // MusicBrainz recording ID from the source, if any
	ReleaseID   string // MusicBrainz release ID from the source, if any
	// ReleaseGroupID is a MusicBrainz release-group ID from the source, if
	// any. Only ResolveAlbum reads it; Resolve ignores it.
	ReleaseGroupID string
}

// Match is how far a Resolution got.
type Match int

const (
	MatchNone      Match = iota // nothing identified
	MatchRecording              // the recording is known; which release is not
	MatchRelease                // the release is verified (and the recording, if Recording is set)
	// MatchReleaseGroup: only ResolveAlbum's text path gives it. The album
	// (ReleaseGroup) is verified; no single recording or release is.
	MatchReleaseGroup
)

func (m Match) String() string {
	switch m {
	case MatchRecording:
		return "recording"
	case MatchRelease:
		return "release"
	case MatchReleaseGroup:
		return "release-group"
	}
	return "none"
}

// Reason says why a Resolution stopped short of a verified release.
type Reason string

const (
	ReasonNone              Reason = ""
	ReasonSourceDisabled    Reason = "source-disabled"    // the Query's Source may not be sent
	ReasonMissingInput      Reason = "missing-input"      // no IDs and no artist and title
	ReasonInvalidID         Reason = "invalid-id"         // a source ID is not a MusicBrainz ID
	ReasonNotFound          Reason = "not-found"          // a source ID names nothing
	ReasonStale             Reason = "stale-id"           // a source ID now answers as another entity (merged)
	ReasonNoMatch           Reason = "no-match"           // no candidate matches artist and title exactly
	ReasonAmbiguous         Reason = "ambiguous"          // several recordings match
	ReasonVersionConflict   Reason = "version-conflict"   // the only match is a live/remaster/etc. version the source does not name
	ReasonReleaseUnknown    Reason = "release-unknown"    // recording known, no album to pick its release by
	ReasonReleaseAmbiguous  Reason = "release-ambiguous"  // several releases of the recording match the album
	ReasonReleaseNoMatch    Reason = "release-no-match"   // no release of the recording matches the album
	ReasonUnassociated      Reason = "unassociated"       // the source's recording is not confirmed on the source's release
	ReasonReleaseIncomplete Reason = "release-incomplete" // the recording's release list may be truncated, so no album match is unique

	// ResolveAlbum only.
	ReasonSearchIncomplete Reason = "search-incomplete" // the album search reply may leave out another exact match
	ReasonNotOnAlbum       Reason = "not-on-album"      // the album is known, but the track is not confirmed on it
	ReasonGroupUnknown     Reason = "group-unknown"     // a release the evidence names has no release group in the reply
	ReasonNoStudioAlbum    Reason = "no-studio-album"   // the recording's only group is no original studio album (a single, EP, compilation, live…)
)

// Recording is a MusicBrainz recording as the service described it.
type Recording struct {
	ID             string
	Title          string
	Disambiguation string
	ArtistCredit   string
	Releases       []ReleaseRef

	// releasesIncomplete is set when Releases may not be the whole list:
	// the reply reached MusicBrainz's linked-entity limit without a count
	// confirming it, or its count says more exist.
	releasesIncomplete bool
}

// ReleaseRef is one release a recording appears on.
type ReleaseRef struct {
	ID             string
	Title          string
	Status         string
	PrimaryType    string
	SecondaryTypes []string // e.g. "Compilation", "Live"

	groupID, groupTitle string // its release group, as the reply named it
}

// VerifiedRelease is a release the resolver has confirmed: the source named
// its ID and the service answered for it (and, if the source also named a
// recording, that recording lists it), or the source's album picked it out of
// the recording's complete release list uniquely. Only this package makes one, so cover
// art is only ever fetched for a confirmed release.
type VerifiedRelease struct{ id, title, groupID, groupTitle string }

func (r *VerifiedRelease) ID() string    { return r.id }
func (r *VerifiedRelease) Title() string { return r.title }

// Resolution is what Resolve learned. It is a value to cache or show; how
// long it stays fresh is the caller's decision (FetchedAt records when).
type Resolution struct {
	Match     Match
	Reason    Reason
	Recording *Recording
	Release   *VerifiedRelease
	// ReleaseGroup is the album whose representative art may stand for the
	// track. Only ResolveAlbum sets it; Resolve never does.
	ReleaseGroup *VerifiedReleaseGroup
	Candidates   int // exact-matching recordings (Resolve) or release groups (ResolveAlbum) found by a search
	FetchedAt    time.Time

	// definitive: ReleaseGroup came from a source's release or
	// release-group ID the service confirmed, not from text.
	definitive bool
	// rep is what Resolve's artist/title search found for a representative
	// album (RepresentativeRecording); zero on every other path.
	rep repEvidence
}

// repEvidence is the one recording a search names for a representative
// album, or why there is none.
type repEvidence struct {
	id     string
	reason Reason
	set    bool
}

// Definitive reports whether ReleaseGroup is the album a source's own
// release or release-group ID names, confirmed by the service: definitive
// album identity, as opposed to an album matched from text or a recording.
func (r Resolution) Definitive() bool { return r.definitive && r.ReleaseGroup != nil }

// RepresentativeRecording is the recording Resolve's artist/title search
// identified for a representative album, with ReasonNone, or "" and why
// not: ReasonNoMatch (none matches exactly), ReasonVersionConflict (only
// versions the title does not name), ReasonAmbiguous (several plain
// recordings), ReasonSearchIncomplete (the reply may leave a match out).
// A Resolution from any other path gives ReasonMissingInput.
//
// A recording is a candidate when its title and artist credit match
// exactly and its disambiguation names no version (live, remix, demo…) the
// title does not. It identifies a recording, never an album: the caller
// asks ResolveAlbum for its representative album.
func (r Resolution) RepresentativeRecording() (string, Reason) {
	if !r.rep.set {
		return "", ReasonMissingInput
	}
	return r.rep.id, r.rep.reason
}

// ListedRelease is the release id names, verified, when the recording r
// identified lists it among its releases, or nil. It is how a source's own
// release ID (a Local file's tag, Final Feathers #41) counts: matched on
// the caller's machine against what the service answered for the artist
// and title, never sent. Only a listed release counts; a list that may be
// truncated confirms nothing it leaves out (onRelease).
func (r Resolution) ListedRelease(id string) *VerifiedRelease {
	id, ok := canonicalID(id)
	if !ok || id == "" || r.Recording == nil {
		return nil
	}
	for _, rel := range r.Recording.Releases {
		if got, _ := canonicalID(rel.ID); got == id {
			return &VerifiedRelease{id: id, title: rel.Title, groupID: rel.groupID, groupTitle: rel.groupTitle}
		}
	}
	return nil
}

// ListedReleaseGroup is the album id names, confirmed, when the recording
// r identified lists a release in it, or nil: a source's own release-group
// ID (a Local file's tag, Final Feathers #41), matched on the caller's
// machine against the release groups the service named in its reply,
// never sent. As with ListedRelease, only a listed group counts.
func (r Resolution) ListedReleaseGroup(id string) *VerifiedReleaseGroup {
	id, ok := canonicalID(id)
	if !ok || id == "" || r.Recording == nil {
		return nil
	}
	for _, rel := range r.Recording.Releases {
		if got, ok := canonicalID(rel.groupID); ok && got == id {
			return &VerifiedReleaseGroup{id: id, title: rel.groupTitle}
		}
	}
	return nil
}

// Group is the album r is in, as the service's reply named it, or nil when
// it named none that is one ID: the album a verified release stands in,
// confirmed with it, so nothing is asked to know it (Final Feathers #41).
func (r *VerifiedRelease) Group() *VerifiedReleaseGroup {
	if r == nil {
		return nil
	}
	id, ok := canonicalID(r.groupID)
	if !ok || id == "" {
		return nil
	}
	return &VerifiedReleaseGroup{id: id, title: r.groupTitle}
}

// Resolve identifies q's recording and, where it can be confirmed, release.
// Network and service failures are errors; a track that does not resolve is
// a Resolution with Match == MatchNone.
//
// Source IDs come first and are trusted as the source's own claim once the
// service confirms them; a bad source ID ends resolution rather than falling
// back to a text search, so a wrong tag is reported, not papered over. Only a
// query with no IDs is searched by artist and title.
func (c *Client) Resolve(ctx context.Context, q Query) (Resolution, error) {
	res := Resolution{FetchedAt: c.now()}
	if c.disabled[strings.ToLower(strings.TrimSpace(q.Source))] {
		res.Reason = ReasonSourceDisabled
		return res, nil
	}
	relID, relOK := canonicalID(q.ReleaseID)
	recID, recOK := canonicalID(q.RecordingID)
	if (q.ReleaseID != "" && !relOK) || (q.RecordingID != "" && !recOK) {
		res.Reason = ReasonInvalidID
		return res, nil
	}
	switch {
	case relID != "":
		return c.resolveRelease(ctx, res, relID, recID)
	case recID != "":
		return c.resolveRecording(ctx, res, recID, q.Album)
	}
	return c.search(ctx, res, q)
}

func (c *Client) resolveRelease(ctx context.Context, res Resolution, relID, recID string) (Resolution, error) {
	var rel mbRelease
	reason, err := c.lookup(ctx, "release", relID, "artist-credits release-groups", &rel)
	if err != nil || reason != ReasonNone {
		res.Reason = reason
		return res, err
	}
	var rec *Recording
	if recID != "" {
		var r mbRecording
		reason, err := c.lookup(ctx, "recording", recID, "artist-credits releases release-groups", &r)
		if err != nil || reason != ReasonNone {
			res.Reason = reason
			return res, err
		}
		rec = r.recording()
		if !onRelease(rec, rel.ID) {
			res.Reason = ReasonUnassociated
			return res, nil
		}
	}
	res.Match = MatchRelease
	res.Recording = rec
	res.Release = &VerifiedRelease{id: rel.ID, title: rel.Title, groupID: rel.ReleaseGroup.ID, groupTitle: rel.ReleaseGroup.Title}
	return res, nil
}

// onRelease reports whether rec's own release list names relID. Only a
// listed release counts: a list that may be truncated confirms nothing it
// leaves out.
func onRelease(rec *Recording, relID string) bool {
	for _, r := range rec.Releases {
		if r.ID == relID {
			return true
		}
	}
	return false
}

func (c *Client) resolveRecording(ctx context.Context, res Resolution, recID, album string) (Resolution, error) {
	var r mbRecording
	reason, err := c.lookup(ctx, "recording", recID, "artist-credits releases release-groups", &r)
	if err != nil || reason != ReasonNone {
		res.Reason = reason
		return res, err
	}
	return withRelease(res, r.recording(), album), nil
}

// lookup fetches one entity by ID. A 404 is ReasonNotFound; a reply for a
// different ID (MusicBrainz answers a merged ID with the surviving entity) is
// ReasonStale, since the source's ID no longer names what it named.
func (c *Client) lookup(ctx context.Context, entity, id, inc string, v interface{ entityID() string }) (Reason, error) {
	params := url.Values{"fmt": {"json"}}
	if inc != "" {
		params.Set("inc", inc)
	}
	found, err := c.getJSON(ctx, endpoint(c.base, params, entity, id), v)
	switch {
	case err != nil:
		return ReasonNone, err
	case !found:
		return ReasonNotFound, nil
	case v.entityID() != id:
		return ReasonStale, nil
	}
	return ReasonNone, nil
}

// withRelease records rec and verifies its release by the source's album:
// exactly one of rec's releases must carry that title. A release list that
// may be truncated cannot show the title is unique, so it verifies nothing.
func withRelease(res Resolution, rec *Recording, album string) Resolution {
	res.Match = MatchRecording
	res.Recording = rec
	if strings.TrimSpace(album) == "" {
		res.Reason = ReasonReleaseUnknown
		return res
	}
	if rec.releasesIncomplete {
		res.Reason = ReasonReleaseIncomplete
		return res
	}
	want := normalize(album)
	var hit *ReleaseRef
	n := 0
	seen := map[string]bool{}
	for i := range rec.Releases {
		r := &rec.Releases[i]
		if normalize(r.Title) != want || seen[r.ID] {
			continue
		}
		seen[r.ID] = true
		hit = r
		n++
	}
	switch n {
	case 0:
		res.Reason = ReasonReleaseNoMatch
	case 1:
		res.Match = MatchRelease
		res.Release = &VerifiedRelease{id: hit.ID, title: hit.Title, groupID: hit.groupID, groupTitle: hit.groupTitle}
	default:
		res.Reason = ReasonReleaseAmbiguous
	}
	return res
}

var mbidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// canonicalID returns s as a lowercase MusicBrainz ID; ok is false for a
// non-empty s that is not one. An empty s is ("", true).
func canonicalID(s string) (string, bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return "", true
	}
	return s, mbidPattern.MatchString(s)
}

// searchLimit bounds how many candidates one search asks for.
const searchLimit = 25

// search finds q's recording by artist and title. A candidate counts only if
// its title and an artist name match exactly after normalize. One candidate
// resolves; several, or a lone live/remaster/etc. version the source title
// does not name, resolve only if the source's album picks out exactly one and
// every other candidate's release list is complete enough to rule it out.
func (c *Client) search(ctx context.Context, res Resolution, q Query) (Resolution, error) {
	if strings.TrimSpace(q.Artist) == "" || strings.TrimSpace(q.Title) == "" {
		res.Reason = ReasonMissingInput
		return res, nil
	}
	query := `recording:"` + luceneQuote(q.Title) + `" AND artist:"` + luceneQuote(q.Artist) + `"`
	var reply mbRecordingSearch
	found, err := c.getJSON(ctx, endpoint(c.base, url.Values{
		"query": {query}, "limit": {strconv.Itoa(searchLimit)}, "fmt": {"json"},
	}, "recording"), &reply)
	if err != nil {
		return res, err
	}
	if !found {
		res.Reason = ReasonNoMatch
		res.rep = repEvidence{reason: ReasonNoMatch, set: true}
		return res, nil
	}

	title, artist := normalize(q.Title), normalize(q.Artist)
	exact := exactRecordings(&reply, title, artist)
	res.Candidates = len(exact)
	res.rep = representativeOf(&reply, exact, title)
	switch {
	case len(exact) == 0:
		res.Reason = ReasonNoMatch
		return res, nil
	case len(exact) == 1 && !unnamedVersion(exact[0].Disambiguation, title):
		return withRelease(res, exact[0].recording(), q.Album), nil
	}
	if album := normalize(q.Album); album != "" {
		// A candidate is ruled off the album only by a complete release
		// list; one that may be truncated could still be on it, so the
		// album cannot pick between them.
		var onAlbum []*Recording
		ruledOut := true // every candidate off onAlbum has a complete list
		for _, r := range exact {
			rec := r.recording()
			if listsAlbum(rec, album) {
				onAlbum = append(onAlbum, rec)
			} else if rec.releasesIncomplete {
				ruledOut = false
			}
		}
		if len(onAlbum) == 1 && ruledOut {
			return withRelease(res, onAlbum[0], q.Album), nil
		}
	}
	if len(exact) == 1 {
		res.Reason = ReasonVersionConflict
	} else {
		res.Reason = ReasonAmbiguous
	}
	return res, nil
}

// exactRecordings are reply's recordings whose title and an artist name
// match title and artist (normalized) exactly, each once.
func exactRecordings(reply *mbRecordingSearch, title, artist string) []*mbRecording {
	var exact []*mbRecording
	seen := map[string]bool{}
	for i := range reply.Recordings {
		r := &reply.Recordings[i]
		if seen[r.ID] || normalize(r.Title) != title || !creditMatches(r.ArtistCredit, artist) {
			continue
		}
		if _, ok := canonicalID(r.ID); !ok || r.ID == "" {
			continue
		}
		seen[r.ID] = true
		exact = append(exact, r)
	}
	return exact
}

// representativeOf is the representative-album evidence of a search reply
// whose exact matches are exact: the one that names no version title does
// not, when the reply holds every match.
func representativeOf(reply *mbRecordingSearch, exact []*mbRecording, title string) repEvidence {
	ev := repEvidence{set: true}
	var plain []*mbRecording
	for _, r := range exact {
		if !unnamedVersion(r.Disambiguation, title) {
			plain = append(plain, r)
		}
	}
	switch {
	case reply.Count == nil || *reply.Count > len(reply.Recordings):
		// Another exact match, plain or not, may be among those left out.
		ev.reason = ReasonSearchIncomplete
	case len(plain) == 1:
		ev.id = plain[0].ID
	case len(plain) > 1:
		ev.reason = ReasonAmbiguous
	case len(exact) > 0:
		ev.reason = ReasonVersionConflict
	default:
		ev.reason = ReasonNoMatch
	}
	return ev
}

// listsAlbum reports whether one of rec's listed releases is titled album
// (already normalized).
func listsAlbum(rec *Recording, album string) bool {
	for _, rel := range rec.Releases {
		if normalize(rel.Title) == album {
			return true
		}
	}
	return false
}

// luceneQuote escapes s for use inside a quoted Lucene phrase.
func luceneQuote(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s)
}
