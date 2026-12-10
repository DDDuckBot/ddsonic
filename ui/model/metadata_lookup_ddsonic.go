package model

// ddsonic: Track Info's metadata lookup (#297). With metadata_enrichment on
// and a lookup service injected (SetMetadataLookup), the track playing now
// is looked up through a musicbrainz.Session, and Track Info shows what
// MusicBrainz says beside the source's own tags, labelled as MusicBrainz's:
// the recording it identified and the release it verified. Nothing is ever
// chosen among candidates: anything short of an identification shows
// nothing, and a release only when MusicBrainz verified it.
//
// Artwork: for a local track whose release MusicBrainz verified (by its
// album title, or, Final Feathers, the release ID its own tags name when
// the identified recording lists it: matched here, never sent), when the
// service can fetch covers (*musicbrainz.Client.FrontCover) and Track Info
// shows artwork, that release's front cover is a candidate after the
// track's own artwork and before a station's (library_info.go). It is
// fetched only when Track Info wants it (the track has no artwork of its
// own), kept in memory under a key naming the playback followed and the
// release, and refused when it arrives for any other. A station's title is
// never given a release's cover: it carries no edition to verify.
//
// main injects the production service at start, whatever
// metadata_enrichment says (main_metadata_ddsonic.go), so Settings can turn
// it on and off (library_settings_metadata_ddsonic.go); nothing here names
// a host, and nothing is requested while metadata_enrichment is off.
//
// What is looked up follows the playback, not the text. The playback
// identity is the stream generation of the start (and, on a station, the
// player's admitted title evidence: pipeline and title revision); a new playback
// stops the Session and asks again even for the same Query, so a delayed
// answer for an earlier playback (A, B, A again) is refused by the
// Session's generation admission. Lookups run on the Session's own
// goroutines and hand their answers to the program without blocking; the UI
// never waits on them, and they never touch playback.

import (
	"context"
	"errors"
	"fmt"
	"image"
	"strings"
	"sync/atomic"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/artwork"
	"github.com/bjarneo/cliamp/internal/musicbrainz"
	"github.com/bjarneo/cliamp/playlist"
)

// MetadataService looks tracks up. *musicbrainz.Client is one.
type MetadataService = musicbrainz.Resolver

// Query sources: the only ones Track Info looks up.
const (
	lookupSourceLocal = "local"
	lookupSourceRadio = "radio"
)

// lookupIdentity is one playback and what it is looked up as. Two are equal
// only for the same start (gen) and, on a station, the same title identity
// of the same pipeline's admitted title; the Query alone never makes them
// equal.
type lookupIdentity struct {
	gen   uint64
	path  string
	radio radioTitleIdentity // zero for a local track
	q     musicbrainz.Query
	// tagRelease is the release ID a local file's own tags name
	// (playlist.Track.TagReleaseID): never in q, so never sent; an answer
	// whose recording lists it verifies it (Final Feathers, #41).
	tagRelease string
	// tagGroup is the release-group ID they name, alike: a recording that
	// lists a release in it confirms that album (localAlbumGroup).
	tagGroup string
}

// radioTitleIdentity is the part of an admitted title a lookup follows: the
// song, not every observation of it (Cover Duck, #38, review N1/N2). Its
// title revision moves with a new title and with a present album replaced
// or withdrawn, so an answer for an old album is never kept for a new one;
// artwork, and an album first named for the song, leave it as it is, so
// they neither ask again nor blank what Track Info shows.
type radioTitleIdentity struct {
	station  string
	gen      uint64
	pipeline uint64
	titleRev uint64
	title    string
}

// titleIdentity is t's title identity.
func (t admittedStreamTitle) titleIdentity() radioTitleIdentity {
	return radioTitleIdentity{station: t.station, gen: t.gen, pipeline: t.pipeline, titleRev: t.titleRev, title: t.title}
}

func (id lookupIdentity) live() bool { return id.radio.title != "" }

// lookupState is the lookup's state, shared by the Model's copies.
type lookupState struct {
	session *musicbrainz.Session
	enabled atomic.Bool // metadata_enrichment; read on the Session's goroutines

	want  lookupIdentity          // the playback the Session follows; zero: none
	found *musicbrainz.Resolution // the admitted answer for want, if identified
	seq   uint64                  // counts the playbacks followed: names want in cover keys

	// cover fetches a verified release's front cover, or is nil when the
	// service cannot.
	cover func(context.Context, *musicbrainz.VerifiedRelease) (musicbrainz.CoverImage, error)
	// covers ends with the opt-in it was made under: a cover load still on
	// its way when enrichment goes off is cancelled with it.
	covers     context.Context
	stopCovers context.CancelFunc

	// album is a station's album cover, or nil when none is wired
	// (radio_album_cover_ddsonic.go).
	album *albumState
	// rep is the recording the admitted answer for a station's song names
	// for its representative album, or why none (Pretty Good Duck): set
	// only for want, so the album step never searches again.
	rep radioRep
}

// radioRep is a station song's representative-album evidence from the
// lookup's answer: musicbrainz.Resolution.RepresentativeRecording.
type radioRep struct {
	title  radioTitleIdentity // the song it is for; zero: no answer yet
	id     string
	reason musicbrainz.Reason
}

// frontCoverer is a service that fetches covers: *musicbrainz.Client.
type frontCoverer interface {
	FrontCover(context.Context, *musicbrainz.VerifiedRelease) (musicbrainz.CoverImage, error)
}

// coverKeyPrefix starts the artwork key of a verified release's cover.
const coverKeyPrefix = "musicbrainz-cover:"

// metadataLookupMsg is a Session's answer, admitted again when handled.
type metadataLookupMsg struct{ r musicbrainz.Result }

// SetMetadataLookup wires svc in as Track Info's lookup service. send hands
// a message to the program and must not block (go prog.Send). It sends
// nothing while metadata_enrichment is off. Call CloseMetadataLookup when
// the program has ended.
func (m *Model) SetMetadataLookup(svc MetadataService, send func(tea.Msg)) error {
	if svc == nil || send == nil {
		return errors.New("metadata lookup: needs a service and a send")
	}
	st := &lookupState{}
	if c, ok := svc.(frontCoverer); ok {
		st.cover = c.FrontCover
	}
	st.enabled.Store(m.lib.enrich)
	st.covers, st.stopCovers = context.WithCancel(context.Background())
	s, err := musicbrainz.NewSession(musicbrainz.SessionConfig{
		Resolver: svc,
		Deliver:  func(r musicbrainz.Result) { send(metadataLookupMsg{r}) },
		Enabled:  st.enabled.Load,
	})
	if err != nil {
		return err
	}
	st.session = s
	m.lib.lookup = st
	return nil
}

// CloseMetadataLookup cancels the lookup in flight and
// waits for their goroutines. Not from Update: it waits.
func (m Model) CloseMetadataLookup() {
	if st := m.lib.lookup; st != nil {
		st.forget()
		st.stopCovers()
		st.session.Close()
		if st.album != nil {
			st.album.forget()
			st.album.session.Close()
		}
	}
}

// lookupEnable follows metadata_enrichment: off stops the lookup in flight,
// empties the Session's cache and forgets what Track Info showed.
func (m *Model) lookupEnable(on bool) {
	st := m.lib.lookup
	if st == nil {
		return
	}
	st.enabled.Store(on)
	if !on {
		st.forget()
		st.session.Request(musicbrainz.Query{}) // opted out: stops and empties the cache
		st.albumOff()                           // and the album's (radio_album_cover_ddsonic.go)
		st.stopCovers()                         // and cancels the covers on their way
		st.covers, st.stopCovers = context.WithCancel(context.Background())
	}
}

// lookupQuit cancels the work in flight without waiting for it.
func (m *Model) lookupQuit() {
	if st := m.lib.lookup; st != nil {
		st.forget()
		st.session.Stop()
		if st.album != nil {
			st.album.forget()
			st.album.session.Stop()
		}
	}
}

// release is the release verified for the playback followed, or nil.
func (st *lookupState) release() *musicbrainz.VerifiedRelease {
	if st.found == nil {
		return nil
	}
	return st.found.Release
}

// forget drops what is known for the playback followed.
func (st *lookupState) forget() {
	st.want, st.found, st.rep = lookupIdentity{}, nil, radioRep{}
}

// lookupSync makes the Session follow the playback now. Update calls it
// after every message.
func (m *Model) lookupSync() {
	st := m.lib.lookup
	if st == nil || !m.lib.enrich || m.quitting {
		return
	}
	id, ok := m.lookupPlayback()
	if id == st.want {
		return
	}
	st.forget()
	st.session.Stop() // a new playback, even of the same Query
	if ok {
		st.seq++
		st.want = id
		st.session.Request(id.q)
	}
}

// lookupPlayback is the playback to look up now: a tagged local track, or
// a live station's admitted "Artist - Title". Spotify and other
// providers' tracks (addressed by a URI or URL) and untrusted titles are
// never looked up.
func (m Model) lookupPlayback() (lookupIdentity, bool) {
	track := m.playingTrack
	if !m.playingTrackActive {
		return lookupIdentity{}, false
	}
	if track.IsLive() {
		t, ok := m.admitStreamTitle()
		if !ok {
			return lookupIdentity{}, false
		}
		artist, title, ok := strings.Cut(t.title, " - ")
		artist, title = strings.TrimSpace(artist), strings.TrimSpace(title)
		if !ok || artist == "" || title == "" {
			return lookupIdentity{}, false
		}
		return lookupIdentity{gen: t.gen, path: track.Path, radio: t.titleIdentity(),
			q: musicbrainz.Query{Source: lookupSourceRadio, Artist: artist, Title: title}}, true
	}
	if track.Stream || track.Path == "" || hasURIScheme(track.Path) {
		return lookupIdentity{}, false
	}
	artist, title := strings.TrimSpace(track.Artist), strings.TrimSpace(track.Title)
	if artist == "" || title == "" {
		return lookupIdentity{}, false
	}
	return lookupIdentity{gen: m.requests.stream, path: track.Path, tagRelease: track.TagReleaseID(), tagGroup: track.TagReleaseGroupID(),
		q: musicbrainz.Query{Source: lookupSourceLocal, Artist: artist, Title: title, Album: strings.TrimSpace(track.Album)}}, true
}

// hasURIScheme reports whether path starts with a URI scheme of two or more
// letters ("spotify:", "https:"); a Windows drive letter is not one.
func hasURIScheme(path string) bool {
	i := strings.IndexByte(path, ':')
	if i < 2 {
		return false
	}
	for _, r := range path[:i] {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '+' || r == '-' || r == '.') {
			return false
		}
	}
	return true
}

// handleLookupMsg takes the lookup's answers, admitted for the playback
// followed now.
func (m *Model) handleLookupMsg(msg tea.Msg) bool {
	st := m.lib.lookup
	switch msg := msg.(type) {
	case metadataLookupMsg:
		if st == nil || !m.lib.enrich || !st.session.Admit(msg.r) || msg.r.Query != st.want.q {
			return true // superseded, opted out or closed
		}
		if msg.r.Err != nil {
			lookupFailureLog("metadata lookup: " + musicbrainz.FailureCategory(msg.r.Err)) // shows nothing; asked again next playback
			return true
		}
		if res := msg.r.Resolution; res.Match != musicbrainz.MatchNone && res.Recording != nil {
			// A local file's own release ID, listed for the recording
			// identified, is the release, before one its album title
			// picked: the edition the collector tagged.
			if rel := res.ListedRelease(st.want.tagRelease); rel != nil && !st.want.live() {
				res.Match, res.Reason, res.Release = musicbrainz.MatchRelease, musicbrainz.ReasonNone, rel
			}
			st.found = &res
		}
		id, reason := msg.r.Resolution.RepresentativeRecording()
		st.rep = radioRep{title: st.want.radio, id: id, reason: reason} // a station's, or a Local track's (zero title)
		return true
	}
	return false
}

// lookupShows reports whether Track Info's track is the playback the
// lookup follows, playing now.
func (m Model) lookupShows(track playlist.Track) bool {
	st := m.lib.lookup
	if st == nil || !m.lib.enrich || st.found == nil || m.lib.details != nil || track.Path != st.want.path {
		return false
	}
	if st.want.live() {
		return m.liveStationPlaying() == st.want.path
	}
	return m.playingTrackActive && m.playingTrack.Path == st.want.path
}

// lookupInfoLines are MusicBrainz's lines in Track Info: what it
// identified for the track playing now, or none.
func (m Model) lookupInfoLines() []string {
	if !m.lookupShows(m.selectedMetadataTrack()) {
		return nil
	}
	res := m.lib.lookup.found
	var lines []string
	add := func(label, value string) {
		if value = metadataText(value); value != "" {
			lines = append(lines, dimStyle.Render("  "+label+": ")+trackStyle.Render(value))
		}
	}
	rec := metadataText(res.Recording.Title)
	if credit := metadataText(res.Recording.ArtistCredit); credit != "" {
		rec += " · " + credit
	}
	add("MusicBrainz recording", rec)
	if res.Release != nil {
		add("MusicBrainz release", res.Release.Title())
	}
	return lines
}

// lookupCoverKey is the artwork key of the front cover of the release
// verified for the local playback followed now, or "": none verified, a
// station, or a service that fetches no covers.
func (m Model) lookupCoverKey() string {
	st := m.lib.lookup
	if st == nil || st.cover == nil || !m.lib.enrich || st.release() == nil || st.want.live() {
		return ""
	}
	return fmt.Sprintf("%s%d:%s", coverKeyPrefix, st.seq, st.release().ID())
}

// lookupCoverRef is the verified release's cover as Track Info's artwork
// candidate for track, or the zero Ref unless track is the playback
// followed, playing now.
func (m Model) lookupCoverRef(track playlist.Track) artwork.Ref {
	key := m.lookupCoverKey()
	if key == "" || !m.lookupShows(track) {
		return artwork.Ref{}
	}
	return artwork.Ref{Key: key} // located by its key alone: loaded by lookupCoverLoad
}

// lookupCoverLoad returns the load for the cover under key, the cover
// wanted now: it fetches the release's front cover and decodes it in
// memory, cancelled if enrichment goes off first. A release without one has no artwork (artwork.ErrNone).
func (m Model) lookupCoverLoad(key string) func(context.Context, artwork.Ref) (image.Image, error) {
	if key == "" || key != m.lookupCoverKey() {
		return nil
	}
	fetch, rel, optedIn := m.lib.lookup.cover, m.lib.lookup.release(), m.lib.lookup.covers
	return func(ctx context.Context, _ artwork.Ref) (image.Image, error) {
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		defer context.AfterFunc(optedIn, cancel)() // enrichment off cancels it
		img, err := fetch(ctx, rel)
		if errors.Is(err, musicbrainz.ErrNoFrontCover) {
			return nil, artwork.ErrNone
		}
		if err != nil {
			return nil, err
		}
		return artwork.Decode(img.Data)
	}
}

// lookupCoverStale reports whether key is a cover's that is not the one
// wanted now: an earlier playback's, or one fetched before enrichment went
// off. Its image is dropped, not kept.
func (m Model) lookupCoverStale(key string) bool {
	return strings.HasPrefix(key, coverKeyPrefix) && key != m.lookupCoverKey()
}
