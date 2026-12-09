package model

// ddsonic: a live station's representative album cover in Track Info
// (Cover Duck, #38, dispatch §§10–13). When the station playing now has an
// admitted title "Artist - Title" whose report also named an album (a
// chained Ogg Vorbis ALBUM comment), that album is resolved to one
// MusicBrainz release group (musicbrainz.Client.ResolveAlbum, through its
// own Session) and the group's representative Cover Art Archive front is a
// Track Info artwork candidate: after any artwork of the track's own or the
// broadcaster's for the recording, before the station's permitted artwork,
// which shows meanwhile. Anything short of one confident album, a group
// without a front, or an image the transport refuses shows the station's
// artwork or none.
//
// Nothing is sent unless metadata_enrichment and artwork are both on, the
// terminal draws images, and Track Info is open showing that station,
// playing now, with no better candidate ahead. The album's query is the
// station's artist, title and album only.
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

import (
	"context"
	"errors"
	"fmt"
	"image"
	"net/url"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/applog"
	"github.com/bjarneo/cliamp/artwork"
	"github.com/bjarneo/cliamp/internal/musicbrainz"
	"github.com/bjarneo/cliamp/playlist"
)

// albumKeyPrefix starts the artwork key of a release group's front cover.
const albumKeyPrefix = "musicbrainz-album:"

// albumIdentity is a station's song with its album, as an album lookup
// follows it: equal only for the same title identity, album and station.
type albumIdentity struct {
	path  string
	title radioTitleIdentity
	q     musicbrainz.Query
}

// albumState is the album cover's state, part of lookupState.
type albumState struct {
	session *musicbrainz.Session
	// cover fetches a confirmed group's front through the guarded transport.
	cover func(context.Context, *musicbrainz.VerifiedReleaseGroup) (musicbrainz.CoverImage, error)

	want   albumIdentity                     // the song followed; zero: none
	asked  bool                              // want has been requested
	failed bool                              // a retryable failure for want; asked again at the next open
	group  *musicbrainz.VerifiedReleaseGroup // the admitted album for want, if one
	epoch  uint64                            // counts opt-outs: names cover keys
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
	al.want, al.asked, al.failed, al.group = albumIdentity{}, false, false, nil
}

// albumPlayback is the station song playing now with its album, or ok
// false: not a live station, no admitted "Artist - Title", or no album.
func (m Model) albumPlayback() (albumIdentity, bool) {
	if !m.playingTrackActive || !m.playingTrack.IsLive() {
		return albumIdentity{}, false
	}
	t, ok := m.admitStreamTitle()
	if !ok || strings.TrimSpace(t.album) == "" {
		return albumIdentity{}, false
	}
	artist, title, ok := strings.Cut(t.title, " - ")
	artist, title = strings.TrimSpace(artist), strings.TrimSpace(title)
	if !ok || artist == "" || title == "" {
		return albumIdentity{}, false
	}
	return albumIdentity{path: m.playingTrack.Path, title: t.titleIdentity(),
		q: musicbrainz.Query{Source: lookupSourceRadio, Artist: artist, Title: title, Album: strings.TrimSpace(t.album)}}, true
}

// albumSync follows the station song playing now and asks for its album
// only while Track Info shows it. Update calls it after every message.
func (m *Model) albumSync() {
	st := m.lib.lookup
	if st == nil || st.album == nil || !m.lib.enrich || m.quitting {
		return
	}
	al := st.album
	id, ok := m.albumPlayback()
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
	if !m.showInfo {
		al.failed = false // asked again at the next open
		return
	}
	if al.asked || al.failed || !m.albumWanted() {
		return
	}
	al.asked = true
	al.session.Request(id.q)
}

// albumWanted reports whether Track Info, open on the song followed, would
// show its album cover: artwork drawn, the station selected and playing,
// and no candidate ahead of the album's.
func (m Model) albumWanted() bool {
	if m.lib.art == nil || m.lib.details != nil {
		return false
	}
	track := m.selectedMetadataTrack()
	if track.Path != m.lib.lookup.album.want.path || m.liveStationPlaying() != track.Path {
		return false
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
	if !al.session.Admit(msgA.r) || msgA.r.Query != al.want.q {
		return true // superseded, opted out or closed
	}
	if msgA.r.Err != nil {
		applog.Info("album lookup: %v", msgA.r.Err)
		al.asked, al.failed = false, true
		return true
	}
	al.group = msgA.r.Resolution.ReleaseGroup // nil: ambiguous or no match, kept as none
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
// or the zero Ref unless track is the station playing the song followed.
func (m Model) albumCoverRef(track playlist.Track) artwork.Ref {
	key := m.albumCoverKey()
	if key == "" || track.Path != m.lib.lookup.album.want.path || m.liveStationPlaying() != track.Path {
		return artwork.Ref{}
	}
	return artwork.Ref{Key: key} // located by its key alone: loaded by albumCoverLoad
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
		case errors.Is(err, musicbrainz.ErrNoFrontCover), errors.Is(err, artwork.ErrRefused), errors.Is(err, musicbrainz.ErrRedirectRefused):
			return nil, artwork.ErrNone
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
