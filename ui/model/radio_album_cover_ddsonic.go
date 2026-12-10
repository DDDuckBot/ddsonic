package model

// ddsonic: a live station's album cover in Track Info (Cover Duck, #38;
// Pretty Good Duck). The song the station playing now names is resolved,
// through the album Session (musicbrainz.Client.ResolveAlbum), to one
// MusicBrainz release group, whose representative Cover Art Archive front
// is a Track Info artwork candidate. Two stages, in the owner's priority
// (radio_artwork_ddsonic.go):
//
//   - definitive: the release or release-group ID the station's report
//     named (chained Ogg MusicBrainz comments), confirmed by the service.
//     Its cover comes before the broadcaster's artwork, so it is asked for
//     even while that shows.
//   - matched: the album the station named with "Artist - Title" (a
//     chained Ogg ALBUM comment), or else the representative album of the
//     one recording Track Info's lookup identified for that artist and
//     title (metadata_lookup_ddsonic.go), so no search is sent twice. Its
//     cover comes after the broadcaster's artwork, so it is asked for only
//     while nothing better shows.
//
// A definitive identity not confirmed, or confirmed with no front, gives
// way to the matched stage; anything short of one confident album, a group
// without a front, or an image the transport refuses shows the next
// candidate: the station's artwork or none.
//
// Nothing is sent unless metadata_enrichment and artwork are both on, the
// terminal draws images, and Track Info is open showing that station,
// playing now. The queries carry only the station's IDs, artist, title and
// album, or the identified recording's ID.
//
// Identity, admission and memory are the Session's: an answer is shown
// only for the request still followed (station, start, pipeline, title
// identity and album), so A→B→A refuses the first A's late answer; the
// Session keeps definitive answers (a group, or none: ambiguous, no match)
// for the exact query, bounded, so the same song later sends nothing; a
// retryable failure is not kept and is asked again at the next open of
// Track Info, the client's service gate holding back after a 503 or 429.
// The cover is loaded through Track Info's own artwork lifecycle, under a
// key naming the group and the opt-in, so a cover loaded is kept, a
// missing one (404, refused) is not asked for again, and one arriving for
// another album, or after enrichment went off, is dropped.
//
// A Local track reuses the matched stage (Final Feathers, #41;
// localAlbumEvidence): its identity is the Local playback's start, and its
// query only the recording ID the text lookup identified, so its album
// title and tags never leave the machine. An album its own evidence
// confirms on this machine (localAlbumGroup) is the stage's answer with
// nothing asked.

import (
	"context"
	"errors"
	"fmt"
	"image"
	"net/url"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/artwork"
	"github.com/bjarneo/cliamp/internal/musicbrainz"
	"github.com/bjarneo/cliamp/player"
	"github.com/bjarneo/cliamp/playlist"
)

// albumKeyPrefix starts the artwork key of a release group's front cover.
const albumKeyPrefix = "musicbrainz-album:"

// albumIdentity is the station song or Local playback an album lookup
// follows: equal only for the same title identity on the same station, or
// the same start (gen) of the same Local file.
type albumIdentity struct {
	path  string
	gen   uint64             // a Local playback's start; zero on a station
	title radioTitleIdentity // zero for a Local playback
}

// albumStage is which of the song's album evidence is followed.
type albumStage uint8

const (
	albumDefinitive albumStage = iota // the station's release or release-group ID
	albumMatched                      // its album name, or the identified recording
)

// albumState is the album cover's state, part of lookupState.
type albumState struct {
	session *musicbrainz.Session
	// cover fetches a confirmed group's front through the guarded transport.
	cover func(context.Context, *musicbrainz.VerifiedReleaseGroup) (musicbrainz.CoverImage, error)

	want     albumIdentity                     // the song followed; zero: none
	stage    albumStage                        // the evidence followed for want
	q        musicbrainz.Query                 // the stage's query; zero: none (yet)
	asked    bool                              // q has been requested
	failed   bool                              // a retryable failure for q; asked again at the next open
	answered bool                              // q has a definitive answer
	group    *musicbrainz.VerifiedReleaseGroup // the admitted album for q, if one
	reason   musicbrainz.Reason                // why the answer for q named none
	// doneQ is the definitive query that has given way to the matched
	// stage, and skipped why, for provenance.
	doneQ   musicbrainz.Query
	skipped string
	epoch   uint64 // counts opt-outs: names cover keys
}

// albumLookupMsg is the album Session's answer, admitted again when handled.
type albumLookupMsg struct{ r musicbrainz.Result }

// SetRadioAlbumCover wires in a station's album cover: resolve is the album
// resolver (musicbrainz.Client.AlbumResolver), cover fetches a confirmed
// group's front (musicbrainz.Client.ReleaseGroupFrontCover, on a client whose
// image transport is guarded), and send hands a message to the program
// without blocking. Call it after SetMetadataLookup; CloseMetadataLookup
// closes it.
func (m *Model) SetRadioAlbumCover(resolve musicbrainz.Resolver, cover func(context.Context, *musicbrainz.VerifiedReleaseGroup) (musicbrainz.CoverImage, error), send func(tea.Msg)) error {
	st := m.lib.lookup
	if st == nil || resolve == nil || cover == nil || send == nil {
		return errors.New("radio album cover: needs the metadata lookup, a resolver, a cover fetch and a send")
	}
	s, err := musicbrainz.NewSession(musicbrainz.SessionConfig{
		Resolver: resolve,
		Deliver:  func(r musicbrainz.Result) { send(albumLookupMsg{r}) },
		Enabled:  st.enabled.Load,
	})
	if err != nil {
		return err
	}
	st.album = &albumState{session: s, cover: cover}
	return nil
}

// forget drops what is known for the song followed.
func (al *albumState) forget() {
	al.want, al.stage, al.doneQ, al.skipped = albumIdentity{}, albumDefinitive, musicbrainz.Query{}, ""
	al.setQuery(musicbrainz.Query{})
}

// setQuery makes q the stage's query, with nothing known for it yet.
func (al *albumState) setQuery(q musicbrainz.Query) {
	al.q, al.asked, al.failed, al.answered, al.group, al.reason = q, false, false, false, nil, musicbrainz.ReasonNone
}

// albumEvidence is the station song playing now and its album queries: the
// definitive one (zero without an ID) and the matched one (zero without an
// album or an identified recording, so far). ok is false when no live
// station plays an admitted title.
func (m Model) albumEvidence() (id albumIdentity, definitive, matched musicbrainz.Query, ok bool) {
	if !m.playingTrackActive {
		return albumIdentity{}, musicbrainz.Query{}, musicbrainz.Query{}, false
	}
	if !m.playingTrack.IsLive() {
		id, matched, ok = m.localAlbumEvidence()
		return id, musicbrainz.Query{}, matched, ok
	}
	t, ok := m.admitStreamTitle()
	if !ok {
		return albumIdentity{}, musicbrainz.Query{}, musicbrainz.Query{}, false
	}
	id = albumIdentity{path: m.playingTrack.Path, title: t.titleIdentity()}
	if t.albumID != (player.AlbumID{}) {
		definitive = musicbrainz.Query{Source: lookupSourceRadio, ReleaseID: t.albumID.Release, ReleaseGroupID: t.albumID.ReleaseGroup}
	}
	artist, title, split := strings.Cut(t.title, " - ")
	artist, title = strings.TrimSpace(artist), strings.TrimSpace(title)
	switch album := strings.TrimSpace(t.album); {
	case !split || artist == "" || title == "":
	case album != "":
		matched = musicbrainz.Query{Source: lookupSourceRadio, Artist: artist, Title: title, Album: album}
	default:
		if rep := m.lib.lookup.rep; rep.title == id.title && rep.id != "" {
			matched = musicbrainz.Query{Source: lookupSourceRadio, RecordingID: rep.id}
		}
	}
	return id, definitive, matched, true
}

// localAlbumEvidence is the Local playback the text lookup follows now and
// its matched album query (Final Feathers, #41), zero while there is none.
// A Local track has no definitive stage: the IDs in its tags are not sent
// (docs/ddsonic/musicbrainz.md), and one its search reply lists is a
// verified release already (metadata_lookup_ddsonic.go). Its album is the
// one the identified recording is on, never searched by text:
//
//   - with an album title, the recording MusicBrainz identified, looked up
//     by its ID with the title kept on this machine
//     (musicbrainz.ResolveAlbum: its releases so titled must share one
//     album), only when the search reply listed several releases so
//     titled (editions); a title none carries, a release list that may be
//     incomplete (the lookup's is capped the same way), an ambiguous
//     search or a verified release asks nothing;
//   - without one, the recording's representative album, as a station's.
func (m Model) localAlbumEvidence() (albumIdentity, musicbrainz.Query, bool) {
	st := m.lib.lookup
	want := st.want
	if want.live() || want.path == "" || want.path != m.playingTrack.Path || want.gen != m.requests.stream {
		return albumIdentity{}, musicbrainz.Query{}, false
	}
	id := albumIdentity{path: want.path, gen: want.gen}
	if g := m.localAlbumGroup(); g != nil {
		return id, localGroupQuery(g), true
	}
	found, album := st.found, want.q.Album
	switch {
	case found != nil && st.release() != nil:
	case album == "":
		if st.rep.id != "" {
			return id, musicbrainz.Query{Source: lookupSourceLocal, RecordingID: st.rep.id}, true
		}
	case found != nil && found.Recording != nil && found.Recording.ID != "" && found.Reason == musicbrainz.ReasonReleaseAmbiguous:
		return id, musicbrainz.Query{Source: lookupSourceLocal, RecordingID: found.Recording.ID, Album: album}, true
	}
	return id, musicbrainz.Query{}, true
}

// localAlbumGroup is the album the Local playback followed is confirmed
// on, on this machine from what the text lookup already returned, or nil
// (Final Feathers, #41):
//
//   - a verified release whose front the Cover Art Archive has none of
//     (a 404, not a refused or invalid image): the release group the same
//     reply named it in (musicbrainz.VerifiedRelease.Group);
//   - with no verified release, the release group the file's own tags name
//     when the identified recording lists a release in it
//     (musicbrainz.Resolution.ListedReleaseGroup).
//
// Nothing is asked of MusicBrainz for it, and the tag ID is never sent to
// it; only the confirmed group goes to the Cover Art Archive.
func (m Model) localAlbumGroup() *musicbrainz.VerifiedReleaseGroup {
	st := m.lib.lookup
	if st.found == nil || st.want.live() {
		return nil
	}
	if rel := st.release(); rel != nil {
		key, a := m.lookupCoverKey(), m.lib.art
		if key == "" || a == nil || !slices.Contains(a.missing, key) || a.whyMissing(key) != "no available cover" {
			return nil
		}
		return rel.Group()
	}
	return st.found.ListedReleaseGroup(st.want.tagGroup)
}

// localGroupQuery is the matched stage's query for g, an album confirmed
// on this machine: never requested (albumSync).
func localGroupQuery(g *musicbrainz.VerifiedReleaseGroup) musicbrainz.Query {
	return musicbrainz.Query{Source: lookupSourceLocal, ReleaseGroupID: g.ID()}
}

// albumPlaying reports whether track is what the album lookup follows,
// playing now: the live station, or the Local playback's start.
func (m Model) albumPlaying(track playlist.Track) bool {
	al := m.lib.lookup.album
	switch {
	case track.Path == "" || track.Path != al.want.path:
		return false
	case al.want.title.title != "":
		return m.liveStationPlaying() == track.Path
	}
	return !track.IsLive() && m.playingTrackActive && m.playingTrack.Path == track.Path && al.want.gen == m.requests.stream
}

// albumSync follows the station song playing now and asks for its album
// only while Track Info shows it. Update calls it after every message.
func (m *Model) albumSync() {
	st := m.lib.lookup
	if st == nil || st.album == nil || !m.lib.enrich || m.quitting {
		return
	}
	al := st.album
	id, definitive, matched, ok := m.albumEvidence()
	if id != al.want {
		al.forget()
		al.session.Stop() // a new song or playback, even of the same query
		if ok {
			al.want = id
		}
	}
	if !ok {
		return
	}
	if why, done := m.definitiveDone(definitive); done && definitive != al.doneQ {
		al.doneQ, al.skipped = definitive, why
	}
	// The definitive stage is followed while the song names an identity
	// that has not given way; one first named later is followed then.
	q := definitive
	al.stage = albumDefinitive
	if definitive == (musicbrainz.Query{}) || definitive == al.doneQ {
		al.stage, q = albumMatched, matched
	}
	if q != al.q {
		if al.asked {
			al.session.Stop()
		}
		al.setQuery(q)
	}
	if q == (musicbrainz.Query{}) {
		return
	}
	if q.Source == lookupSourceLocal && q.ReleaseGroupID != "" {
		// Confirmed on this machine (localAlbumGroup): nothing is sent.
		if g := m.localAlbumGroup(); g != nil && localGroupQuery(g) == q {
			al.answered, al.group = true, g
		}
		return
	}
	if !m.showInfo {
		al.failed = false // asked again at the next open
		return
	}
	if al.asked || al.failed || !m.albumWanted() {
		return
	}
	al.asked = true
	al.session.Request(q)
}

// definitiveDone reports whether the definitive stage, following q, has
// given way to the matched stage, and why: an identity not confirmed, or a
// confirmed album whose front is known to be missing.
func (m Model) definitiveDone(q musicbrainz.Query) (string, bool) {
	al := m.lib.lookup.album
	switch {
	case q == (musicbrainz.Query{}) || al.stage != albumDefinitive || al.q != q || !al.answered:
		return "", false
	case al.group == nil:
		return reasonText(al.reason), true
	}
	if key := m.albumCoverKey(); m.lib.art != nil && slices.Contains(m.lib.art.missing, key) {
		return m.lib.art.whyMissing(key), true
	}
	return "", false
}

// albumWanted reports whether Track Info, open on the song followed, would
// show its album cover: artwork drawn, the station selected and playing,
// and, for a matched album, no candidate ahead of it.
func (m Model) albumWanted() bool {
	if m.lib.art == nil || m.lib.details != nil {
		return false
	}
	al := m.lib.lookup.album
	track := m.selectedMetadataTrack()
	if !m.albumPlaying(track) {
		return false
	}
	if al.stage == albumDefinitive {
		return true // ahead of every other candidate
	}
	_, ahead := m.libArtAhead(track)
	return !ahead
}

// handleAlbumMsg takes the album Session's answers, admitted for the song
// followed now.
func (m *Model) handleAlbumMsg(msg tea.Msg) bool {
	msgA, ok := msg.(albumLookupMsg)
	if !ok {
		return false
	}
	st := m.lib.lookup
	if st == nil || st.album == nil || !m.lib.enrich {
		return true
	}
	al := st.album
	if !al.session.Admit(msgA.r) || msgA.r.Query != al.q {
		if msgA.r.Query.Source == lookupSourceLocal {
			artProvenanceLog("local album artwork: stale playback result dropped")
		} else {
			artProvenanceLog("radio artwork: stale playback result dropped")
		}
		return true // superseded, opted out or closed
	}
	if msgA.r.Err != nil {
		lookupFailureLog("album lookup: " + musicbrainz.FailureCategory(msgA.r.Err))
		al.asked, al.failed = false, true
		return true
	}
	res := msgA.r.Resolution
	al.answered, al.reason = true, res.Reason
	al.group = res.ReleaseGroup // nil: ambiguous or no match, kept as none
	if al.stage == albumDefinitive && !res.Definitive() {
		al.group = nil // only a confirmed source ID is definitive
	}
	return true
}

// albumCoverKey is the artwork key of the confirmed album's front for the
// song followed now, or "".
func (m Model) albumCoverKey() string {
	st := m.lib.lookup
	if st == nil || st.album == nil || !m.lib.enrich || st.album.group == nil {
		return ""
	}
	return fmt.Sprintf("%s%d:%s", albumKeyPrefix, st.album.epoch, st.album.group.ID())
}

// albumCoverRef is the album's front as Track Info's candidate for track,
// or the zero Ref unless track is the station playing the song followed;
// definitive when a definitive identity named the album.
func (m Model) albumCoverRef(track playlist.Track) (ref artwork.Ref, definitive bool) {
	key := m.albumCoverKey()
	if key == "" || !m.albumPlaying(track) {
		return artwork.Ref{}, false
	}
	return artwork.Ref{Key: key}, m.lib.lookup.album.stage == albumDefinitive // located by its key alone: loaded by albumCoverLoad
}

// albumCoverLoad returns the load for the album front under key, the one
// wanted now, or nil. A group without a front, and an image the transport
// or the client's redirect policy refuses, have no artwork (artwork.ErrNone), so neither is asked for again;
// any other error is reported without the URL it carried.
func (m Model) albumCoverLoad(key string) func(context.Context, artwork.Ref) (image.Image, error) {
	if key == "" || key != m.albumCoverKey() {
		return nil
	}
	st := m.lib.lookup
	fetch, group, optedIn := st.album.cover, st.album.group, st.covers
	return func(ctx context.Context, _ artwork.Ref) (image.Image, error) {
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		defer context.AfterFunc(optedIn, cancel)() // enrichment off cancels it
		img, err := fetch(ctx, group)
		switch {
		case errors.Is(err, musicbrainz.ErrNoFrontCover):
			return nil, artwork.ErrNone
		case errors.Is(err, artwork.ErrRefused), errors.Is(err, musicbrainz.ErrRedirectRefused):
			return nil, artwork.ErrRefused // kept as none, as unsafe
		case err != nil:
			var ue *url.Error
			if errors.As(err, &ue) {
				err = ue.Err
			}
			return nil, fmt.Errorf("album cover: %w", err)
		}
		return artwork.Decode(img.Data)
	}
}

// albumCoverStale reports whether key is an album front's that is not the
// one wanted now. Its image is dropped, not kept.
func (m Model) albumCoverStale(key string) bool {
	return strings.HasPrefix(key, albumKeyPrefix) && key != m.albumCoverKey()
}

// albumOff follows metadata_enrichment going off: the lookup in flight
// is cancelled, the Session's memory emptied and the song forgotten.
func (st *lookupState) albumOff() {
	if al := st.album; al != nil {
		al.forget()
		al.session.Request(musicbrainz.Query{}) // opted out: stops and empties the cache
		al.epoch++
	}
}
