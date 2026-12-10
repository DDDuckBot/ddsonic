package model

// ddsonic: the revised radio artwork priority (Pretty Good Duck, #38,
// owner decision of issue 38 comment 7586140715): for the live station
// playing now, Track Info shows, best first,
//
//  1. the cover of the album a definitive identity names (a chained Ogg
//     MusicBrainz release or release-group ID the service confirms);
//  2. the image the broadcaster names for its current song;
//  3. a confidently matched album's representative cover: the album the
//     station named, or the representative album of the one recording
//     Track Info's lookup identified by artist and title;
//  4. the station's artwork;
//  5. nothing.
//
// 1 and 3 need metadata_enrichment; every tier needs the artwork setting.
// Loopback fakes only (fxService, fxAlbum); nothing reaches a real host.

import (
	"errors"
	"image"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/player"
	"github.com/bjarneo/cliamp/playlist"
)

var nowArt = player.BroadcasterArtwork{URL: "https://art.example.invalid/now/0001.jpg", Field: player.ArtworkFieldICYAmg}

// observeID has pipeline publish one observation naming an album identity,
// and delivers what the model does about it.
func observeID(t *testing.T, m Model, engine *playbackFakeEngine, s playlist.Track, pipeline, rev, titleRev uint64, title string, id player.AlbumID, art player.BroadcasterArtwork) Model {
	t.Helper()
	e := installed(pipeline, m.requests.stream, s.Path, rev, title)
	e.TitleRevision, e.AlbumID, e.Artwork = titleRev, id, art
	engine.titleEvidence = e
	m, _ = send(t, m, nudge{})
	return m
}

// priorityStation is station S playing songA as pipeline 1, with the text
// lookup on fx (its answers in lookups), the album cover on fa (its answers
// in albums), artwork drawn by art with the station's logo permitted, and
// enrichment as on says. Nothing is observed yet; Track Info is closed.
func priorityStation(t *testing.T, fx *fxService, fa *fxAlbum, art *fakeArt, on bool) (m Model, engine *playbackFakeEngine, lookups, albums inbox, s playlist.Track) {
	t.Helper()
	s = synthStation("s")
	m, engine, lookups = lookupModel(t, fx.client(t), on, s)
	albums = make(inbox, 16)
	c := fa.client(t)
	if err := m.SetRadioAlbumCover(c.AlbumResolver(), c.ReleaseGroupFrontCover, albums.send); err != nil {
		t.Fatal(err)
	}
	m.SetArtwork(art.load)
	m = resized(t, m, 120, 40)
	m = playingStation(t, m, engine, s, 1, songA)
	m, _ = send(t, m, stationArtworkMsg{station: s.Path, url: stationLogo})
	return m, engine, lookups, albums, s
}

// settle delivers what the artwork loads send, until Track Info's artwork
// stops changing.
func settle(t *testing.T, m Model) Model {
	t.Helper()
	for range 5 {
		m, _ = send(t, m, nudge{})
	}
	return m
}

// A definitive album identity comes before the broadcaster's artwork: it
// is asked for even though the broadcaster named an image, and its cover
// replaces the broadcaster's once confirmed. Only the release-group lookup
// and its front are sent: no search.
func TestRadioDefinitiveAlbumBeatsBroadcasterArtwork(t *testing.T) {
	fx, fa := newFxService(t), newFxAlbum(t)
	fa.cover = fxCoverPNG(t)
	art := &fakeArt{have: map[string]bool{stationLogo: true, nowArt.URL: true}}
	m, engine, _, albums, s := priorityStation(t, fx, fa, art, true)
	m = observeID(t, m, engine, s, 1, 1, 1, songA, player.AlbumID{ReleaseGroup: fxGroup}, nowArt)
	m = openInfo(t, m)
	if key := shown(m); key != nowArt.URL {
		t.Fatalf("while the album is confirmed Track Info shows %q, want the broadcaster's image", key)
	}
	m, _ = send(t, m, albums.next(t))
	m = settle(t, m)
	if got := shownSize(m); got != (image.Point{40, 30}) {
		t.Fatalf("Track Info shows %v (%q), want the definitive album's 40×30 front", got, shown(m))
	}
	want := []string{"/ws/2/release-group/" + fxGroup + "?", "/caa/release-group/" + fxGroup + "/front-500?"}
	if got := fa.hits(); !slices.Equal(got, want) {
		t.Errorf("album requests %q, want %q", got, want)
	}
}

// A definitive album without a cover, or not confirmed, falls back to the
// broadcaster's image; nothing further is asked while it shows.
func TestRadioDefinitiveAlbumFailureFallsBackToBroadcaster(t *testing.T) {
	for _, tc := range []struct {
		name  string
		id    player.AlbumID
		cover []byte
		reqs  []string
	}{
		{"no front cover", player.AlbumID{ReleaseGroup: fxGroup}, nil,
			[]string{"/ws/2/release-group/" + fxGroup + "?", "/caa/release-group/" + fxGroup + "/front-500?"}},
		{"identity not confirmed", player.AlbumID{ReleaseGroup: "a0000000-0000-4000-8000-0000000000ff"}, []byte("unused"),
			[]string{"/ws/2/release-group/a0000000-0000-4000-8000-0000000000ff?"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx, fa := newFxService(t), newFxAlbum(t)
			if tc.cover != nil {
				fa.cover = fxCoverPNG(t)
			}
			art := &fakeArt{have: map[string]bool{stationLogo: true, nowArt.URL: true}}
			m, engine, _, albums, s := priorityStation(t, fx, fa, art, true)
			m = observeID(t, m, engine, s, 1, 1, 1, songA, tc.id, nowArt)
			m = openInfo(t, m)
			m, _ = send(t, m, albums.next(t))
			m = settle(t, m)
			if key := shown(m); key != nowArt.URL {
				t.Fatalf("Track Info shows %q, want the broadcaster's image", key)
			}
			albums.none(t, "after the fallback")
			if got := fa.hits(); !slices.Equal(got, tc.reqs) {
				t.Errorf("album requests %q, want %q", got, tc.reqs)
			}
		})
	}
}

// With artist and title alone, the recording Track Info's lookup already
// identified names its representative album: one release browse, then the
// front. The recording search is not sent again.
func TestRadioArtistTitleRepresentativeAlbum(t *testing.T) {
	fx, fa := newFxService(t), newFxAlbum(t)
	fa.cover = fxCoverPNG(t)
	m, engine, lookups, albums, s := priorityStation(t, fx, fa, logoArt(), true)
	m = observeID(t, m, engine, s, 1, 1, 1, songA, player.AlbumID{}, player.BroadcasterArtwork{})
	m = openInfo(t, m)
	if key := shown(m); key != stationLogo {
		t.Fatalf("before the lookup answers Track Info shows %q, want the station's logo", key)
	}
	if n := len(fa.hits()); n != 0 {
		t.Fatalf("album requests before the lookup answered: %q", fa.hits())
	}
	m, _ = send(t, m, lookups.next(t))
	m, _ = send(t, m, albums.next(t))
	m = settle(t, m)
	if got := shownSize(m); got != (image.Point{40, 30}) {
		t.Fatalf("Track Info shows %v (%q), want the representative album's 40×30 front", got, shown(m))
	}
	want := []string{"/ws/2/release?recording=" + fxRecording, "/caa/release-group/" + fxGroup + "/front-500?"}
	if got := fa.hits(); !slices.Equal(got, want) {
		t.Errorf("album requests %q, want %q", got, want)
	}
	if n := len(fx.hits()); n != 1 {
		t.Errorf("recording searches %q, want the lookup's one", fx.hits())
	}
}

// Ambiguous recordings name no album: nothing is browsed and the station's
// logo shows.
func TestRadioArtistTitleAmbiguousShowsStation(t *testing.T) {
	fx, fa := newFxService(t), newFxAlbum(t)
	fa.cover = fxCoverPNG(t)
	m, engine, lookups, albums, s := priorityStation(t, fx, fa, logoArt(), true)
	m = observeID(t, m, engine, s, 1, 1, 1, "The Example Band - Twin Song", player.AlbumID{}, player.BroadcasterArtwork{})
	m = openInfo(t, m)
	m, _ = send(t, m, lookups.next(t))
	albums.none(t, "ambiguous recordings")
	if key := shown(m); key != stationLogo {
		t.Errorf("Track Info shows %q, want the station's logo", key)
	}
	if hits := fa.hits(); len(hits) != 0 {
		t.Errorf("album requests %q", hits)
	}
}

// The broadcaster naming the station's own logo is station artwork, not
// the song's: a matched album comes before it.
func TestRadioBroadcasterStationLogoYieldsToMatchedAlbum(t *testing.T) {
	fx, fa := newFxService(t), newFxAlbum(t)
	fa.cover = fxCoverPNG(t)
	m, engine, lookups, albums, s := priorityStation(t, fx, fa, logoArt(), true)
	logo := player.BroadcasterArtwork{URL: stationLogo, Field: player.ArtworkFieldICYAmg}
	m = observeID(t, m, engine, s, 1, 1, 1, songA, player.AlbumID{}, logo)
	m = openInfo(t, m)
	m, _ = send(t, m, lookups.next(t))
	m, _ = send(t, m, albums.next(t))
	m = settle(t, m)
	if got := shownSize(m); got != (image.Point{40, 30}) {
		t.Fatalf("Track Info shows %v (%q), want the matched album's front", got, shown(m))
	}
}

// Metadata Enrichment off: nothing is identified, even with a definitive
// identity; the broadcaster's image shows with the artwork setting alone.
func TestRadioDefinitiveAlbumNeedsEnrichment(t *testing.T) {
	fx, fa := newFxService(t), newFxAlbum(t)
	fa.cover = fxCoverPNG(t)
	art := &fakeArt{have: map[string]bool{stationLogo: true, nowArt.URL: true}}
	m, engine, _, albums, s := priorityStation(t, fx, fa, art, false)
	m = observeID(t, m, engine, s, 1, 1, 1, songA, player.AlbumID{ReleaseGroup: fxGroup}, nowArt)
	m = openInfo(t, m)
	albums.none(t, "enrichment off")
	if key := shown(m); key != nowArt.URL {
		t.Errorf("Track Info shows %q, want the broadcaster's image", key)
	}
	if hits := fa.hits(); len(hits) != 0 {
		t.Errorf("album requests %q", hits)
	}
}

// The next song drops the last song's definitive answer: it arrives too
// late to show, and the next song's own evidence decides.
func TestRadioDefinitiveAlbumStaleAnswerRefused(t *testing.T) {
	fx, fa := newFxService(t), newFxAlbum(t)
	fa.cover = fxCoverPNG(t)
	fa.held()
	art := &fakeArt{have: map[string]bool{stationLogo: true, nowArt.URL: true}}
	m, engine, _, albums, s := priorityStation(t, fx, fa, art, true)
	m = observeID(t, m, engine, s, 1, 1, 1, songA, player.AlbumID{ReleaseGroup: fxGroup}, nowArt)
	m = openInfo(t, m)
	fa.waitHits(t, "/ws/2/release-group/", 1)
	m = observeID(t, m, engine, s, 1, 2, 2, songB, player.AlbumID{}, player.BroadcasterArtwork{})
	fa.waitCancelled(t, 1)
	m = settle(t, m)
	if key := shown(m); key != stationLogo {
		t.Errorf("next song: Track Info shows %q, want the station's logo", key)
	}
	select {
	case msg := <-albums:
		m, _ = send(t, m, msg)
		if strings.HasPrefix(shown(m), albumKeyPrefix) {
			t.Errorf("the last song's album shows: %q", shown(m))
		}
	case <-time.After(50 * time.Millisecond):
	}
}

// Provenance is logged once per change of what Track Info shows for the
// station, naming the source and why better ones did not show, and never
// an address.
func TestRadioArtworkProvenanceLogged(t *testing.T) {
	var logged []string
	prev := artProvenanceLog
	artProvenanceLog = func(s string) { logged = append(logged, s) }
	t.Cleanup(func() { artProvenanceLog = prev })

	fx, fa := newFxService(t), newFxAlbum(t)
	art := &fakeArt{have: map[string]bool{stationLogo: true, nowArt.URL: true}}
	m, engine, _, albums, s := priorityStation(t, fx, fa, art, true)
	m = observeID(t, m, engine, s, 1, 1, 1, songA, player.AlbumID{ReleaseGroup: fxGroup}, nowArt)
	if len(logged) != 0 {
		t.Fatalf("logged with Track Info closed: %q", logged)
	}
	m = openInfo(t, m)
	m, _ = send(t, m, albums.next(t))
	m = settle(t, m)
	for range 3 {
		m, _ = send(t, m, nudge{})
		_ = m.View()
	}
	if len(logged) == 0 {
		t.Fatal("nothing logged")
	}
	last := logged[len(logged)-1]
	for _, want := range []string{"radio artwork: showing broadcaster-supplied current-track artwork", "definitive album: no available cover"} {
		if !strings.Contains(last, want) {
			t.Errorf("last provenance %q lacks %q", last, want)
		}
	}
	for i, l := range logged {
		if strings.Contains(l, "://") || strings.Contains(l, "example") || strings.Contains(l, fxGroup) {
			t.Errorf("provenance carries an address or identifier: %q", l)
		}
		if i > 0 && l == logged[i-1] {
			t.Errorf("logged twice in a row: %q", l)
		}
	}

	// The selected image is reported loading until it is held, then
	// showing: selection and display are told apart (review F2).
	loadingAt, showingAt := -1, -1
	for i, l := range logged {
		if strings.HasPrefix(l, "radio artwork: loading "+provBroadcaster) && loadingAt < 0 {
			loadingAt = i
		}
		if strings.HasPrefix(l, "radio artwork: showing "+provBroadcaster) {
			showingAt = i
		}
	}
	if loadingAt < 0 || showingAt < loadingAt {
		t.Errorf("want the broadcaster's image loading, then showing: %q", logged)
	}

	m = observeID(t, m, engine, s, 1, 2, 2, songB, player.AlbumID{}, player.BroadcasterArtwork{})
	settle(t, m) // delivers the station logo's load; only the log is checked
	if last := logged[len(logged)-1]; !strings.HasPrefix(last, "radio artwork: showing "+provStation) {
		t.Errorf("next song: %q, want the station artwork showing", last)
	}
}

// A failed album lookup is logged as a fixed category, never with the
// request it sent (review: raw lookup errors).
func TestRadioLookupFailureLoggedAsCategory(t *testing.T) {
	var logged []string
	prev := lookupFailureLog
	lookupFailureLog = func(s string) { logged = append(logged, s) }
	t.Cleanup(func() { lookupFailureLog = prev })

	fx, fa := newFxService(t), newFxAlbum(t)
	fa.mbStatus = http.StatusServiceUnavailable
	art := &fakeArt{have: map[string]bool{stationLogo: true}}
	m, engine, _, albums, s := priorityStation(t, fx, fa, art, true)
	m = observeID(t, m, engine, s, 1, 1, 1, songA, player.AlbumID{ReleaseGroup: fxGroup}, player.BroadcasterArtwork{})
	m = openInfo(t, m)
	m, _ = send(t, m, albums.next(t))
	if !slices.Contains(logged, "album lookup: service throttled or unavailable") {
		t.Fatalf("logged %q", logged)
	}
	for _, l := range logged {
		if strings.Contains(l, "://") || strings.Contains(l, fxGroup) || strings.Contains(l, "Example") {
			t.Errorf("failure line carries request data: %q", l)
		}
	}
	if key := shown(m); key != stationLogo {
		t.Errorf("Track Info shows %q, want the station's logo", key)
	}
}

// A radio image that fails to load is logged as a fixed category, never
// with its address, and the next candidate shows.
func TestRadioArtworkFailureLoggedAsCategory(t *testing.T) {
	var logged []string
	prev := lookupFailureLog
	lookupFailureLog = func(s string) { logged = append(logged, s) }
	t.Cleanup(func() { lookupFailureLog = prev })

	fx, fa := newFxService(t), newFxAlbum(t)
	art := &fakeArt{have: map[string]bool{stationLogo: true}, errs: map[string]error{
		nowArt.URL: &url.Error{Op: "Get", URL: nowArt.URL, Err: errors.New("connection refused")},
	}}
	m, engine, _, _, s := priorityStation(t, fx, fa, art, false)
	m = observeID(t, m, engine, s, 1, 1, 1, songA, player.AlbumID{}, nowArt)
	m = openInfo(t, m)
	m = settle(t, m)
	if !slices.Equal(logged, []string{"radio artwork: network failure"}) {
		t.Fatalf("logged %q", logged)
	}
	if key := shown(m); key != stationLogo {
		t.Errorf("Track Info shows %q, want the station's logo", key)
	}
}
