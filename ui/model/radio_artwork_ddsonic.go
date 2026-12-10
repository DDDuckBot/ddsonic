package model

// ddsonic: practical radio artwork in Track Info (#38; revised priority of
// Pretty Good Duck, owner decision in issue 38 comment 7586140715). For the
// live station playing now, Track Info shows, best first:
//
//  1. the cover of the album a definitive identity names: a release or
//     release-group ID the station's report named, confirmed by
//     MusicBrainz (radio_album_cover_ddsonic.go), with metadata_enrichment
//     on;
//  2. the image the station's own metadata names for the song it is
//     playing (player.BroadcasterArtwork), taken only with an admitted
//     title (admitStreamTitle: the start the UI asked for last, succeeded,
//     its installed pipeline), so it never outlives its song or lands on
//     another station's. An image that is the station's own favicon is
//     the station's artwork, not the song's, and does not count here;
//  3. a confidently matched album's representative cover: the album the
//     station named, or the representative album of the recording Track
//     Info's lookup identified by artist and title, with
//     metadata_enrichment on;
//  4. the station's favicon from the Radio Browser directory, looked up
//     (SetStationFavicons) only for the station playing now while Track
//     Info shows it, once per station;
//  5. nothing.
//
// 2 and 4 need the artwork setting alone; every tier needs it. Both are guarded Refs
// (artwork.GuardedURLRef): fetched only through the artwork guard, from
// any public host, every hop checked. An image refused, missing or not
// decodable is remembered as none (handleArtworkMsg) and the next
// candidate shows. Images are kept under their key and shown only while
// the selected track's candidate still has that key, so a load finishing
// late shows nowhere else.

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/applog"
	"github.com/bjarneo/cliamp/artwork"
	"github.com/bjarneo/cliamp/playlist"
)

// faviconLookupTimeout bounds one directory favicon lookup.
const faviconLookupTimeout = 5 * time.Second

// SetStationFavicons wires in the directory favicon lookup: for a live
// station's track, the http(s) image address its directory entry gives,
// or "" for none. It is asked off the UI goroutine.
func (m *Model) SetStationFavicons(lookup func(context.Context, playlist.Track) (string, error)) {
	m.lib.favicons = lookup
}

// broadcasterArtRef is the image the station named for its current song,
// as Track Info's first candidate for track, or the zero Ref unless track
// is the live station playing now with an admitted title naming one.
func (m Model) broadcasterArtRef(track playlist.Track) artwork.Ref {
	if !track.IsLive() || !m.playingTrackActive || m.playingTrack.Path != track.Path || m.liveStationPlaying() != track.Path {
		return artwork.Ref{}
	}
	t, ok := m.admitStreamTitle()
	if !ok {
		return artwork.Ref{}
	}
	ref := artwork.GuardedURLRef(t.artwork.URL)
	if m.broadcasterNamesStation(track, ref) {
		return artwork.Ref{} // the station's logo: shown as the station's artwork
	}
	return ref
}

// broadcasterNamesStation reports whether ref, the broadcaster's image for
// track's song, is the station artwork known for track: a station logo,
// not current-track artwork. Only an exact match counts; nothing is fetched
// or compared to tell other images apart.
func (m Model) broadcasterNamesStation(track playlist.Track, ref artwork.Ref) bool {
	a := m.lib.art
	if a == nil || ref.IsZero() {
		return false
	}
	station, ok := a.stations[track.Path]
	return ok && station.Key == ref.Key
}

// stationArtRef is the station artwork for track: its favicon, known for
// it, while it is the live station playing now; else the zero Ref.
func (m Model) stationArtRef(track playlist.Track) artwork.Ref {
	a := m.lib.art
	if a == nil || !track.IsLive() || m.liveStationPlaying() != track.Path {
		return artwork.Ref{}
	}
	return a.stations[track.Path]
}

// stationFaviconCmd looks up the favicon of the station Track Info shows,
// when it is the live station playing now and its favicon is neither known
// nor being looked up; else nil.
func (m *Model) stationFaviconCmd() tea.Cmd {
	a, lookup := m.lib.art, m.lib.favicons
	if a == nil || lookup == nil || !m.showInfo || m.lib.details != nil || m.quitting {
		return nil
	}
	track := m.selectedMetadataTrack()
	if !track.IsLive() || track.Path == "" || m.liveStationPlaying() != track.Path {
		return nil
	}
	if _, known := a.stations[track.Path]; known || a.faviconAsked[track.Path] {
		return nil
	}
	if a.faviconAsked == nil {
		a.faviconAsked = map[string]bool{}
	}
	a.faviconAsked[track.Path] = true
	parent := m.libContext()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, faviconLookupTimeout)
		defer cancel()
		u, err := lookup(ctx, track)
		if err != nil {
			applog.Info("station favicon: %v", err) // none for this session
			u = ""
		}
		return stationArtworkMsg{station: track.Path, url: u}
	}
}

// setStation records station's artwork, url as a guarded Ref; none (the
// zero Ref) is recorded too, so it is not looked up again. At most
// artMissSize stations are remembered.
func (a *libArt) setStation(station, url string) {
	delete(a.faviconAsked, station)
	if _, known := a.stations[station]; !known && len(a.stations) >= artMissSize {
		a.stations = nil // forgotten: looked up again when played
	}
	if a.stations == nil {
		a.stations = map[string]artwork.Ref{}
	}
	a.stations[station] = artwork.GuardedURLRef(url)
}
