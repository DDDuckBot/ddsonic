package model

// ddsonic: Track Info's verified-release front cover (#297). The MusicBrainz
// client talks only to the local httptest fixture service (fxService), whose
// Cover Art Archive serves real PNG bytes; the track's own artwork comes
// from fakeArt. Nothing here reaches a real host.

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/playlist"
)

// fxCoverPNG is a 40×30 PNG: a size no fakeArt image has, so the image
// Track Info holds is known to be decoded from the bytes served.
func fxCoverPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 40, 30))
	for x := range 40 {
		img.Set(x, x%30, color.RGBA{R: 200, A: 255})
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

const caaFront = "/caa/release/" + fxRelease + "/front-500"

// caaHits counts the Cover Art Archive requests among fx's.
func caaHits(fx *fxService) int {
	n := 0
	for _, h := range fx.hits() {
		if strings.HasPrefix(h, "/caa/") {
			n++
		}
	}
	return n
}

// coverModel is localSong, without artwork of its own, played with the
// lookup on fx and artwork on, its answer handled: a verified release.
func coverModel(t *testing.T, fx *fxService, f *fakeArt) (Model, inbox) {
	t.Helper()
	m, _, in := lookupModel(t, fx.client(t), true, localSong)
	m.SetArtwork(f.load)
	m = resized(t, m, 120, 40)
	m = playLocal(m, localSong)
	m = update(m, in.next(t))
	if !strings.Contains(infoText(m), "MusicBrainz release: First Light") {
		t.Fatalf("setup: no verified release:\n%s", infoText(m))
	}
	return m, in
}

// shownSize is the size of the image Track Info shows, or zero.
func shownSize(m Model) image.Point {
	art, _ := m.libInfoArt()
	if art == nil || !hasArt(m) {
		return image.Point{}
	}
	return art.img.Bounds().Size()
}

// A playing local track with no artwork of its own, whose release
// MusicBrainz verified, shows that release's front cover in Track Info:
// the PNG the Cover Art Archive served, fetched once, as the view opened.
func TestCoverShowsVerifiedReleaseFront(t *testing.T) {
	fx := newFxService(t)
	fx.cover = fxCoverPNG(t)
	m, _ := coverModel(t, fx, &fakeArt{})
	if n := caaHits(fx); n != 0 {
		t.Fatalf("%d cover requests before Track Info opened", n)
	}
	m, _ = press(t, m, "i")
	if got := shownSize(m); got != (image.Point{40, 30}) {
		t.Fatalf("Track Info shows an image of %v, want the 40×30 cover served", got)
	}
	if hits := fx.hits(); caaHits(fx) != 1 || hits[len(hits)-1] != caaFront+"?" {
		t.Errorf("requests %q, want one front cover for the verified release", hits)
	}
}

// openCover opens Track Info on m and returns the model with every load
// delivered as the program would, except the cover's, held back and
// returned: the model has asked for the cover, which has not yet arrived.
func openCover(t *testing.T, m Model) (Model, tea.Msg) {
	t.Helper()
	var late tea.Msg
	updated, cmd := m.Update(queueKey("i"))
	m = updated.(Model)
	for cmds := []tea.Cmd{cmd}; len(cmds) > 0; cmds = cmds[1:] {
		for _, msg := range msgsOf(cmds[0]) {
			switch l := msg.(type) {
			case artworkLoadedMsg:
				if strings.HasPrefix(l.key, coverKeyPrefix) {
					if l.err != nil {
						t.Fatalf("setup: cover load failed: %v", l.err)
					}
					late = msg
					continue
				}
			case artworkWrittenMsg:
			default:
				continue
			}
			updated, next := m.Update(msg)
			m, cmds = updated.(Model), append(cmds, next)
		}
	}
	if late == nil || shownSize(m) != (image.Point{}) {
		t.Fatalf("setup: cover load %v, image shown %v", late != nil, shownSize(m))
	}
	return m, late
}

// A cover that arrives after the playback it was for has gone (the track
// replayed, another track playing, enrichment off) is refused: it is not
// shown, not kept, and the view stays as it was without it.
func TestCoverLateImageRefused(t *testing.T) {
	other := playlist.Track{Path: "/music/other/02-other.flac", Title: "Unknown Song", Artist: "Nobody", Album: "Nothing"}
	for _, tc := range []struct {
		name   string
		change func(t *testing.T, m Model, in inbox) Model
	}{
		// Replayed and answered again: the same release, verified for a
		// new playback, is not the earlier playback's cover.
		{"replayed", func(t *testing.T, m Model, in inbox) Model { return update(playLocal(m, localSong), in.next(t)) }},
		{"another track", func(t *testing.T, m Model, _ inbox) Model { return playLocal(m, other) }},
		{"enrichment off", func(t *testing.T, m Model, _ inbox) Model {
			m.SetMetadataEnrichment(false)
			return update(m, nudge{})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fx := newFxService(t)
			fx.cover = fxCoverPNG(t)
			m, in := coverModel(t, fx, &fakeArt{})
			m.playlist.Replace([]playlist.Track{localSong, other})
			m, late := openCover(t, m)
			m = tc.change(t, m, in)
			m, _ = send(t, m, late)
			if got := shownSize(m); got != (image.Point{}) {
				t.Errorf("a late cover shows: %v", got)
			}
			for key := range m.lib.art.images {
				if strings.HasPrefix(key, coverKeyPrefix) {
					t.Errorf("a late cover was kept under %q", key)
				}
			}
		})
	}
}

// The track's own artwork comes first: with it, the verified release's
// cover is never fetched.
func TestCoverAfterTrackOwnArtwork(t *testing.T) {
	fx := newFxService(t)
	fx.cover = fxCoverPNG(t)
	m, _ := coverModel(t, fx, &fakeArt{have: map[string]bool{"audio:" + localSong.Path: true}})
	m, _ = press(t, m, "i")
	if key := shown(m); key != "audio:"+localSong.Path {
		t.Errorf("Track Info shows %q, want the track's own artwork", key)
	}
	if n := caaHits(fx); n != 0 {
		t.Errorf("%d cover requests beside the track's own artwork", n)
	}
}

// A station's identified recording has no verified release (its title
// names no edition), so no cover is guessed for it: the station's
// permitted artwork shows, as before.
func TestCoverNeverGuessedForRadio(t *testing.T) {
	const logo = "https://s.example/logo.png"
	fx := newFxService(t)
	fx.cover = fxCoverPNG(t)
	m, _, in, s := radioLookup(t, fx)
	m.SetArtwork((&fakeArt{have: map[string]bool{logo: true}}).load)
	m = resized(t, m, 120, 40)
	m = update(m, nudge{})
	m = update(m, in.next(t))
	if !strings.Contains(infoText(m), "MusicBrainz recording: Example Song") {
		t.Fatalf("setup: no identified recording:\n%s", infoText(m))
	}
	m, _ = send(t, m, stationArtworkMsg{station: s.Path, url: logo})
	m, _ = press(t, m, "i")
	if key := shown(m); key != logo {
		t.Errorf("Track Info shows %q, want the station's artwork", key)
	}
	if n := caaHits(fx); n != 0 {
		t.Errorf("%d cover requests for a station's title", n)
	}
}

// Without a cover to show, Track Info is as it was: a release without a
// front cover (404) shows no image and no error; with artwork off, or an
// ambiguous match, no cover is even asked for.
func TestCoverLossKeepsTrackInfo(t *testing.T) {
	t.Run("no front cover", func(t *testing.T) {
		fx := newFxService(t) // serves no cover: 404
		m, _ := coverModel(t, fx, &fakeArt{})
		m, _ = press(t, m, "i")
		if hasArt(m) || m.err != nil || caaHits(fx) != 1 {
			t.Errorf("shows %q, err %v, %d cover requests", shown(m), m.err, caaHits(fx))
		}
		m, _ = send(t, m, nudge{})
		if n := caaHits(fx); n != 1 {
			t.Errorf("a missing cover was asked for again: %d requests", n)
		}
	})
	t.Run("artwork off", func(t *testing.T) {
		fx := newFxService(t)
		fx.cover = fxCoverPNG(t)
		m, _, in := lookupModel(t, fx.client(t), true, localSong)
		m = resized(t, m, 120, 40)
		m = playLocal(m, localSong)
		m = update(m, in.next(t))
		m, _ = press(t, m, "i")
		if hasArt(m) || caaHits(fx) != 0 {
			t.Errorf("artwork off: shows %v, %d cover requests", hasArt(m), caaHits(fx))
		}
	})
	t.Run("ambiguous", func(t *testing.T) {
		twin := playlist.Track{Path: "/music/example-band/twin-song.flac", Title: "Twin Song", Artist: "The Example Band"}
		fx := newFxService(t)
		fx.cover = fxCoverPNG(t)
		m, _, in := lookupModel(t, fx.client(t), true, twin)
		m.SetArtwork((&fakeArt{}).load)
		m = resized(t, m, 120, 40)
		m = playLocal(m, twin)
		m = update(m, in.next(t))
		m, _ = press(t, m, "i")
		if hasArt(m) || caaHits(fx) != 0 {
			t.Errorf("ambiguous: shows %q, %d cover requests", shown(m), caaHits(fx))
		}
	})
}

// A verified release's front that the Cover Art Archive serves as an image
// type but whose bytes are not an image Track Info can decode
// (artwork.Decode) shows no image and no error: Track Info is as it was.
func TestCoverUndecodableKeepsTrackInfo(t *testing.T) {
	fx := newFxService(t)
	fx.cover = []byte("<html>not an image</html>")
	m, _ := coverModel(t, fx, &fakeArt{})
	m, _ = press(t, m, "i")
	if hasArt(m) || m.err != nil || caaHits(fx) != 1 {
		t.Errorf("shows %q, err %v, %d cover requests", shown(m), m.err, caaHits(fx))
	}
}
