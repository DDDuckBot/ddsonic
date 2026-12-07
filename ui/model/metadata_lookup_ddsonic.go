package model

// ddsonic: Track Info's metadata lookup (#297). With metadata_enrichment on
// and a lookup service injected (SetMetadataLookup), the track playing now
// is looked up through a musicbrainz.Session, and Track Info shows what
// MusicBrainz says beside the source's own tags, labelled as MusicBrainz's:
// the recording it identified and the release it verified. Nothing is ever
// chosen among candidates: anything short of an identification shows
// nothing, and a release only when MusicBrainz verified it. It adds no
// artwork: Track Info's artwork stays the track's own, as library_info.go
// finds it, and no cover is fetched.
//
// The app wires no service in: there is no default host and nothing here
// starts a request until a caller injects one.
//
// What is looked up follows the playback, not the text. The playback
// identity is the stream generation of the start (and, on a station, the
// player's admitted title evidence: pipeline and revision); a new playback
// stops the Session and asks again even for the same Query, so a delayed
// answer for an earlier playback (A, B, A again) is refused by the
// Session's generation admission. Lookups run on the Session's own
// goroutines and hand their answers to the program without blocking; the UI
// never waits on them, and they never touch playback.

import (
	"errors"
	"strings"
	"sync/atomic"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/applog"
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
// only for the same start (gen) and, on a station, the same revision of the
// same pipeline's admitted title; the Query alone never makes them equal.
type lookupIdentity struct {
	gen   uint64
	path  string
	radio admittedStreamTitle // zero for a local track
	q     musicbrainz.Query
}

func (id lookupIdentity) live() bool { return id.radio.title != "" }

// lookupState is the lookup's state, shared by the Model's copies.
type lookupState struct {
	session *musicbrainz.Session
	enabled atomic.Bool // metadata_enrichment; read on the Session's goroutines

	want  lookupIdentity          // the playback the Session follows; zero: none
	found *musicbrainz.Resolution // the admitted answer for want, if identified
}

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
	st.enabled.Store(m.lib.enrich)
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
		st.session.Close()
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
	}
}

// lookupQuit cancels the work in flight without waiting for it.
func (m *Model) lookupQuit() {
	if st := m.lib.lookup; st != nil {
		st.forget()
		st.session.Stop()
	}
}

// forget drops what is known for the playback followed.
func (st *lookupState) forget() {
	st.want, st.found = lookupIdentity{}, nil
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
		return lookupIdentity{gen: t.gen, path: track.Path, radio: t,
			q: musicbrainz.Query{Source: lookupSourceRadio, Artist: artist, Title: title}}, true
	}
	if track.Stream || track.Path == "" || hasURIScheme(track.Path) {
		return lookupIdentity{}, false
	}
	artist, title := strings.TrimSpace(track.Artist), strings.TrimSpace(track.Title)
	if artist == "" || title == "" {
		return lookupIdentity{}, false
	}
	return lookupIdentity{gen: m.requests.stream, path: track.Path,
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
			applog.Info("metadata lookup: %v", msg.r.Err) // shows nothing; asked again next playback
			return true
		}
		if res := msg.r.Resolution; res.Match != musicbrainz.MatchNone && res.Recording != nil {
			st.found = &res
		}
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
