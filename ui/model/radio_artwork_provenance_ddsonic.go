package model

// ddsonic: where a station's Track Info artwork comes from, for the debug
// log (Pretty Good Duck, #38). While Track Info shows the live station
// playing now, one line names the source of the artwork it selected, as
// "loading" until the image is held and "showing" once it is, and why each
// better source did not show. It is logged when that
// changes, never per render, and carries no address, key, identifier or
// title: only fixed words.

import (
	"slices"
	"strings"

	"github.com/bjarneo/cliamp/applog"
	"github.com/bjarneo/cliamp/artwork"
	"github.com/bjarneo/cliamp/internal/musicbrainz"
	"github.com/bjarneo/cliamp/playlist"
)

// artProvenanceLog writes a provenance line; tests replace it.
var artProvenanceLog = func(line string) { applog.Debug("%s", line) }

// lookupFailureLog writes a lookup or radio artwork failure line, in fixed
// words (musicbrainz.FailureCategory, radioArtFailure); tests replace it.
var lookupFailureLog = func(line string) { applog.Info("%s", line) }

// radioArtFailure names a radio artwork load failure in fixed words, never
// with the image's address.
func radioArtFailure(err error) string {
	if c := musicbrainz.FailureCategory(err); c != "lookup failure" {
		return c
	}
	return "retrieval failure"
}

// Provenance sources, best first.
const (
	provDefinitive  = "definitively identified album artwork"
	provBroadcaster = "broadcaster-supplied current-track artwork"
	provMatched     = "independently matched representative album artwork"
	provStation     = "station artwork"
	provNone        = "no eligible artwork"
)

// artProvenanceSync logs the provenance when it changes while Track Info
// shows the station playing now, and forgets it otherwise, so the next
// showing logs again. Update calls it after every message.
func (m *Model) artProvenanceSync() {
	a := m.lib.art
	if a == nil {
		return
	}
	line := m.radioArtProvenance()
	if line != "" && line != a.provenance {
		artProvenanceLog(line)
	}
	a.provenance = line
}

// radioArtProvenance is the provenance line for what Track Info shows for
// the station playing now, or "" when it shows no such station.
func (m Model) radioArtProvenance() string {
	a := m.lib.art
	track := m.selectedMetadataTrack()
	if a == nil || !m.showInfo || m.lib.details != nil || !track.IsLive() || track.Path == "" || m.liveStationPlaying() != track.Path {
		return ""
	}
	shown := m.libArtRef()
	var album artwork.Ref
	definitive := false
	if m.lib.enrich {
		album, definitive = m.albumCoverRef(track)
	}
	var notes []string
	note := func(stage, why string) {
		if why != "" {
			notes = append(notes, stage+": "+why)
		}
	}
	source := provNone

	// 1. A definitive album.
	switch al := m.albumFollowed(track); {
	case !m.lib.enrich:
		note("definitive album", "Metadata Enrichment off")
	case al == nil:
	case definitive && !shown.IsZero() && shown.Key == album.Key:
		source = provDefinitive
	case al.stage == albumMatched && al.doneQ != (musicbrainz.Query{}):
		note("definitive album", al.skipped)
	case al.stage == albumMatched:
		note("definitive album", "no usable album identity")
	case definitive:
		note("definitive album", a.refWhy(album))
	case al.q != (musicbrainz.Query{}):
		note("definitive album", "pending")
	}

	// 2. The broadcaster's image.
	if source == provNone {
		ahead, ok := m.libArtAhead(track)
		switch {
		case ok && shown.Key == ahead.Key:
			source = provBroadcaster
		default:
			raw := m.broadcasterRaw(track)
			switch {
			case raw.IsZero():
				note("broadcaster", "no recognized artwork field")
			case m.broadcasterNamesStation(track, raw):
				note("broadcaster", "station artwork")
			default:
				note("broadcaster", a.refWhy(raw))
			}
		}
	}

	// 3. A matched album.
	if source == provNone {
		al := m.albumFollowed(track)
		switch {
		case !m.lib.enrich:
			note("album match", "Metadata Enrichment off")
		case !definitive && !album.IsZero() && shown.Key == album.Key:
			source = provMatched
		case al == nil:
		case al.stage != albumMatched:
			note("album match", "pending")
		case al.q == (musicbrainz.Query{}):
			note("album match", m.matchUnavailable(al))
		case !al.answered:
			note("album match", "pending")
		case al.group == nil:
			note("album match", reasonText(al.reason))
		default:
			note("album match", a.refWhy(album))
		}
	}

	// 4. The station's artwork.
	if source == provNone {
		if station := m.stationArtRef(track); !station.IsZero() && shown.Key == station.Key {
			source = provStation
		} else if station.IsZero() {
			note("station", "no artwork")
		} else {
			note("station", a.refWhy(station))
		}
	}
	line := "radio artwork: " + source
	if source != provNone {
		state := "showing "
		if a.images[shown.Key] == nil {
			state = "loading " // selected, not yet held
		}
		line = "radio artwork: " + state + source
	}
	if len(notes) > 0 {
		line += " (" + strings.Join(notes, "; ") + ")"
	}
	return line
}

// albumFollowed is the album state when it follows track's song, else nil.
func (m Model) albumFollowed(track playlist.Track) *albumState {
	st := m.lib.lookup
	if st == nil || st.album == nil || st.album.want.path != track.Path {
		return nil
	}
	return st.album
}

// broadcasterRaw is the broadcaster's image for track's song, as named,
// before the station's own logo is told apart.
func (m Model) broadcasterRaw(track playlist.Track) artwork.Ref {
	if !track.IsLive() || !m.playingTrackActive || m.playingTrack.Path != track.Path || m.liveStationPlaying() != track.Path {
		return artwork.Ref{}
	}
	t, ok := m.admitStreamTitle()
	if !ok {
		return artwork.Ref{}
	}
	return artwork.GuardedURLRef(t.artwork.URL)
}

// matchUnavailable is why the matched stage has no query for its song.
func (m Model) matchUnavailable(al *albumState) string {
	rep := m.lib.lookup.rep
	switch {
	case rep.title != al.want.title:
		return "pending"
	case rep.id == "":
		return reasonText(rep.reason)
	}
	return "no usable album identity"
}

// refWhy is why ref, a candidate that does not show, does not: known to
// have none, failed for now, or still loading.
func (a *libArt) refWhy(ref artwork.Ref) string {
	switch {
	case ref.IsZero():
		return ""
	case slices.Contains(a.missing, ref.Key):
		return a.whyMissing(ref.Key)
	case slices.Contains(a.failed, ref.Key):
		return "retrieval failure"
	}
	return "loading"
}

// reasonText is a MusicBrainz reason in the provenance's words.
func reasonText(r musicbrainz.Reason) string {
	switch r {
	case musicbrainz.ReasonAmbiguous, musicbrainz.ReasonReleaseAmbiguous, musicbrainz.ReasonVersionConflict:
		return "ambiguous recording or album"
	case musicbrainz.ReasonSearchIncomplete, musicbrainz.ReasonReleaseIncomplete:
		return "incomplete results"
	case musicbrainz.ReasonNotFound, musicbrainz.ReasonStale, musicbrainz.ReasonInvalidID, musicbrainz.ReasonUnassociated:
		return "album identity not confirmed"
	case musicbrainz.ReasonSourceDisabled:
		return "source disabled"
	}
	return "no usable album identity"
}

// isRadioArtKey reports whether key is a radio source's artwork: a guarded
// image (the broadcaster's or the station's) or a station album cover.
func isRadioArtKey(key string) bool {
	return strings.HasPrefix(key, "guarded:") || strings.HasPrefix(key, albumKeyPrefix)
}
