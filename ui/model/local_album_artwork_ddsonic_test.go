package model

// ddsonic: Local artwork consistency (Final Feathers, #41 owner decision).
// A Local track shows, best first: its valid embedded picture, its valid
// folder cover, a release MusicBrainz verified for it (by its album title,
// or by the release ID in its own tags, matched on this machine), the
// representative cover of its album (the release group its tags name, or
// the verified release's own when that release has no front, both matched
// on this machine; else the one album its identified recording is on,
// constrained by its album title when it has one), or nothing. The
// MusicBrainz and Cover Art Archive services are loopback httptest
// fixtures (fxService, fxAlbum) reached by the production client; the
// track's own artwork comes from fakeArt. Nothing here reaches a real host.

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/artwork"
	"github.com/bjarneo/cliamp/internal/musicbrainz"
	"github.com/bjarneo/cliamp/playlist"
)

const embeddedArt = "file:/cache/album-art/embedded.png" // the key of a cached embedded picture

// withEmbedded is track with a cached embedded picture.
func withEmbedded(track playlist.Track) playlist.Track {
	track.AlbumArtURL = "file:///cache/album-art/embedded.png"
	return track
}

// An embedded picture that does not decode gives way to the file's folder
// cover (the audio file's own artwork, read again: embedded, then folder),
// before any verified release's cover; nothing is fetched while the
// folder cover shows.
func TestLocalUndecodableEmbeddedFallsToFolderCover(t *testing.T) {
	fx := newFxService(t)
	fx.cover = fxCoverPNG(t)
	song := withEmbedded(localSong)
	f := &fakeArt{
		have: map[string]bool{"audio:" + song.Path: true},
		errs: map[string]error{embeddedArt: artwork.ErrUndecodable},
	}
	m, _, in := lookupModel(t, fx.client(t), true, song)
	m.SetArtwork(f.load)
	m = resized(t, m, 120, 40)
	m = playLocal(m, song)
	m = update(m, in.next(t))
	m, _ = press(t, m, "i")
	if key := shown(m); key != "audio:"+song.Path {
		t.Fatalf("Track Info shows %q, want the folder cover after the undecodable embedded picture", key)
	}
	if n := caaHits(fx); n != 0 {
		t.Errorf("%d cover requests while the folder cover shows", n)
	}
}

// A valid embedded picture comes before everything: neither the folder
// read nor any cover request is made.
func TestLocalValidEmbeddedFirst(t *testing.T) {
	fx := newFxService(t)
	fx.cover = fxCoverPNG(t)
	song := withEmbedded(localSong)
	f := &fakeArt{have: map[string]bool{embeddedArt: true, "audio:" + song.Path: true}}
	m, _, in := lookupModel(t, fx.client(t), true, song)
	m.SetArtwork(f.load)
	m = resized(t, m, 120, 40)
	m = playLocal(m, song)
	m = update(m, in.next(t))
	m, _ = press(t, m, "i")
	if key := shown(m); key != embeddedArt {
		t.Fatalf("Track Info shows %q, want the embedded picture", key)
	}
	for _, r := range f.refs {
		if r.Key != embeddedArt {
			t.Errorf("loaded %q beside the valid embedded picture", r.Key)
		}
	}
	if n := caaHits(fx); n != 0 {
		t.Errorf("%d cover requests beside the embedded picture", n)
	}
}

// Neither an embedded picture nor a folder cover that decodes: the
// verified release's cover follows both.
func TestLocalNoOwnArtworkFallsToVerifiedRelease(t *testing.T) {
	fx := newFxService(t)
	fx.cover = fxCoverPNG(t)
	song := withEmbedded(localSong)
	f := &fakeArt{errs: map[string]error{embeddedArt: artwork.ErrUndecodable}}
	m, _, in := lookupModel(t, fx.client(t), true, song)
	m.SetArtwork(f.load)
	m = resized(t, m, 120, 40)
	m = playLocal(m, song)
	m = update(m, in.next(t))
	m, _ = press(t, m, "i")
	if got := shownSize(m); got != (image.Point{40, 30}) {
		t.Fatalf("Track Info shows %v (%q), want the verified release's cover", got, shown(m))
	}
	var keys []string
	for _, r := range f.refs {
		keys = append(keys, r.Key)
	}
	if want := embeddedArt + ",audio:" + song.Path; strings.Join(keys, ",") != want {
		t.Errorf("own artwork loads %q, want %q", keys, want)
	}
}

// fxEditionRec is "Edition Song" by The Example Band: on two editions of
// "First Light" (one album, fxGroup) and on a compilation.
const fxEditionRec = "99999999-9999-4999-8999-999999999999"

const fxEditionReleases = `[
   {"id": "` + fxRelease + `", "title": "First Light", "status": "Official", "release-group": {"id": "` + fxGroup + `", "title": "First Light", "primary-type": "Album", "secondary-types": []}},
   {"id": "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", "title": "First Light", "status": "Official", "release-group": {"id": "` + fxGroup + `", "title": "First Light", "primary-type": "Album", "secondary-types": []}},
   {"id": "` + fxOther + `", "title": "Examples Collected", "status": "Official", "release-group": {"id": "66666666-6666-4666-8666-666666666666", "title": "Examples Collected", "primary-type": "Album", "secondary-types": ["Compilation"]}}]`

// fxEditions is the search reply naming fxEditionRec.
const fxEditions = `{"count": 1, "recordings": [{"id": "` + fxEditionRec + `", "score": 100, "title": "Edition Song", "disambiguation": "",
  "artist-credit": ` + fxCredit + `, "releases": ` + fxEditionReleases + `}]}`

// fxEditionRecording is the lookup reply for fxEditionRec.
const fxEditionRecording = `{"id": "` + fxEditionRec + `", "title": "Edition Song", "disambiguation": "",
  "artist-credit": ` + fxCredit + `, "releases": ` + fxEditionReleases + `}`

// localAlbum is track playing with the lookup on fx, the album cover on fa
// (its answers in the returned inbox), its own artwork drawn by art, and
// enrichment as on says; the lookup's answer, if any, is handled. Track
// Info is closed.
func localAlbum(t *testing.T, fx *fxService, fa *fxAlbum, art *fakeArt, on bool, track playlist.Track) (Model, inbox) {
	t.Helper()
	m, _, in := lookupModel(t, fx.client(t), on, track)
	albums := make(inbox, 16)
	c := fa.client(t)
	if err := m.SetRadioAlbumCover(c.AlbumResolver(), c.ReleaseGroupFrontCover, albums.send); err != nil {
		t.Fatal(err)
	}
	if art != nil {
		m.SetArtwork(art.load)
	}
	m = resized(t, m, 120, 40)
	m = playLocal(m, track)
	if on {
		m = update(m, in.next(t))
	}
	return m, albums
}

// noAlbumText checks that neither service was sent the track's album.
func noAlbumText(t *testing.T, fx *fxService, fa *fxAlbum, album string) {
	t.Helper()
	if album == "" {
		return
	}
	for _, h := range append(fx.hits(), fa.hits()...) {
		if strings.Contains(h, album) {
			t.Errorf("the local album was sent: %q", h)
		}
	}
}

// A Local track with no album title and no artwork of its own, whose
// recording the artist and title search identified, shows the
// representative cover of that recording's one original studio album: one
// release browse for the recording MusicBrainz named and one release group
// front, sent only once Track Info opened. The search stays artist and
// title.
func TestLocalRepresentativeAlbumCover(t *testing.T) {
	fx, fa := newFxService(t), newFxAlbum(t)
	fa.cover = fxCoverPNG(t)
	song := localSong
	song.Album = ""
	m, albums := localAlbum(t, fx, fa, &fakeArt{}, true, song)
	if strings.Contains(infoText(m), "MusicBrainz release") {
		t.Fatalf("setup: a release verified without an album:\n%s", infoText(m))
	}
	if n := len(fa.hits()); n != 0 {
		t.Fatalf("%d album requests before Track Info opened: %q", n, fa.hits())
	}
	m = openInfo(t, m)
	m, _ = send(t, m, albums.next(t))
	if got := shownSize(m); got != (image.Point{40, 30}) {
		t.Fatalf("Track Info shows %v (%q), want the 40×30 group front", got, shown(m))
	}
	want := []string{"/ws/2/release?recording=" + fxRecording, "/caa/release-group/" + fxGroup + "/front-500?"}
	if got := fa.hits(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("album requests %q, want %q", got, want)
	}
	if hits := fx.hits(); len(hits) != 1 || !strings.HasPrefix(hits[0], "/ws/2/recording?") || caaHits(fx) != 0 {
		t.Errorf("text lookup requests %q, want the one search", hits)
	}
}

// A Local album title naming several editions of one album: the recording
// is looked up by the ID MusicBrainz gave, its releases with that title
// are matched on this machine, and the one album they share gives its
// cover. The album title is never sent.
func TestLocalAlbumEditionsShowTheAlbumCover(t *testing.T) {
	fx, fa := newFxService(t), newFxAlbum(t)
	fa.cover = fxCoverPNG(t)
	song := playlist.Track{Path: "/music/example-band/first-light/02-edition-song.flac", Title: "Edition Song", Artist: "The Example Band", Album: "First Light"}
	m, albums := localAlbum(t, fx, fa, &fakeArt{}, true, song)
	if got := infoText(m); strings.Contains(got, "MusicBrainz release") || !strings.Contains(got, "MusicBrainz recording: Edition Song") {
		t.Fatalf("setup: want an identified recording on two editions, no single release:\n%s", got)
	}
	m = openInfo(t, m)
	m, _ = send(t, m, albums.next(t))
	if got := shownSize(m); got != (image.Point{40, 30}) {
		t.Fatalf("Track Info shows %v (%q), want the 40×30 group front", got, shown(m))
	}
	want := []string{"/ws/2/recording/" + fxEditionRec + "?", "/caa/release-group/" + fxGroup + "/front-500?"}
	if got := fa.hits(); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("album requests %q, want %q", got, want)
	}
	noAlbumText(t, fx, fa, song.Album)
}

// Nothing is guessed: a Local album title that none of the identified
// recording's releases carries (the studio album convention does not
// override it), an ambiguous search, or no own artwork missing yet, sends
// no album request and shows no independent cover.
func TestLocalAlbumCoverNotGuessed(t *testing.T) {
	other := localSong
	other.Album = "Somewhere Else"
	twin := playlist.Track{Path: "/music/example-band/twin-song.flac", Title: "Twin Song", Artist: "The Example Band"}
	for _, tc := range []struct {
		name  string
		track playlist.Track
		art   *fakeArt
		want  string // the key shown
	}{
		{"a different local album", other, &fakeArt{}, ""},
		{"an ambiguous recording", twin, &fakeArt{}, ""},
		{"folder cover", func() playlist.Track { s := localSong; s.Album = ""; return s }(), &fakeArt{have: map[string]bool{"audio:" + localSong.Path: true}}, "audio:" + localSong.Path},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx, fa := newFxService(t), newFxAlbum(t)
			fa.cover = fxCoverPNG(t)
			m, albums := localAlbum(t, fx, fa, tc.art, true, tc.track)
			m = openInfo(t, m)
			m, _ = send(t, m, nudge{})
			albums.none(t, tc.name)
			if key := shown(m); key != tc.want {
				t.Errorf("Track Info shows %q, want %q", key, tc.want)
			}
			if n := len(fa.hits()); n != 0 {
				t.Errorf("album requests %q", fa.hits())
			}
			noAlbumText(t, fx, fa, tc.track.Album)
		})
	}
}

// No album traffic without every condition: Metadata Enrichment off,
// artwork off, Track Info closed, or a Spotify track.
func TestLocalAlbumCoverSendsNothingUnlessShowing(t *testing.T) {
	song := localSong
	song.Album = ""
	spotify := playlist.Track{Path: "spotify:track:0000000000000000000000", Title: "Example Song", Artist: "The Example Band", AlbumArtURL: "https://i.scdn.co/image/ab"}
	for _, tc := range []struct {
		name  string
		track playlist.Track
		art   *fakeArt
		on    bool
		open  bool
		shows string
	}{
		{"enrichment off", song, &fakeArt{}, false, true, ""},
		{"artwork off", song, nil, true, true, ""},
		{"Track Info closed", song, &fakeArt{}, true, false, ""},
		{"Spotify", spotify, &fakeArt{have: map[string]bool{"https://i.scdn.co/image/ab": true}}, true, true, "https://i.scdn.co/image/ab"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx, fa := newFxService(t), newFxAlbum(t)
			fa.cover = fxCoverPNG(t)
			m, _, in := lookupModel(t, fx.client(t), tc.on, tc.track)
			albums := make(inbox, 16)
			c := fa.client(t)
			if err := m.SetRadioAlbumCover(c.AlbumResolver(), c.ReleaseGroupFrontCover, albums.send); err != nil {
				t.Fatal(err)
			}
			if tc.art != nil {
				m.SetArtwork(tc.art.load)
			}
			m = resized(t, m, 120, 40)
			m = playLocal(m, tc.track)
			if tc.on && tc.track.Path == song.Path {
				m = update(m, in.next(t))
			}
			if tc.open {
				m = openInfo(t, m)
			}
			m, _ = send(t, m, nudge{})
			albums.none(t, tc.name)
			in.none(t, tc.name)
			if n := len(fa.hits()); n != 0 {
				t.Errorf("album requests %q", fa.hits())
			}
			if tc.track.Path == spotify.Path && len(fx.hits()) != 0 {
				t.Errorf("a Spotify track was sent: %q", fx.hits())
			}
			if tc.open && tc.art != nil {
				if key := shown(m); key != tc.shows {
					t.Errorf("Track Info shows %q, want %q", key, tc.shows)
				}
			}
		})
	}
}

// A track change while the album lookup is pending cancels it, and its
// answer, arriving late, is refused: the next track shows its own.
func TestLocalAlbumCoverTrackChangeRefusesPending(t *testing.T) {
	fx, fa := newFxService(t), newFxAlbum(t)
	fa.cover = fxCoverPNG(t)
	fa.held()
	song := localSong
	song.Album = ""
	next := playlist.Track{Path: "/music/other/02-other.flac", Title: "Unknown Song", Artist: "Nobody"}
	m, albums := localAlbum(t, fx, fa, &fakeArt{have: map[string]bool{"audio:" + next.Path: true}}, true, song)
	m = openInfo(t, m)
	fa.waitHits(t, "/ws/2/release", 1)
	m = playLocal(m, next)
	fa.waitCancelled(t, 1)
	fa.release()
	albums.none(t, "after the track changed")
	m, _ = send(t, m, nudge{})
	if key := shown(m); key != "" && key != "audio:"+next.Path {
		t.Errorf("Track Info shows %q after the change", key)
	}
	if n := fa.count("/caa/"); n != 0 {
		t.Errorf("%d cover requests for the earlier track", n)
	}
}

// A group front that is missing, unavailable or not an image shows no
// image and no error, and is not asked for again while Track Info stays
// open.
func TestLocalAlbumCoverLossShowsNothing(t *testing.T) {
	for _, tc := range []struct {
		name   string
		cover  []byte
		status int
	}{
		{"missing", nil, 0},
		{"corrupt", []byte("<html>not an image</html>"), 0},
		{"unavailable", nil, 503},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logged []string
			prev := lookupFailureLog
			lookupFailureLog = func(s string) { logged = append(logged, s) }
			t.Cleanup(func() { lookupFailureLog = prev })
			fx, fa := newFxService(t), newFxAlbum(t)
			fa.cover, fa.status = tc.cover, tc.status
			song := localSong
			song.Album = ""
			m, albums := localAlbum(t, fx, fa, &fakeArt{}, true, song)
			m = openInfo(t, m)
			m, _ = send(t, m, albums.next(t))
			m, _ = send(t, m, nudge{})
			if hasArt(m) || m.err != nil {
				t.Errorf("shows %q, err %v", shown(m), m.err)
			}
			if n := fa.count("/caa/"); n != 1 {
				t.Errorf("%d cover requests, want 1", n)
			}
			if tc.status != 0 && strings.Join(logged, "\n") != "local album artwork: service throttled or unavailable" {
				t.Errorf("logged %q, want the one fixed-word failure line", logged)
			}
		})
	}
}

// taggedFLAC writes a FLAC head (metadata only) whose Vorbis comments are
// comments, as a tagger writes them, and returns its path.
func taggedFLAC(t *testing.T, comments ...string) string {
	t.Helper()
	var body bytes.Buffer
	binary.Write(&body, binary.LittleEndian, uint32(4))
	body.WriteString("test")
	binary.Write(&body, binary.LittleEndian, uint32(len(comments)))
	for _, c := range comments {
		binary.Write(&body, binary.LittleEndian, uint32(len(c)))
		body.WriteString(c)
	}
	n := body.Len()
	data := append([]byte("fLaC"), 0x80|4, byte(n>>16), byte(n>>8), byte(n))
	path := filepath.Join(t.TempDir(), "02-edition-song.flac")
	if err := os.WriteFile(path, append(data, body.Bytes()...), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// A Local file whose own tags name a release that the recording
// MusicBrainz identified by artist and title lists shows that edition's
// cover: the ID is matched on this machine and only the verified release
// goes to the Cover Art Archive. The search stays artist and title; no
// album request is made.
func TestLocalTagReleaseIDPicksTheListedEdition(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	fx, fa := newFxService(t), newFxAlbum(t)
	fx.cover = fxCoverPNG(t)
	fa.cover = fxCoverPNG(t)
	path := taggedFLAC(t, "TITLE=Edition Song", "ARTIST=The Example Band", "ALBUM=First Light", "MUSICBRAINZ_ALBUMID="+fxRelease)
	song := playlist.Track{Path: path, Title: "Edition Song", Artist: "The Example Band", Album: "First Light"}
	m, albums := localAlbum(t, fx, fa, &fakeArt{}, true, song)
	if got := infoText(m); !strings.Contains(got, "MusicBrainz release: First Light") {
		t.Fatalf("the listed tag release is not verified:\n%s", got)
	}
	m = openInfo(t, m)
	if got := shownSize(m); got != (image.Point{40, 30}) {
		t.Fatalf("Track Info shows %v (%q), want the release's cover", got, shown(m))
	}
	albums.none(t, "a verified release")
	if n := len(fa.hits()); n != 0 {
		t.Errorf("album requests %q beside a verified release", fa.hits())
	}
	hits := fx.hits()
	if len(hits) != 2 || !strings.HasPrefix(hits[0], `/ws/2/recording?recording:"Edition Song" AND artist:"The Example Band"`) || hits[1] != caaFront+"?" {
		t.Errorf("requests %q, want the artist and title search and the verified release's front", hits)
	}
	noAlbumText(t, fx, fa, song.Album)
}

// A tag release ID the identified recording does not list is not
// trusted, and not sent: the track falls back as if it had none (here,
// the album its editions share).
func TestLocalUnlistedTagReleaseIDIsNotTrusted(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const unlisted = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	fx, fa := newFxService(t), newFxAlbum(t)
	fa.cover = fxCoverPNG(t)
	path := taggedFLAC(t, "TITLE=Edition Song", "ARTIST=The Example Band", "ALBUM=First Light", "MUSICBRAINZ_ALBUMID="+unlisted)
	song := playlist.Track{Path: path, Title: "Edition Song", Artist: "The Example Band", Album: "First Light"}
	m, albums := localAlbum(t, fx, fa, &fakeArt{}, true, song)
	if got := infoText(m); strings.Contains(got, "MusicBrainz release") {
		t.Fatalf("an unlisted tag release shows as verified:\n%s", got)
	}
	m = openInfo(t, m)
	m, _ = send(t, m, albums.next(t))
	if key := shown(m); !strings.HasPrefix(key, albumKeyPrefix) {
		t.Errorf("Track Info shows %q, want the album's cover", key)
	}
	for _, h := range append(fx.hits(), fa.hits()...) {
		if strings.Contains(h, unlisted) {
			t.Errorf("the tag ID was sent: %q", h)
		}
	}
}

// fxCompilation is the compilation "Examples Collected" that fxSearch
// lists for "Example Song" beside its studio album fxGroup.
const fxCompilation = "66666666-6666-4666-8666-666666666666"

// noMBAlbum checks that no album request reached MusicBrainz.
func noMBAlbum(t *testing.T, fa *fxAlbum) {
	t.Helper()
	if n := fa.count("/ws/2/"); n != 0 {
		t.Errorf("%d MusicBrainz album requests: %q", n, fa.hits())
	}
}

// A Local file whose own tags name a release group that the recording
// MusicBrainz identified by artist and title lists a release in shows
// that album's cover, confirmed on this machine: MusicBrainz is asked
// nothing more, and only the confirmed group goes to the Cover Art
// Archive. Here the tag names the compilation; the studio album the
// representative convention would infer never replaces it.
func TestLocalTagReleaseGroupIDShowsTheListedAlbum(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	fx, fa := newFxService(t), newFxAlbum(t)
	fa.cover, fa.coverGroup = fxCoverPNG(t), fxCompilation
	path := taggedFLAC(t, "TITLE=Example Song", "ARTIST=The Example Band", "MUSICBRAINZ_RELEASEGROUPID="+fxCompilation)
	song := playlist.Track{Path: path, Title: "Example Song", Artist: "The Example Band"}
	m, albums := localAlbum(t, fx, fa, &fakeArt{}, true, song)
	m = openInfo(t, m)
	m, _ = send(t, m, nudge{})
	albums.none(t, "a group confirmed on this machine")
	if got := shownSize(m); got != (image.Point{40, 30}) {
		t.Fatalf("Track Info shows %v (%q), want the tagged album's cover", got, shown(m))
	}
	if want := []string{"/caa/release-group/" + fxCompilation + "/front-500?"}; strings.Join(fa.hits(), "\n") != strings.Join(want, "\n") {
		t.Errorf("album requests %q, want %q", fa.hits(), want)
	}
	if hits := fx.hits(); len(hits) != 1 || strings.Contains(hits[0], fxCompilation) {
		t.Errorf("text lookup requests %q, want the one artist and title search", hits)
	}
}

// A tag release-group ID the identified recording lists no release in is
// not trusted and not sent: the track falls back as if it had none (here,
// the representative album).
func TestLocalUnlistedTagReleaseGroupIDIsNotTrusted(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const unlisted = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
	fx, fa := newFxService(t), newFxAlbum(t)
	fa.cover = fxCoverPNG(t)
	path := taggedFLAC(t, "TITLE=Example Song", "ARTIST=The Example Band", "MUSICBRAINZ_RELEASEGROUPID="+unlisted)
	song := playlist.Track{Path: path, Title: "Example Song", Artist: "The Example Band"}
	m, albums := localAlbum(t, fx, fa, &fakeArt{}, true, song)
	m = openInfo(t, m)
	m, _ = send(t, m, albums.next(t))
	if key := shown(m); !strings.HasSuffix(key, ":"+fxGroup) {
		t.Errorf("Track Info shows %q, want the representative album's cover", key)
	}
	for _, h := range append(fx.hits(), fa.hits()...) {
		if strings.Contains(h, unlisted) {
			t.Errorf("the tag ID was sent: %q", h)
		}
	}
}

// A verified release without a front cover (404) gives way to the album
// the same reply named it in: one release-group front, with nothing more
// asked of MusicBrainz. That album is the verified release's own, so a
// file whose album title verifies the compilation gets the compilation's
// cover, never the studio album's. A front that is refused or not an image
// is no absence of one: nothing follows it, even after more misses than
// are remembered, while the release front's own is (#330).
func TestLocalVerifiedReleaseWithoutFrontShowsItsAlbum(t *testing.T) {
	compilation := localSong
	compilation.Album = "Examples Collected"
	invalid := []byte("<html>not an image</html>")
	for _, tc := range []struct {
		name    string
		track   playlist.Track
		release []byte // the release front fx serves; nil: 404
		group   string // the group asked for; "": none
		many    bool   // other tracks' misses around the release front's, more than are remembered in all
	}{
		{"album title", localSong, nil, fxGroup, false},
		{"compilation title", compilation, nil, fxCompilation, false},
		{"invalid release front", localSong, invalid, "", false},
		{"no release front after many misses", localSong, nil, fxGroup, true},
		{"invalid release front after many misses", localSong, invalid, "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx, fa := newFxService(t), newFxAlbum(t)
			fx.cover = tc.release
			fa.cover, fa.coverGroup = fxCoverPNG(t), tc.group
			m, albums := localAlbum(t, fx, fa, &fakeArt{}, true, tc.track)
			if !strings.Contains(infoText(m), "MusicBrainz release: "+tc.track.Album) {
				t.Fatalf("setup: no verified release:\n%s", infoText(m))
			}
			miss := func(i int) {
				m, _ = send(t, m, artworkLoadedMsg{key: fmt.Sprint("audio:other", i), err: artwork.ErrNone})
			}
			if tc.many {
				for i := range artMissSize - 2 { // with the track's own and the release front's: all remembered
					miss(i)
				}
			}
			m = openInfo(t, m)
			if tc.many {
				miss(artMissSize) // one more: the oldest other forgotten, the release front's remembered
				want := "no available cover"
				if tc.release != nil {
					want = "invalid image"
				}
				if got := m.lib.art.refWhy(artwork.Ref{Key: m.lookupCoverKey()}); got != want {
					t.Errorf("the release front's miss: why %q, want %q", got, want)
				}
			}
			m, _ = send(t, m, nudge{})
			m, _ = send(t, m, nudge{})
			albums.none(t, "a verified release's album")
			noMBAlbum(t, fa)
			var want []string
			if tc.group != "" {
				want = []string{"/caa/release-group/" + tc.group + "/front-500?"}
				if got := shownSize(m); got != (image.Point{40, 30}) {
					t.Errorf("Track Info shows %v (%q), want the release's album cover", got, shown(m))
				}
			} else if hasArt(m) {
				t.Errorf("Track Info shows %q after an invalid release front", shown(m))
			}
			if got := fa.hits(); strings.Join(got, "\n") != strings.Join(want, "\n") {
				t.Errorf("album requests %q, want %q", got, want)
			}
			if n := caaHits(fx); n != 1 {
				t.Errorf("%d release front requests, want 1", n)
			}
			noAlbumText(t, fx, fa, tc.track.Album)
		})
	}
}

// A Local album answer arriving for a playback no longer followed is
// logged as Local's, not a station's.
func TestLocalStaleAlbumAnswerLogsLocal(t *testing.T) {
	var logged []string
	prev := artProvenanceLog
	artProvenanceLog = func(s string) { logged = append(logged, s) }
	t.Cleanup(func() { artProvenanceLog = prev })
	fx, fa := newFxService(t), newFxAlbum(t)
	song := localSong
	song.Album = ""
	m, _ := localAlbum(t, fx, fa, &fakeArt{}, true, song)
	send(t, m, albumLookupMsg{musicbrainz.Result{Query: musicbrainz.Query{Source: lookupSourceLocal, RecordingID: fxEditionRec}}})
	if want := "local album artwork: stale playback result dropped"; strings.Join(logged, "\n") != want {
		t.Errorf("logged %q, want %q", logged, want)
	}
}
