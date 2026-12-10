package model

// ddsonic: a live station's representative album cover in Track Info
// (Cover Duck, #38, §§10–13). A station playing an admitted chained Ogg
// Vorbis title whose comment header named ARTIST, TITLE and ALBUM (the
// evidence player.TestChainedOggStationAlbumReachesTheEvidence shows the
// real streamer publishing) is resolved to one MusicBrainz release group,
// and its Cover Art Archive front shown, only while Track Info shows that
// station playing, with artwork and metadata enrichment on. The album
// service here is a loopback httptest fake (fxAlbum) reached by the
// production musicbrainz.Client; the guarded image transport is proven
// separately (artwork/caa_chain_ddsonic_test.go). Nothing reaches a real
// host.

import (
	"context"
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/artwork"
	"github.com/bjarneo/cliamp/internal/musicbrainz"
	"github.com/bjarneo/cliamp/player"
	"github.com/bjarneo/cliamp/playlist"
)

const (
	fxGroup      = "44444444-4444-4444-8444-444444444444"
	fxAlbumTitle = "First Light"
	stationLogo  = "https://s.example/logo.png"
	recordingArt = "https://s.example/now-playing.jpg"
)

const fxCredit = `[{"name": "The Example Band", "joinphrase": "", "artist": {"id": "33333333-3333-4333-8333-333333333333", "name": "The Example Band", "sort-name": "Example Band, The"}}]`

// fxAlbum is a loopback MusicBrainz (/ws/2) and Cover Art Archive (/caa)
// for album resolution: "First Light" by The Example Band is one album
// holding "Example Song"; "Twin Album" is two albums of that title. Its
// cover is the release group's front, or 404 when cover is nil; status,
// when set, answers every Cover Art Archive request instead.
type fxAlbum struct {
	srv   *httptest.Server
	mu    sync.Mutex
	cover []byte
	// coverGroup is the group whose front cover is served; "": fxGroup.
	coverGroup string
	status     int // answers every Cover Art Archive request when set
	// mbStatus answers every MusicBrainz request when set.
	mbStatus int
	hold     chan struct{}
	reqs     []string
	cancels  int
}

func newFxAlbum(t *testing.T) *fxAlbum {
	t.Helper()
	f := &fxAlbum{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		hit := r.URL.Path + "?" + r.URL.Query().Get("query")
		if rec := r.URL.Query().Get("recording"); rec != "" {
			hit += "recording=" + rec // a release browse
		}
		f.reqs = append(f.reqs, hit)
		hold, cover, status, mbStatus, coverGroup := f.hold, f.cover, f.status, f.mbStatus, f.coverGroup
		f.mu.Unlock()
		if coverGroup == "" {
			coverGroup = fxGroup
		}
		if mbStatus != 0 && strings.HasPrefix(r.URL.Path, "/ws/2/") {
			w.Header().Set("Retry-After", "0") // no backoff: a retry would show at once
			w.WriteHeader(mbStatus)
			return
		}
		if hold != nil && strings.HasPrefix(r.URL.Path, "/ws/2/release") {
			select {
			case <-hold:
			case <-r.Context().Done():
				f.mu.Lock()
				f.cancels++
				f.mu.Unlock()
				return
			}
		}
		q := r.URL.Query().Get("query")
		switch {
		case strings.HasPrefix(r.URL.Path, "/caa/"):
			switch {
			case status != 0:
				w.WriteHeader(status)
			case r.URL.Path == "/caa/release-group/"+coverGroup+"/front-500" && cover != nil:
				w.Header().Set("Content-Type", "image/png")
				_, _ = w.Write(cover)
			default:
				http.NotFound(w, r)
			}
		case r.URL.Path == "/ws/2/release-group/"+fxGroup: // Pretty Good Duck: a definitive identity
			fmt.Fprintf(w, `{"id": %q, "title": "First Light", "primary-type": "Album", "secondary-types": []}`, fxGroup)
		case r.URL.Path == "/ws/2/release" && r.URL.Query().Get("recording") == fxRecording: // the representative album
			fmt.Fprintf(w, `{"release-count": 2, "releases": [
			 {"id": %q, "title": "First Light", "status": "Official", "release-group": {"id": %q, "title": "First Light", "primary-type": "Album", "secondary-types": []}},
			 {"id": %q, "title": "Examples Collected", "status": "Official", "release-group": {"id": "66666666-6666-4666-8666-666666666666", "title": "Examples Collected", "primary-type": "Album", "secondary-types": ["Compilation"]}}]}`,
				fxRelease, fxGroup, fxOther)
		case r.URL.Path == "/ws/2/recording/"+fxEditionRec: // Final Feathers: a Local recording's editions
			_, _ = w.Write([]byte(fxEditionRecording))
		case strings.HasPrefix(r.URL.Path, "/ws/2/release-group/"), r.URL.Path == "/ws/2/release":
			http.NotFound(w, r)
		case r.URL.Path == "/ws/2/release-group" && strings.Contains(q, `releasegroup:"First Light"`):
			fmt.Fprintf(w, `{"count": 1, "release-groups": [{"id": %q, "title": "First Light", "primary-type": "Album", "artist-credit": %s}]}`, fxGroup, fxCredit)
		case r.URL.Path == "/ws/2/release-group" && strings.Contains(q, `releasegroup:"Twin Album"`):
			fmt.Fprintf(w, `{"count": 2, "release-groups": [
			 {"id": "a0000000-0000-4000-8000-000000000001", "title": "Twin Album", "primary-type": "Album", "artist-credit": %s},
			 {"id": "a0000000-0000-4000-8000-000000000002", "title": "Twin Album", "primary-type": "Album", "artist-credit": %s}]}`, fxCredit, fxCredit)
		case r.URL.Path == "/ws/2/recording" && strings.Contains(q, "rgid:"+fxGroup) && strings.Contains(q, "Example Song"):
			fmt.Fprintf(w, `{"count": 1, "recordings": [{"id": %q, "title": "Example Song", "artist-credit": %s,
			 "releases": [{"id": %q, "title": "First Light", "status": "Official", "release-group": {"id": %q, "title": "First Light", "primary-type": "Album"}}]}]}`,
				fxRecording, fxCredit, fxRelease, fxGroup)
		case strings.HasPrefix(r.URL.Path, "/ws/2/"):
			_, _ = w.Write([]byte(`{"count": 0, "release-groups": [], "recordings": []}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fxAlbum) hits() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.reqs...)
}

// count is the number of requests whose path starts with prefix.
func (f *fxAlbum) count(prefix string) int {
	n := 0
	for _, h := range f.hits() {
		if strings.HasPrefix(h, prefix) {
			n++
		}
	}
	return n
}

func (f *fxAlbum) held() {
	f.mu.Lock()
	f.hold = make(chan struct{}, 16)
	f.mu.Unlock()
}

func (f *fxAlbum) release() { f.hold <- struct{}{} }

func (f *fxAlbum) cancelled() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cancels
}

func (f *fxAlbum) waitCancelled(t *testing.T, n int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for f.cancelled() < n {
		if time.Now().After(deadline) {
			t.Fatalf("%d held album requests cancelled, want %d", f.cancelled(), n)
		}
		time.Sleep(time.Millisecond)
	}
}

func (f *fxAlbum) waitHits(t *testing.T, prefix string, n int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for f.count(prefix) < n {
		if time.Now().After(deadline) {
			t.Fatalf("%d %s requests, want %d: %q", f.count(prefix), prefix, n, f.hits())
		}
		time.Sleep(time.Millisecond)
	}
}

// client is the production client for f, with no spacing between requests.
func (f *fxAlbum) client(t *testing.T) *musicbrainz.Client {
	t.Helper()
	c, err := musicbrainz.New(musicbrainz.Config{
		BaseURL: f.srv.URL + "/ws/2", CoverArtBaseURL: f.srv.URL + "/caa",
		Gate: musicbrainz.NewGate(0), CoverArtGate: musicbrainz.NewGate(0),
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// albumStation is station S playing songA (pipeline 1) whose chained Ogg
// header named album, with the text lookup on fx, the album cover on fa
// (its answers in the returned inbox), artwork drawn by art (the station's
// logo is permitted), and enrichment as on says. Track Info is closed.
func albumStation(t *testing.T, fx *fxService, fa *fxAlbum, art *fakeArt, on bool, album string) (Model, *playbackFakeEngine, inbox, playlist.Track) {
	t.Helper()
	s := synthStation("s")
	m, engine, _ := lookupModel(t, fx.client(t), on, s)
	albums := make(inbox, 16)
	c := fa.client(t)
	if err := m.SetRadioAlbumCover(c.AlbumResolver(), c.ReleaseGroupFrontCover, albums.send); err != nil {
		t.Fatal(err)
	}
	if art != nil {
		m.SetArtwork(art.load)
	}
	m = resized(t, m, 120, 40)
	m = playingStation(t, m, engine, s, 1, songA)
	m = observe(m, engine, s, 1, 1, 1, songA, album, player.BroadcasterArtwork{})
	if art != nil && on {
		m, _ = send(t, m, stationArtworkMsg{station: s.Path, url: stationLogo})
	}
	return m, engine, albums, s
}

func logoArt() *fakeArt { return &fakeArt{have: map[string]bool{stationLogo: true}} }

// openInfo opens Track Info and delivers what follows.
func openInfo(t *testing.T, m Model) Model {
	t.Helper()
	m, _ = press(t, m, "i")
	return m
}

// The GUI path: Track Info shows the station playing a chained Ogg title
// with ARTIST, TITLE and ALBUM; the album is resolved to its one release
// group and that group's front, served by the Cover Art Archive, shows. Its
// requests are one album search, one track search on that album and one
// front image, all sent only once Track Info opened; the station's text
// lookup is the artist and title search it already was.
func TestRadioAlbumCoverShowsConfidentGroupFront(t *testing.T) {
	fx, fa := newFxService(t), newFxAlbum(t)
	fa.cover = fxCoverPNG(t)
	m, _, albums, _ := albumStation(t, fx, fa, logoArt(), true, fxAlbumTitle)
	time.Sleep(50 * time.Millisecond)
	if n := len(fa.hits()); n != 0 {
		t.Fatalf("%d album requests before Track Info opened: %q", n, fa.hits())
	}
	albums.none(t, "before Track Info opened")

	m = openInfo(t, m)
	if key := shown(m); key != stationLogo {
		t.Errorf("while the album resolves Track Info shows %q, want the station's logo", key)
	}
	m, _ = send(t, m, albums.next(t))
	if got := shownSize(m); got != (image.Point{40, 30}) {
		t.Fatalf("Track Info shows %v (%q), want the 40×30 group front", got, shown(m))
	}
	hits := fa.hits()
	want := []string{
		`/ws/2/release-group?releasegroup:"First Light" AND artist:"The Example Band"`,
		`/ws/2/recording?recording:"Example Song" AND artist:"The Example Band" AND rgid:` + fxGroup,
		"/caa/release-group/" + fxGroup + "/front-500?",
	}
	if strings.Join(hits, "\n") != strings.Join(want, "\n") {
		t.Errorf("album requests:\n%s\nwant:\n%s", strings.Join(hits, "\n"), strings.Join(want, "\n"))
	}
	for _, h := range fx.hits() {
		if strings.Contains(h, fxAlbumTitle) || !strings.HasPrefix(h, "/ws/2/recording?") {
			t.Errorf("the text lookup changed: %q", h)
		}
	}

	// Closed and opened again, and observed again: the same cover, from
	// memory, with nothing sent.
	m, _ = press(t, m, "i")
	m = openInfo(t, m)
	m, _ = send(t, m, nudge{})
	if got := shownSize(m); got != (image.Point{40, 30}) {
		t.Errorf("reopened: shows %v", got)
	}
	if n := len(fa.hits()); n != 3 {
		t.Errorf("reopened: %d album requests, want the 3 already sent", n)
	}
	albums.none(t, "reopened")
}

// No album art traffic without every condition: enrichment off (artwork on
// alone), artwork off or no image terminal, no ALBUM, Track Info closed, or
// Track Info showing another track.
func TestRadioAlbumCoverSendsNothingUnlessShowing(t *testing.T) {
	other := playlist.Track{Path: "/music/other.flac", Title: "Other", Artist: "Someone"}
	for _, tc := range []struct {
		name  string
		art   *fakeArt
		on    bool
		album string
		open  func(t *testing.T, m Model) Model
	}{
		{"enrichment off", logoArt(), false, fxAlbumTitle, openInfo},
		{"artwork off", nil, true, fxAlbumTitle, openInfo},
		{"no album", logoArt(), true, "", openInfo},
		{"Track Info closed", logoArt(), true, fxAlbumTitle, func(_ *testing.T, m Model) Model { return update(m, nudge{}) }},
		{"broadcaster artwork ahead", &fakeArt{have: map[string]bool{stationLogo: true, recordingArt: true}}, true, fxAlbumTitle, func(t *testing.T, m Model) Model {
			m.streamTitle = songA // the display copy RecordingArtworkMsg is matched against
			m, _ = send(t, m, RecordingArtworkMsg{Station: m.playingTrack.Path, StreamTitle: songA, URL: recordingArt})
			m = openInfo(t, m)
			if key := shown(m); key != recordingArt {
				t.Errorf("Track Info shows %q, want the broadcaster's artwork", key)
			}
			return m
		}},
		{"another track selected", logoArt(), true, fxAlbumTitle, func(t *testing.T, m Model) Model {
			m.playlist.Add(other)
			m.plCursor = 1
			return openInfo(t, m)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx, fa := newFxService(t), newFxAlbum(t)
			fa.cover = fxCoverPNG(t)
			m, _, albums, _ := albumStation(t, fx, fa, tc.art, tc.on, tc.album)
			m = tc.open(t, m)
			albums.none(t, tc.name)
			if hits := fa.hits(); len(hits) != 0 {
				t.Errorf("album requests: %q", hits)
			}
			if strings.HasPrefix(shown(m), albumKeyPrefix) {
				t.Errorf("an album cover shows: %q", shown(m))
			}
		})
	}
}

// Anything short of one confident album with a front shows the station's
// logo (or nothing), and is not asked again for the unchanged song: an
// ambiguous album sends no track search and no image request, a group
// without a front (404) and an image the guard refuses are not fetched
// again.
func TestRadioAlbumCoverFallsBackWithoutRetry(t *testing.T) {
	for _, tc := range []struct {
		name    string
		album   string
		cover   func(context.Context, *musicbrainz.VerifiedReleaseGroup) (musicbrainz.CoverImage, error)
		reqs    int // album requests sent, once
		covers  int // cover fetches, once
		noCover bool
	}{
		{name: "ambiguous album", album: "Twin Album", reqs: 1},
		{name: "no front (404)", album: fxAlbumTitle, reqs: 3, covers: 1},
		{name: "redirect refused", album: fxAlbumTitle, reqs: 2, covers: 1, cover: func(context.Context, *musicbrainz.VerifiedReleaseGroup) (musicbrainz.CoverImage, error) {
			return musicbrainz.CoverImage{}, &url.Error{Op: "Get", URL: "https://user@archive.example/x", Err: fmt.Errorf("%w: from https to http", musicbrainz.ErrRedirectRefused)}
		}},
		{name: "guard refused", album: fxAlbumTitle, reqs: 2, covers: 1, cover: func(context.Context, *musicbrainz.VerifiedReleaseGroup) (musicbrainz.CoverImage, error) {
			return musicbrainz.CoverImage{}, fmt.Errorf("fetch: %w", artwork.ErrRefused)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx, fa := newFxService(t), newFxAlbum(t)
			m, engine, albums, s := albumStation(t, fx, fa, logoArt(), true, tc.album)
			fetches := 0
			if tc.cover != nil {
				m.lib.lookup.album.cover = func(ctx context.Context, g *musicbrainz.VerifiedReleaseGroup) (musicbrainz.CoverImage, error) {
					fetches++
					return tc.cover(ctx, g)
				}
			}
			m = openInfo(t, m)
			m, _ = send(t, m, albums.next(t))
			if key := shown(m); key != stationLogo {
				t.Errorf("Track Info shows %q, want the station's logo", key)
			}
			for range 2 { // closed and opened again, the song unchanged
				m, _ = press(t, m, "i")
				m = openInfo(t, m)
				m = observe(m, engine, s, 1, 2, 1, songA, tc.album, player.BroadcasterArtwork{})
			}
			albums.none(t, "reopened")
			if n := len(fa.hits()); n != tc.reqs {
				t.Errorf("%d album requests, want %d: %q", n, tc.reqs, fa.hits())
			}
			if tc.cover != nil && fetches != tc.covers {
				t.Errorf("%d guarded fetches, want %d", fetches, tc.covers)
			}
			if key := shown(m); key != stationLogo {
				t.Errorf("reopened: Track Info shows %q, want the station's logo", key)
			}
		})
	}
}

// A service failure (503) is not remembered: the logo shows, nothing is
// asked again while Track Info stays open, and the next open asks again.
func TestRadioAlbumCoverServiceFailureRetriesAtNextOpen(t *testing.T) {
	fx, fa := newFxService(t), newFxAlbum(t)
	fa.status = http.StatusServiceUnavailable
	m, _, albums, _ := albumStation(t, fx, fa, logoArt(), true, fxAlbumTitle)
	m = openInfo(t, m)
	m, _ = send(t, m, albums.next(t))
	if key := shown(m); key != stationLogo {
		t.Errorf("Track Info shows %q, want the station's logo", key)
	}
	m, _ = send(t, m, nudge{})
	if n := fa.count("/caa/"); n != 1 {
		t.Fatalf("%d cover requests while open, want 1", n)
	}
	fa.mu.Lock()
	fa.status, fa.cover = 0, fxCoverPNG(t)
	fa.mu.Unlock()
	m, _ = press(t, m, "i")
	m = openInfo(t, m)
	if got := shownSize(m); got != (image.Point{40, 30}) || fa.count("/caa/") != 2 {
		t.Errorf("next open: shows %v after %d cover requests; want the front after 2", got, fa.count("/caa/"))
	}
	if n := fa.count("/ws/2/"); n != 2 {
		t.Errorf("%d album lookups, want the 2 of the one answer, remembered", n)
	}
}

// The album follows the playback. Observations of the same song (artwork
// named or withdrawn) while its lookup is in flight neither cancel it nor
// ask again. A→B→A refuses the first A's late answer, and the second A is
// asked anew. Once an answer for A is admitted, B→A answers A from the
// session's memory, sending nothing.
func TestRadioAlbumCoverFollowsThePlayback(t *testing.T) {
	const firstLight = "/ws/2/release-group?" + `releasegroup:"First Light"`
	fx, fa := newFxService(t), newFxAlbum(t)
	fa.cover = fxCoverPNG(t)
	fa.held()
	m, engine, albums, s := albumStation(t, fx, fa, logoArt(), true, fxAlbumTitle)
	m = openInfo(t, m)
	fa.waitHits(t, firstLight, 1)
	m = observe(m, engine, s, 1, 2, 1, songA, fxAlbumTitle, lookupArt)
	m = observe(m, engine, s, 1, 3, 1, songA, fxAlbumTitle, player.BroadcasterArtwork{})
	time.Sleep(50 * time.Millisecond)
	if n, c := fa.count("/ws/2/release-group"), fa.cancelled(); n != 1 || c != 0 {
		t.Fatalf("observations of the same song: %d album searches, %d cancelled; want 1 and none", n, c)
	}

	fa.release()
	late := albums.next(t) // the first A's answer, not yet handled
	m = observe(m, engine, s, 1, 4, 2, songB, "Other Album", player.BroadcasterArtwork{})
	fa.waitHits(t, "/ws/2/release-group", 2) // B's, held
	m = observe(m, engine, s, 1, 5, 3, songA, fxAlbumTitle, player.BroadcasterArtwork{})
	fa.waitCancelled(t, 1) // B's
	m, _ = send(t, m, late)
	if strings.HasPrefix(shown(m), albumKeyPrefix) {
		t.Fatalf("the first A's late answer shows for the second A: %q", shown(m))
	}
	fa.waitHits(t, firstLight, 2)
	fa.release()
	m, _ = send(t, m, albums.next(t))
	if got := shownSize(m); got != (image.Point{40, 30}) {
		t.Fatalf("the second A shows %v (%q), want its front", got, shown(m))
	}

	m = observe(m, engine, s, 1, 6, 4, songB, "Other Album", player.BroadcasterArtwork{})
	fa.waitHits(t, "/ws/2/release-group", 4) // B's again, held
	m = observe(m, engine, s, 1, 7, 5, songA, fxAlbumTitle, player.BroadcasterArtwork{})
	m, _ = send(t, m, albums.next(t))
	if got := shownSize(m); got != (image.Point{40, 30}) {
		t.Fatalf("the third A shows %v (%q), want its front", got, shown(m))
	}
	if n := fa.count(firstLight); n != 2 {
		t.Errorf("First Light searched %d times, want 2: the third A from memory", n)
	}
	if n := fa.count("/caa/"); n != 1 {
		t.Errorf("%d cover requests, want 1: the image kept for the album", n)
	}
}

// A late image is never kept for another album: the load started for A's
// group, arriving once Track Info shows B, is refused.
func TestRadioAlbumCoverLateImageRefused(t *testing.T) {
	fx, fa := newFxService(t), newFxAlbum(t)
	fa.cover = fxCoverPNG(t)
	m, engine, albums, s := albumStation(t, fx, fa, logoArt(), true, fxAlbumTitle)
	updated, cmd := m.Update(queueKey("i"))
	m = updated.(Model)
	m, _ = deliver(t, m, cmd)
	updated, cmd = m.Update(albums.next(t)) // the answer: the cover load starts
	m = updated.(Model)
	var late tea.Msg
	for _, msg := range msgsOf(cmd) {
		if l, ok := msg.(artworkLoadedMsg); ok && strings.HasPrefix(l.key, albumKeyPrefix) {
			late = msg
		}
	}
	if late == nil {
		t.Fatal("setup: no album cover load")
	}
	m = observe(m, engine, s, 1, 2, 2, songB, "", player.BroadcasterArtwork{})
	m, _ = send(t, m, late)
	if _, ok := m.lib.art.images[late.(artworkLoadedMsg).key]; ok || strings.HasPrefix(shown(m), albumKeyPrefix) {
		t.Errorf("A's cover was kept or shown for B: %q", shown(m))
	}
}

// Turning enrichment off cancels the album lookup in flight, forgets the
// answer and the session's memory, and shows no album cover.
func TestRadioAlbumCoverEnrichmentOffForgets(t *testing.T) {
	fx, fa := newFxService(t), newFxAlbum(t)
	fa.cover = fxCoverPNG(t)
	fa.held()
	m, _, albums, _ := albumStation(t, fx, fa, logoArt(), true, fxAlbumTitle)
	m = openInfo(t, m)
	fa.waitHits(t, "/ws/2/release-group", 1)
	m.SetMetadataEnrichment(false)
	m = update(m, nudge{})
	fa.waitCancelled(t, 1)
	albums.none(t, "opted out")
	if shown(m) != stationLogo { // the station's own artwork needs no enrichment (dispatch §11)
		t.Errorf("opted out: Track Info shows %q, want the station's artwork", shown(m))
	}
}

// A failed album lookup (MusicBrainz 503) is not remembered: the logo
// shows, nothing is asked again while Track Info stays open, and the next
// open asks again.
func TestRadioAlbumCoverLookupFailureRetriesAtNextOpen(t *testing.T) {
	fx, fa := newFxService(t), newFxAlbum(t)
	fa.cover = fxCoverPNG(t)
	fa.mbStatus = http.StatusServiceUnavailable
	m, _, albums, _ := albumStation(t, fx, fa, logoArt(), true, fxAlbumTitle)
	m = openInfo(t, m)
	m, _ = send(t, m, albums.next(t))
	if key := shown(m); key != stationLogo {
		t.Errorf("Track Info shows %q, want the station's logo", key)
	}
	for range 3 {
		m, _ = send(t, m, nudge{})
	}
	time.Sleep(100 * time.Millisecond)
	if n := len(fa.hits()); n != 1 {
		t.Fatalf("%d album requests while open, want 1: %q", n, fa.hits())
	}
	fa.mu.Lock()
	fa.mbStatus = 0
	fa.mu.Unlock()
	m, _ = press(t, m, "i")
	m = openInfo(t, m)
	m, _ = send(t, m, albums.next(t))
	if got := shownSize(m); got != (image.Point{40, 30}) {
		t.Errorf("next open: shows %v (%q), want the front", got, shown(m))
	}
}

// The same song and album on a new pipeline (a reconnect) is a new
// playback: the lookup in flight for the earlier one is cancelled, not
// carried over, and the song is asked for again.
func TestRadioAlbumCoverNewPipelineSameSongAsksAgain(t *testing.T) {
	fx, fa := newFxService(t), newFxAlbum(t)
	fa.cover = fxCoverPNG(t)
	fa.held()
	m, engine, albums, s := albumStation(t, fx, fa, logoArt(), true, fxAlbumTitle)
	m = openInfo(t, m)
	fa.waitHits(t, "/ws/2/release-group", 1)
	m = observe(m, engine, s, 2, 1, 1, songA, fxAlbumTitle, player.BroadcasterArtwork{})
	fa.waitCancelled(t, 1)
	fa.waitHits(t, "/ws/2/release-group", 2)
	fa.release()
	m, _ = send(t, m, albums.next(t))
	if got := shownSize(m); got != (image.Point{40, 30}) {
		t.Errorf("shows %v (%q), want the front", got, shown(m))
	}
}

// A confirmed album's front whose bytes are not an image Track Info can
// decode (artwork.Decode) leaves the station's logo showing.
func TestRadioAlbumCoverUndecodableShowsTheLogo(t *testing.T) {
	fx, fa := newFxService(t), newFxAlbum(t)
	fa.cover = []byte("<html>not an image</html>")
	m, _, albums, _ := albumStation(t, fx, fa, logoArt(), true, fxAlbumTitle)
	m = openInfo(t, m)
	m, _ = send(t, m, albums.next(t))
	if key := shown(m); key != stationLogo || fa.count("/caa/") != 1 {
		t.Errorf("Track Info shows %q after %d cover requests; want the station's logo after 1", key, fa.count("/caa/"))
	}
}
