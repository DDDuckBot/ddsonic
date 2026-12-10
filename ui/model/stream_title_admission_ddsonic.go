package model

// ddsonic: player-origin stream-title admission. A stream title may become
// the input to a station-dependent decision only when the player's evidence
// for it (player.StreamTitleEvidence, one value) belongs to the start the UI
// requested last and saw succeed. A start that is pending, failed or
// superseded admits nothing, whatever text the player shows, including the
// same text as before or a title from the station it returns to. The display
// copy, m.streamTitle, stays presentation and admits nothing.
//
// A track entered by a gapless swap is never marked started: the player
// installs it before the UI names its generation, so its evidence carries no
// generation to match. Live radio is not preloaded.

import (
	"github.com/bjarneo/cliamp/external/radio"
	"github.com/bjarneo/cliamp/player"
	"github.com/bjarneo/cliamp/playlist"
)

type streamRequestState uint8

const (
	streamRequestNone streamRequestState = iota
	streamRequestPending
	streamRequestStarted
	streamRequestFailed
)

// streamRequestRecord is the start the UI requested for generation gen.
type streamRequestRecord struct {
	gen     uint64
	path    string // the path the start was asked for
	station string // the directory station URL, or the path for any other track
	state   streamRequestState
}

// admittedStreamTitle is an admitted title with its identity. Two are equal
// only for the same revision of the same pipeline of the same request.
type admittedStreamTitle struct {
	station  string
	gen      uint64
	pipeline uint64
	rev      uint64
	titleRev uint64 // player.StreamTitleEvidence.TitleRevision
	title    string
	// artwork is the image the station named for title in the same
	// report (Cover Duck, #38): unretrieved, and shown nowhere yet.
	artwork player.BroadcasterArtwork
	// album is the album the station named for title in the same report
	// (a chained Ogg ALBUM comment): input for a later identification,
	// shown nowhere.
	album string
	// albumID is the definitive album identity the station named for
	// title in the same report (chained Ogg MusicBrainz IDs): input for a
	// later identification, shown nowhere (Pretty Good Duck).
	albumID player.AlbumID
}

// recordStreamRequest records a new start for track under the generation
// beginPlaybackTrack has just advanced to.
func (m *Model) recordStreamRequest(track playlist.Track) {
	station := track.Path
	if s, ok := radio.StationFromTrack(track); ok {
		station = s.URL
	}
	m.streamRequest = streamRequestRecord{gen: m.requests.stream, path: track.Path, station: station, state: streamRequestPending}
}

// endStreamRequest records the result of the start for gen and path. A
// result for any other start changes nothing.
func (m *Model) endStreamRequest(gen uint64, path string, err error) {
	r := &m.streamRequest
	if r.state != streamRequestPending || r.gen != gen || r.path != path {
		return
	}
	if err != nil {
		r.state = streamRequestFailed
		return
	}
	r.state = streamRequestStarted
}

// admitStreamTitle returns the player's current title with its identity when
// it is admitted: it is the installed pipeline's for the current, started
// request, and is not empty.
func (m *Model) admitStreamTitle() (admittedStreamTitle, bool) {
	if m.player == nil {
		return admittedStreamTitle{}, false
	}
	e := m.player.StreamTitleEvidence() // one read: title and identity together
	r := m.streamRequest
	if r.state != streamRequestStarted || r.gen != m.requests.stream ||
		e.Generation != r.gen || e.Path != r.path || !e.Installed || e.Title == "" {
		return admittedStreamTitle{}, false
	}
	return admittedStreamTitle{station: r.station, gen: r.gen, pipeline: e.Pipeline, rev: e.Revision, titleRev: e.TitleRevision, title: e.Title, artwork: e.Artwork, album: e.Album, albumID: e.AlbumID}, true
}
