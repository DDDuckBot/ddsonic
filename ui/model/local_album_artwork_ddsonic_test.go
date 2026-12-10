package model

// ddsonic: Local artwork consistency (Final Feathers, #41 owner decision).
// A Local track shows, best first: its valid embedded picture, its valid
// folder cover, a release MusicBrainz verified for it (by its album title,
// or by the release ID in its own tags, matched on this machine), the
// representative cover of the one album its identified recording is on
// (constrained by its album title when it has one), or nothing. The
// MusicBrainz and Cover Art Archive services are loopback httptest
// fixtures (fxService, fxAlbum) reached by the production client; the
// track's own artwork comes from fakeArt. Nothing here reaches a real host.

import (
	"image"
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/artwork"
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

