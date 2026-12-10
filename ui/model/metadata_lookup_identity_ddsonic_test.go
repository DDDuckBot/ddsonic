package model

// ddsonic: the radio metadata lookup follows a song's title identity, not
// every observation of it (Cover Duck, #38, review N1/N2). Artwork, and an
// album first named for a title already looked up, are observed without a
// new lookup or a blank in Track Info; a replaced or withdrawn album, a new
// title, A→B→A and a new start are new identities whose earlier answers are
// refused. The lookup's query stays the station's artist and title.
// Loopback fake MusicBrainz (fxService); no live provider.

import (
	"strings"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/player"
	"github.com/bjarneo/cliamp/playlist"
)

var lookupArt = player.BroadcasterArtwork{URL: "https://art.invalid/broadcaster/0002.jpg", Field: player.ArtworkFieldICYAmg}

// observe has pipeline publish one observation and the model look at it.
func observe(m Model, engine *playbackFakeEngine, s playlist.Track, pipeline, rev, titleRev uint64, title, album string, art player.BroadcasterArtwork) Model {
	e := installed(pipeline, m.requests.stream, s.Path, rev, title)
	e.TitleRevision, e.Album, e.Artwork = titleRev, album, art
	engine.titleEvidence = e
	return update(m, nudge{})
}

// stays checks that, after a moment, fx has had exactly n requests and
// cancelled none.
func (f *fxService) stays(t *testing.T, n int, when string) {
	t.Helper()
	time.Sleep(100 * time.Millisecond)
	f.mu.Lock()
	hits, cancels := len(f.queries), f.cancels
	f.mu.Unlock()
	if hits != n || cancels != 0 {
		t.Fatalf("%s: %d requests, %d cancelled; want %d and none", when, hits, cancels, n)
	}
}

const shownRecording = "MusicBrainz recording: Example Song"

// Artwork named, withdrawn and named again, and an album first named, for
// the song being looked up: one request, never cancelled, and its answer
// shows throughout.
func TestLookupObservationsOfTheSameSongKeepTheLookup(t *testing.T) {
	fx := newFxService(t)
	fx.held()
	m, engine, in, s := radioLookup(t, fx)
	m = update(m, nudge{})
	fx.waitHits(t, 1)

	m = observe(m, engine, s, 1, 2, 1, songA, "", lookupArt)
	m = observe(m, engine, s, 1, 3, 1, songA, "Example Album", lookupArt)
	fx.stays(t, 1, "artwork and a first album while in flight")

	fx.release()
	m = update(m, in.next(t))
	if got := infoText(m); !strings.Contains(got, shownRecording) {
		t.Fatalf("the answer for the song does not show:\n%s", got)
	}
	for i, o := range []struct {
		rev uint64
		art player.BroadcasterArtwork
	}{{4, player.BroadcasterArtwork{}}, {5, lookupArt}, {6, player.BroadcasterArtwork{}}} {
		m = observe(m, engine, s, 1, o.rev, 1, songA, "Example Album", o.art)
		if got := infoText(m); !strings.Contains(got, shownRecording) {
			t.Fatalf("observation %d blanked Track Info:\n%s", i, got)
		}
	}
	fx.stays(t, 1, "artwork changes after the answer")
	in.none(t, "artwork changes after the answer")
	if hits := fx.hits(); strings.Contains(hits[0], "Example Album") {
		t.Errorf("the album was sent: %q", hits)
	}
}

// A replaced album under the same title is a new identity: the answer kept
// for the old album no longer shows, a late one is refused, and the song is
// looked up again; withdrawing the album is too. The query is the same
// artist and title, so the Session's cache answers without a request.
func TestLookupReplacedAlbumRejectsTheOldAnswer(t *testing.T) {
	fx := newFxService(t)
	fx.held()
	m, engine, in, s := radioLookup(t, fx)
	m = observe(m, engine, s, 1, 1, 1, songA, "Album X", player.BroadcasterArtwork{})
	fx.waitHits(t, 1)
	fx.release()
	m = update(m, in.next(t))
	if got := infoText(m); !strings.Contains(got, shownRecording) {
		t.Fatalf("album X's answer does not show:\n%s", got)
	}

	m = observe(m, engine, s, 1, 2, 2, songA, "Album Y", player.BroadcasterArtwork{})
	if got := infoText(m); strings.Contains(got, "MusicBrainz") {
		t.Fatalf("album X's answer shows for album Y:\n%s", got)
	}
	late := in.next(t) // album Y's answer, not yet handled

	m = observe(m, engine, s, 1, 3, 3, songA, "", player.BroadcasterArtwork{}) // withdrawn
	current := in.next(t)
	m = update(m, late)
	if got := infoText(m); strings.Contains(got, "MusicBrainz") {
		t.Fatalf("album Y's late answer shows after the album was withdrawn:\n%s", got)
	}
	m = update(m, current)
	if got := infoText(m); !strings.Contains(got, shownRecording) {
		t.Errorf("the current answer does not show:\n%s", got)
	}
	fx.stays(t, 1, "album changes of a song already answered")
}

// One stream reporting the same song both ways (N2): its observed revision
// keeps moving while the title identity does not. One request.
func TestLookupDuplicateTitleFeedSendsOneRequest(t *testing.T) {
	fx := newFxService(t)
	fx.held()
	m, engine, in, s := radioLookup(t, fx)
	m = update(m, nudge{})
	fx.waitHits(t, 1)
	for rev := uint64(2); rev < 40; rev++ {
		art, album := lookupArt, "Example Album"
		if rev%2 == 0 {
			art = player.BroadcasterArtwork{}
		}
		m = observe(m, engine, s, 1, rev, 1, songA, album, art)
	}
	fx.stays(t, 1, "an alternating feed")
	fx.release()
	m = update(m, in.next(t))
	if got := infoText(m); !strings.Contains(got, shownRecording) {
		t.Errorf("the answer does not show:\n%s", got)
	}
}

// A→B→A with the same album and artwork on A both times: the second A is
// a new identity, and the first A's late answer is refused.
func TestLookupABAWithArtworkAndAlbum(t *testing.T) {
	fx := newFxService(t)
	fx.held()
	m, engine, in, s := radioLookup(t, fx)
	m = observe(m, engine, s, 1, 1, 1, songA, "Example Album", lookupArt)
	fx.waitHits(t, 1)
	fx.release()
	firstA := in.next(t)

	m = observe(m, engine, s, 1, 2, 2, songB, "", player.BroadcasterArtwork{})
	fx.waitHits(t, 2)
	fx.release()
	b := in.next(t)

	m = observe(m, engine, s, 1, 3, 3, songA, "Example Album", lookupArt)
	fx.waitHits(t, 3)
	m = update(m, firstA)
	m = update(m, b)
	if got := infoText(m); strings.Contains(got, "MusicBrainz") {
		t.Fatalf("an earlier answer shows for the second A:\n%s", got)
	}
	fx.release()
	m = update(m, in.next(t))
	if got := infoText(m); !strings.Contains(got, shownRecording) {
		t.Errorf("the second A's answer does not show:\n%s", got)
	}
}

// A new start of the same station, with the same title, album and artwork,
// resets the playback generation: a new lookup, the earlier one refused.
func TestLookupRestartWithTheSameMetadataIsANewPlayback(t *testing.T) {
	fx := newFxService(t)
	fx.held()
	m, engine, in, s := radioLookup(t, fx)
	m = observe(m, engine, s, 1, 1, 1, songA, "Example Album", lookupArt)
	fx.waitHits(t, 1)
	fx.release()
	old := in.next(t)

	m = playingStation(t, m, engine, s, 2, songA)
	m = observe(m, engine, s, 2, 1, 1, songA, "Example Album", lookupArt)
	fx.waitHits(t, 2)
	m = update(m, old)
	if got := infoText(m); strings.Contains(got, "MusicBrainz") {
		t.Fatalf("the earlier start's answer shows:\n%s", got)
	}
	fx.release()
	m = update(m, in.next(t))
	if got := infoText(m); !strings.Contains(got, shownRecording) {
		t.Errorf("the restart's answer does not show:\n%s", got)
	}
}
