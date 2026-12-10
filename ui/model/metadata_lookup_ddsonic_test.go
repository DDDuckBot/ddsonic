package model

// ddsonic: Track Info's metadata lookup, wired to an injected service. The
// MusicBrainz client here talks only to a local httptest server serving
// synthetic fixtures; the other services are in-process fakes. Nothing here
// reaches a real host.

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/internal/musicbrainz"
	"github.com/bjarneo/cliamp/playlist"
)

const (
	fxRecording = "11111111-1111-4111-8111-111111111111"
	fxRelease   = "22222222-2222-4222-8222-222222222222"
	fxOther     = "55555555-5555-4555-8555-555555555555"
)

// fxSearch is a recording search reply naming one recording of "Example
// Song" by "The Example Band": on the album "First Light", whose release
// MusicBrainz spells "First Light", and on a compilation.
const fxSearch = `{"count": 1, "recordings": [
 {"id": "` + fxRecording + `", "score": 100, "title": "Example Song", "disambiguation": "",
  "artist-credit": [{"name": "The Example Band", "joinphrase": "", "artist": {"id": "33333333-3333-4333-8333-333333333333", "name": "The Example Band", "sort-name": "Example Band, The"}}],
  "releases": [
   {"id": "` + fxRelease + `", "title": "First Light", "status": "Official", "release-group": {"id": "44444444-4444-4444-8444-444444444444", "primary-type": "Album", "secondary-types": []}},
   {"id": "` + fxOther + `", "title": "Examples Collected", "status": "Official", "release-group": {"id": "66666666-6666-4666-8666-666666666666", "primary-type": "Album", "secondary-types": ["Compilation"]}}]}]}`

// fxAmbiguous is a reply naming two recordings of "Twin Song" by "The
// Example Band", on different releases.
const fxAmbiguous = `{"count": 2, "recordings": [
 {"id": "77777777-7777-4777-8777-777777777777", "score": 100, "title": "Twin Song", "disambiguation": "",
  "artist-credit": [{"name": "The Example Band", "joinphrase": "", "artist": {"id": "33333333-3333-4333-8333-333333333333", "name": "The Example Band", "sort-name": "Example Band, The"}}],
  "releases": [{"id": "` + fxRelease + `", "title": "First Light", "status": "Official", "release-group": {"id": "44444444-4444-4444-8444-444444444444", "primary-type": "Album", "secondary-types": []}}]},
 {"id": "88888888-8888-4888-8888-888888888888", "score": 100, "title": "Twin Song", "disambiguation": "",
  "artist-credit": [{"name": "The Example Band", "joinphrase": "", "artist": {"id": "33333333-3333-4333-8333-333333333333", "name": "The Example Band", "sort-name": "Example Band, The"}}],
  "releases": [{"id": "` + fxOther + `", "title": "Examples Collected", "status": "Official", "release-group": {"id": "66666666-6666-4666-8666-666666666666", "primary-type": "Album", "secondary-types": ["Compilation"]}}]}]}`

// fxService is a local stand-in for the MusicBrainz web service (/ws/2):
// "Example Song" resolves, "Twin Song" is ambiguous, anything else matches
// nothing. With hold set, each search waits for a token (or for its
// request to be cancelled) before it answers.
type fxService struct {
	srv     *httptest.Server
	hold    chan struct{}
	cover   []byte // the front cover the Cover Art Archive serves for fxRelease, as PNG; nil: none (404)
	mu      sync.Mutex
	queries []string // each request's path and query, in order
	cancels int      // held requests cancelled by the client
}

func newFxService(t *testing.T) *fxService {
	t.Helper()
	f := &fxService{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.queries = append(f.queries, r.URL.Path+"?"+r.URL.Query().Get("query"))
		hold, cover := f.hold, f.cover
		f.mu.Unlock()
		if hold != nil {
			select {
			case <-hold:
			case <-r.Context().Done():
				f.mu.Lock()
				f.cancels++
				f.mu.Unlock()
				return
			}
		}
		if r.URL.Path == "/caa/release/"+fxRelease+"/front-500" && cover != nil {
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(cover)
			return
		}
		if r.URL.Path != "/ws/2/recording" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch q := r.URL.Query().Get("query"); {
		case strings.Contains(q, "Example Song"):
			_, _ = w.Write([]byte(fxSearch))
		case strings.Contains(q, "Twin Song"):
			_, _ = w.Write([]byte(fxAmbiguous))
		case strings.Contains(q, "Edition Song"): // Final Feathers: local_album_artwork_ddsonic_test.go
			_, _ = w.Write([]byte(fxEditions))
		default:
			_, _ = w.Write([]byte(`{"count": 0, "recordings": []}`))
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

// held makes every later search wait for release.
func (f *fxService) held() {
	f.mu.Lock()
	f.hold = make(chan struct{}, 16)
	f.mu.Unlock()
}

// release lets one held search answer.
func (f *fxService) release() { f.hold <- struct{}{} }

func (f *fxService) hits() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.queries...)
}

// waitHits waits until n requests have arrived.
func (f *fxService) waitHits(t *testing.T, n int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for len(f.hits()) < n {
		if time.Now().After(deadline) {
			t.Fatalf("%d requests arrived, want %d: %q", len(f.hits()), n, f.hits())
		}
		time.Sleep(time.Millisecond)
	}
}

// waitCancelled waits until the client has cancelled n held requests.
func (f *fxService) waitCancelled(t *testing.T, n int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		f.mu.Lock()
		c := f.cancels
		f.mu.Unlock()
		if c >= n {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d held requests cancelled, want %d", c, n)
		}
		time.Sleep(time.Millisecond)
	}
}

// client is a MusicBrainz client for f, with no spacing between requests.
// Its Cover Art Archive is f too, so any cover fetch would show in hits.
func (f *fxService) client(t *testing.T) *musicbrainz.Client {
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

// inbox collects what the lookup hands the program, as go prog.Send would.
type inbox chan tea.Msg

func (in inbox) send(msg tea.Msg) { in <- msg }

// next waits for the next message.
func (in inbox) next(t *testing.T) tea.Msg {
	t.Helper()
	select {
	case msg := <-in:
		return msg
	case <-time.After(5 * time.Second):
		t.Fatal("no lookup message arrived")
		return nil
	}
}

// none checks that nothing arrives for a moment.
func (in inbox) none(t *testing.T, when string) {
	t.Helper()
	select {
	case msg := <-in:
		t.Fatalf("%s: %T arrived", when, msg)
	case <-time.After(50 * time.Millisecond):
	}
}

func update(m Model, msg tea.Msg) Model {
	updated, _ := m.Update(msg)
	return updated.(Model)
}

// infoText is Track Info's text for the track under the cursor.
func infoText(m Model) string {
	m.showInfo = true
	return stripAnsi(strings.Join(m.infoLines(), "\n"))
}

var localSong = playlist.Track{
	Path: "/music/example-band/first-light/01-example-song.flac", Title: "Example Song",
	Artist: "The Example Band", Album: "First Light", TrackNumber: 1,
}

// lookupModel is a queue of tracks on a fake engine, with the lookup wired
// to svc and enrichment as on says.
func lookupModel(t *testing.T, svc MetadataService, on bool, tracks ...playlist.Track) (Model, *playbackFakeEngine, inbox) {
	t.Helper()
	engine := &playbackFakeEngine{}
	m := newAdmissionModel(engine, tracks...)
	m.SetMetadataEnrichment(on)
	in := make(inbox, 16)
	if err := m.SetMetadataLookup(svc, in.send); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.CloseMetadataLookup)
	return m, engine, in
}

// nudge is a message the model does nothing with but look around.
type nudge struct{}

// playLocal plays a local track, as a key press would.
func playLocal(m Model, track playlist.Track) Model {
	m.playTrack(track)
	return update(m, nudge{})
}

// A tagged local track, playing, shows MusicBrainz's recording and verified
// release in Track Info, labelled as MusicBrainz's and beside the source's
// own tags, which stay as they are. Nothing is fetched but the search: no
// cover art.
func TestLookupLocalTrackShowsAuthoritativeFields(t *testing.T) {
	fx := newFxService(t)
	m, _, in := lookupModel(t, fx.client(t), true, localSong)
	if before := infoText(m); strings.Contains(before, "MusicBrainz") {
		t.Fatalf("before playback:\n%s", before)
	}
	m = playLocal(m, localSong)
	m = update(m, in.next(t))

	got := infoText(m)
	for _, want := range []string{
		"Title: Example Song", "Artist: The Example Band", "Album: First Light",
		"MusicBrainz recording: Example Song · The Example Band",
		"MusicBrainz release: First Light",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("Track Info lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "Examples Collected") {
		t.Errorf("Track Info offers another release:\n%s", got)
	}
	if hits := fx.hits(); len(hits) != 1 || !strings.HasPrefix(hits[0], "/ws/2/recording?") {
		t.Errorf("requests %q, want the one search: no cover art", hits)
	}
}

const (
	songA = "The Example Band - Example Song"
	songB = "Other Artist - Other Song"
)

// radioLookup is station S, started and playing songA as pipeline 1, with
// the lookup wired to fx and enrichment on.
func radioLookup(t *testing.T, fx *fxService) (Model, *playbackFakeEngine, inbox, playlist.Track) {
	t.Helper()
	s := synthStation("s")
	m, engine, in := lookupModel(t, fx.client(t), true, s)
	m = playingStation(t, m, engine, s, 1, songA)
	return m, engine, in, s
}

// retitle has pipeline publish title as its revision rev, and the model
// look at it.
func retitle(m Model, engine *playbackFakeEngine, s playlist.Track, pipeline, rev uint64, title string) Model {
	engine.titleEvidence = installed(pipeline, m.requests.stream, s.Path, rev, title)
	return update(m, nudge{})
}

// A live station's admitted "Artist - Title" is looked up as such, and
// Track Info shows the recording MusicBrainz identified; with no album to
// verify a release by, no release line.
func TestLookupTrustedRadioTitle(t *testing.T) {
	fx := newFxService(t)
	m, _, in, _ := radioLookup(t, fx)
	m = update(m, nudge{})
	m = update(m, in.next(t))
	got := infoText(m)
	if !strings.Contains(got, "MusicBrainz recording: Example Song · The Example Band") {
		t.Errorf("Track Info lacks the identified recording:\n%s", got)
	}
	if strings.Contains(got, "MusicBrainz release") {
		t.Errorf("a release shows that MusicBrainz did not verify:\n%s", got)
	}
	if hits := fx.hits(); len(hits) != 1 || !strings.Contains(hits[0], "Example Song") || !strings.Contains(hits[0], "The Example Band") {
		t.Errorf("requests %q, want the one search for the station's artist and title", hits)
	}
}

// A title the player shows for no admitted start (pending, failed, or
// another pipeline's) is not looked up.
func TestLookupIgnoresUntrustedRadioTitle(t *testing.T) {
	fx := newFxService(t)
	s := synthStation("s")
	m, engine, in := lookupModel(t, fx.client(t), true, s)
	m, msg := start(t, m, s) // pending: not yet seen to start
	engine.titleEvidence = installed(1, m.requests.stream, s.Path, 1, songA)
	m = update(m, nudge{})
	in.none(t, "a pending start")
	m = deliverStart(m, msg)
	engine.titleEvidence = installed(1, m.requests.stream-1, s.Path, 1, songA) // an earlier start's
	m = update(m, nudge{})
	in.none(t, "another start's title")
	if hits := fx.hits(); len(hits) != 0 {
		t.Errorf("untrusted titles were sent: %q", hits)
	}
}

// Delayed A, B, A on one station: answers queued for the first A and for B
// are refused when handled after the station returned to A, though the
// first A's Query is the current one; only the new A answer shows.
func TestLookupDelayedABARefusesEarlierPlayback(t *testing.T) {
	fx := newFxService(t)
	fx.held()
	m, engine, in, s := radioLookup(t, fx)
	m = update(m, nudge{})
	fx.waitHits(t, 1)
	fx.release()
	firstA := in.next(t) // answered, not yet handled

	m = retitle(m, engine, s, 1, 2, songB)
	fx.waitHits(t, 2)
	fx.release()
	b := in.next(t)

	m = retitle(m, engine, s, 1, 3, songA) // A again: a new lookup, same Query
	fx.waitHits(t, 3)
	m = update(m, firstA)
	m = update(m, b)
	if got := infoText(m); strings.Contains(got, "MusicBrainz") {
		t.Fatalf("an earlier playback's answer shows:\n%s", got)
	}
	fx.release()
	m = update(m, in.next(t))
	if got := infoText(m); !strings.Contains(got, "MusicBrainz recording: Example Song") {
		t.Errorf("the current answer does not show:\n%s", got)
	}
}

// The same station with the same title, started again, is a new playback:
// it is looked up again, and the earlier start's queued answer is refused.
func TestLookupSameTextNewPlaybackIsIndependent(t *testing.T) {
	fx := newFxService(t)
	fx.held()
	m, engine, in, s := radioLookup(t, fx)
	m = update(m, nudge{})
	fx.waitHits(t, 1)
	fx.release()
	old := in.next(t)

	m = playingStation(t, m, engine, s, 2, songA) // restarted: same text
	m = update(m, nudge{})
	fx.waitHits(t, 2)
	m = update(m, old)
	if got := infoText(m); strings.Contains(got, "MusicBrainz") {
		t.Fatalf("the earlier start's answer shows:\n%s", got)
	}
	fx.release()
	m = update(m, in.next(t))
	if got := infoText(m); !strings.Contains(got, "MusicBrainz recording: Example Song") {
		t.Errorf("the restart's answer does not show:\n%s", got)
	}
}

// Off by default: with a service wired in, nothing is sent, Track Info
// shows only the source's tags and says enrichment is disabled.
func TestLookupDefaultDisabledSendsNothing(t *testing.T) {
	fx := newFxService(t)
	engine := &playbackFakeEngine{}
	m := newAdmissionModel(engine, localSong)
	in := make(inbox, 4)
	if err := m.SetMetadataLookup(fx.client(t), in.send); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.CloseMetadataLookup)
	m = playLocal(m, localSong)
	in.none(t, "enrichment off")
	if hits := fx.hits(); len(hits) != 0 {
		t.Errorf("requests %q with enrichment off", hits)
	}
	got := infoText(m)
	if strings.Contains(got, "MusicBrainz") || !strings.Contains(got, wantHint) {
		t.Errorf("Track Info with enrichment off:\n%s", got)
	}
}

// Turning enrichment off cancels the lookup in flight, refuses an answer
// already queued, hides what showed, and empties the cache: on again, the
// track is asked for anew.
func TestLookupDisableRefusesAndForgets(t *testing.T) {
	fx := newFxService(t)
	m, _, in := lookupModel(t, fx.client(t), true, localSong)
	m = playLocal(m, localSong)
	m = update(m, in.next(t))
	if !strings.Contains(infoText(m), "MusicBrainz recording") {
		t.Fatal("setup: nothing shows")
	}

	fx.held()
	m = playLocal(m, localSong) // played again: a cache hit, answered at once
	queued := in.next(t)
	m.SetMetadataEnrichment(false)
	m = update(m, queued)
	if got := infoText(m); strings.Contains(got, "MusicBrainz") || !strings.Contains(got, wantHint) {
		t.Fatalf("after disabling:\n%s", got)
	}

	m.SetMetadataEnrichment(true)
	m = update(m, nudge{})
	fx.waitHits(t, 2) // not from the emptied cache
	fx.release()
	m = update(m, in.next(t))
	if got := infoText(m); !strings.Contains(got, "MusicBrainz recording") {
		t.Errorf("on again, nothing shows:\n%s", got)
	}
}

// No chooser: an ambiguous search shows nothing at all, neither candidate.
// A recording whose release the album does not pick out shows no release.
func TestLookupNoChooserAndVerifiedReleaseOnly(t *testing.T) {
	twin := playlist.Track{Path: "/music/example-band/twin-song.flac", Title: "Twin Song", Artist: "The Example Band"} // no album to pick one by
	fx := newFxService(t)
	m, _, in := lookupModel(t, fx.client(t), true, twin)
	m = playLocal(m, twin)
	m = update(m, in.next(t))
	if got := infoText(m); strings.Contains(got, "MusicBrainz") || strings.Contains(got, "Examples Collected") {
		t.Errorf("an ambiguous search shows:\n%s", got)
	}

	unknown := localSong
	unknown.Album = "Some Bootleg"
	m.playlist.Replace([]playlist.Track{unknown})
	m = playLocal(m, unknown)
	m = update(m, in.next(t))
	got := infoText(m)
	if !strings.Contains(got, "MusicBrainz recording: Example Song") {
		t.Errorf("the identified recording does not show:\n%s", got)
	}
	if strings.Contains(got, "MusicBrainz release") {
		t.Errorf("an unverified release shows:\n%s", got)
	}
}

// Spotify tracks are never looked up; other tracks' answers do not show on
// them.
func TestLookupNeverSpotify(t *testing.T) {
	sp := playlist.Track{Path: "spotify:track:0000000000000000000000", Title: "Example Song", Artist: "The Example Band", Album: "First Light"}
	fx := newFxService(t)
	m, _, in := lookupModel(t, fx.client(t), true, sp)
	m = playLocal(m, sp)
	in.none(t, "a Spotify track")
	if hits := fx.hits(); len(hits) != 0 {
		t.Errorf("a Spotify track was sent: %q", hits)
	}
	if got := infoText(m); strings.Contains(got, "MusicBrainz") {
		t.Errorf("Track Info on Spotify:\n%s", got)
	}
}

// The track's own artwork stays first: with an answer shown (a verified
// release included), Track Info loads only the track's own artwork, as
// before, and fetches no cover (metadata_cover_ddsonic_test.go).
func TestLookupAddsNoArtwork(t *testing.T) {
	fx := newFxService(t)
	f := &fakeArt{have: map[string]bool{"audio:" + localSong.Path: true}}
	m, _, in := lookupModel(t, fx.client(t), true, localSong)
	m.SetArtwork(f.load)
	m = resized(t, m, 120, 40)
	m = playLocal(m, localSong)
	m = update(m, in.next(t))
	m, _ = press(t, m, "i")
	if key := shown(m); key != "audio:"+localSong.Path || f.calls != 1 {
		t.Errorf("Track Info shows %q after %d loads, want only the track's own", key, f.calls)
	}
	if !strings.Contains(stripAnsi(m.View().Content), "MusicBrainz recording") {
		t.Errorf("the answer is not beside the artwork:\n%s", stripAnsi(m.View().Content))
	}
}

// A service that never answers holds up neither the UI nor playback: the
// model moves on at once, playback is untouched, and a failure shows only
// as nothing.
func TestLookupIsolatedFromUIAndPlayback(t *testing.T) {
	fx := newFxService(t)
	fx.held() // never released
	m, engine, in := lookupModel(t, fx.client(t), true, localSong, localSong)
	m = playLocal(m, localSong)
	fx.waitHits(t, 1)
	plays, stops := len(engine.playCalls), engine.stopCalls
	done := make(chan Model)
	go func() {
		m := m
		for range 3 {
			m = update(m, nudge{})
		}
		m.SetMetadataEnrichment(false) // cancels the request in flight
		done <- update(m, nudge{})
	}()
	select {
	case m = <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the UI waited on the service")
	}
	if len(engine.playCalls) != plays || engine.stopCalls != stops || !engine.playing || m.err != nil {
		t.Errorf("playback was touched: plays %d→%d, stops %d→%d, playing %v, err %v",
			plays, len(engine.playCalls), stops, engine.stopCalls, engine.playing, m.err)
	}
	in.none(t, "a cancelled lookup")

	// A failing service: nothing shows, playback goes on.
	failing := playlist.Track{Path: localSong.Path, Title: "Example Song", Artist: "The Example Band"}
	broken := newFxService(t)
	broken.srv.Close()
	m2, engine2, in2 := lookupModel(t, broken.client(t), true, failing)
	m2 = playLocal(m2, failing)
	m2 = update(m2, in2.next(t))
	if got := infoText(m2); strings.Contains(got, "MusicBrainz") || m2.err != nil || !engine2.playing {
		t.Errorf("a failed lookup: err %v, playing %v:\n%s", m2.err, engine2.playing, got)
	}
}

// A local track played again is a new playback, with the same Query: the
// first play's queued answer is refused, and the second's shows.
func TestLookupLocalReplayIsANewPlayback(t *testing.T) {
	fx := newFxService(t)
	fx.held()
	m, _, in := lookupModel(t, fx.client(t), true, localSong)
	m = playLocal(m, localSong)
	fx.waitHits(t, 1)
	fx.release()
	first := in.next(t)

	m = playLocal(m, localSong)
	fx.waitHits(t, 2) // asked again, not answered from the first play
	m = update(m, first)
	if got := infoText(m); strings.Contains(got, "MusicBrainz") {
		t.Fatalf("the first play's answer shows:\n%s", got)
	}
	fx.release()
	m = update(m, in.next(t))
	if got := infoText(m); !strings.Contains(got, "MusicBrainz recording: Example Song") {
		t.Errorf("the replay's answer does not show:\n%s", got)
	}
}
