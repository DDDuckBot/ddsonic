package model

// ddsonic: practical radio artwork (#38, owner direction of 2026-12-10).
// Track Info on the station playing now shows, best first, the image the
// station named for its song, a confirmed album's cover, the station's
// directory favicon, or nothing. The favicon is looked up only for the
// station playing now while Track Info shows it, once per station, and
// fetched through the guard like the broadcaster's image. An image that is
// refused or does not decode is not asked for again, and the next candidate
// shows. Synthetic stations and addresses; no network.

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/bjarneo/cliamp/artwork"
	"github.com/bjarneo/cliamp/playlist"
)

const faviconA = "https://favicons.invalid/a.png"

// fakeFavicons is a directory favicon lookup.
type fakeFavicons struct {
	icons map[string]string // by track Path
	err   error
	asked []string
}

func (f *fakeFavicons) lookup(_ context.Context, t playlist.Track) (string, error) {
	f.asked = append(f.asked, t.Path)
	return f.icons[t.Path], f.err
}

// faviconModel is radioArtModel without station artwork sent, the
// favicons looked up in fav, enrichment as on says.
func faviconModel(t *testing.T, f *fakeArt, fav *fakeFavicons, on bool) (Model, *soundEngine) {
	t.Helper()
	m, eng := newQueueModel(t)
	m.SetFrameBorder(true)
	m.SetArtwork(f.load)
	m.SetMetadataEnrichment(on)
	m.SetStationFavicons(fav.lookup)
	m = resized(t, m, 120, 40)
	a := playlist.Track{Path: radioA, Title: "Station A", Stream: true, Realtime: true}
	b := playlist.Track{Path: radioB, Title: "Station B", Stream: true, Realtime: true}
	m.playlist.Replace([]playlist.Track{a, b})
	m.playlist.SetIndex(0)
	m.plCursor = 0
	m.setPlaybackTrack(a)
	eng.playing = true
	return m, eng
}

// The station playing now shows its directory favicon in Track Info, with
// enrichment off (the artwork setting alone), fetched through the guard;
// it is looked up once.
func TestFaviconShownForStationPlaying(t *testing.T) {
	f := &fakeArt{have: map[string]bool{faviconA: true}}
	fav := &fakeFavicons{icons: map[string]string{radioA: faviconA}}
	m, _ := faviconModel(t, f, fav, false)
	if len(fav.asked) != 0 {
		t.Fatalf("looked up %v before Track Info opened", fav.asked)
	}
	m, _ = press(t, m, "i")
	if shown(m) != faviconA {
		t.Fatalf("Track Info shows %q, want the favicon", shown(m))
	}
	if len(f.refs) != 1 || !f.refs[0].Guarded {
		t.Fatalf("loaded %+v, want the favicon, guarded", f.refs)
	}
	m, _ = press(t, m, "esc")
	m, _ = press(t, m, "i")
	if len(fav.asked) != 1 || f.calls != 1 || shown(m) != faviconA {
		t.Errorf("reopened: %d lookups, %d loads, shows %q; want one each, the favicon", len(fav.asked), f.calls, shown(m))
	}
}

// Nothing is looked up for a station that is not playing (a browse row,
// no prefetch), with artwork off, or while Track Info is closed.
func TestFaviconOnlyForCurrentPlayback(t *testing.T) {
	f := &fakeArt{have: map[string]bool{faviconA: true}}
	fav := &fakeFavicons{icons: map[string]string{radioA: faviconA, radioB: faviconA}}
	m, eng := faviconModel(t, f, fav, true)
	m.plCursor = 1 // B, not playing
	m, _ = press(t, m, "i")
	if len(fav.asked) != 0 || hasArt(m) {
		t.Fatalf("B not playing: looked up %v, shows %q", fav.asked, shown(m))
	}
	m, _ = press(t, m, "esc")
	m.plCursor = 0
	eng.playing = false
	m, _ = press(t, m, "i")
	if len(fav.asked) != 0 {
		t.Fatalf("A stopped: looked up %v", fav.asked)
	}
	m, _ = press(t, m, "esc")
	eng.playing = true
	m, _ = send(t, m, tickMsg{})
	if len(fav.asked) != 0 {
		t.Fatalf("Track Info closed: looked up %v", fav.asked)
	}

	off := &fakeFavicons{icons: map[string]string{radioA: faviconA}}
	m, _ = faviconModel(t, f, off, true)
	m.SetArtwork(nil)
	m, _ = press(t, m, "i")
	if len(off.asked) != 0 {
		t.Errorf("artwork off: looked up %v", off.asked)
	}
}

// A station that starts playing while Track Info is open on it has its
// favicon looked up then.
func TestFaviconLookedUpWhenPlaybackStartsUnderTheView(t *testing.T) {
	f := &fakeArt{have: map[string]bool{faviconA: true}}
	fav := &fakeFavicons{icons: map[string]string{radioA: faviconA}}
	m, eng := faviconModel(t, f, fav, false)
	eng.playing = false
	m, _ = press(t, m, "i")
	eng.playing = true
	m, _ = send(t, m, tickMsg{})
	if len(fav.asked) != 1 || shown(m) != faviconA {
		t.Fatalf("started under the view: %d lookups, shows %q", len(fav.asked), shown(m))
	}
}

// No favicon, a failed lookup, or a favicon the guard refuses or that does
// not decode (an .ico, say) shows nothing and is not asked for again.
func TestFaviconFallbacks(t *testing.T) {
	for name, tt := range map[string]struct {
		fav  *fakeFavicons
		errs map[string]error
	}{
		"none":        {&fakeFavicons{}, nil},
		"lookup fail": {&fakeFavicons{err: errors.New("synthetic: directory closed")}, nil},
		"not an url":  {&fakeFavicons{icons: map[string]string{radioA: "data:image/png;base64,AA=="}}, nil},
		"refused":     {&fakeFavicons{icons: map[string]string{radioA: faviconA}}, map[string]error{faviconA: fmt.Errorf("synthetic: %w", artwork.ErrRefused)}},
		"undecodable": {&fakeFavicons{icons: map[string]string{radioA: faviconA}}, map[string]error{faviconA: fmt.Errorf("synthetic: %w", artwork.ErrUndecodable)}},
	} {
		f := &fakeArt{errs: tt.errs}
		m, _ := faviconModel(t, f, tt.fav, false)
		m, _ = press(t, m, "i")
		if hasArt(m) {
			t.Errorf("%s: shows %q", name, shown(m))
		}
		calls := f.calls
		m, _ = press(t, m, "esc")
		m, _ = press(t, m, "i")
		if f.calls != calls || len(tt.fav.asked) != 1 || hasArt(m) {
			t.Errorf("%s: reopened: %d loads (was %d), %d lookups, shows %q; want none again", name, f.calls, calls, len(tt.fav.asked), shown(m))
		}
	}
}

// The broadcaster's image is ahead of the favicon; refused or undecodable,
// the favicon shows, and the broadcaster's image is not asked for again.
func TestBroadcasterFallsBackToFavicon(t *testing.T) {
	for _, cause := range []error{artwork.ErrRefused, artwork.ErrUndecodable, artwork.ErrNone} {
		f := &fakeArt{have: map[string]bool{faviconA: true, broadcasterArt: true}, errs: map[string]error{broadcasterArt: fmt.Errorf("synthetic: %w", cause)}}
		fav := &fakeFavicons{icons: map[string]string{radioA: faviconA}}
		m, eng := faviconModel(t, f, fav, false)
		m.streamRequest = streamRequestRecord{gen: m.requests.stream, path: radioA, station: radioA, state: streamRequestStarted}
		eng.titleEvidence = withArtwork(installed(31, m.requests.stream, radioA, 1, "Artist - Song"), synthBroadcasterArt)
		m, _ = press(t, m, "i")
		if shown(m) != faviconA {
			t.Errorf("%v: shows %q, want the favicon", cause, shown(m))
		}
		calls := f.calls
		m, _ = press(t, m, "esc")
		m, _ = press(t, m, "i")
		if f.calls != calls || shown(m) != faviconA {
			t.Errorf("%v: reopened: %d loads (was %d), shows %q", cause, f.calls, calls, shown(m))
		}
	}
}

// A favicon answered for a station no longer playing is kept for it, not
// shown for the station playing now.
func TestLateFaviconStaysWithItsStation(t *testing.T) {
	f := &fakeArt{have: map[string]bool{faviconA: true}}
	fav := &fakeFavicons{}
	m, _ := faviconModel(t, f, fav, false)
	b := m.playlist.Tracks()[1]
	m.setPlaybackTrack(b)
	m.plCursor = 1
	m, _ = press(t, m, "i")
	m, _ = send(t, m, stationArtworkMsg{station: radioA, url: faviconA}) // A's, late
	if hasArt(m) {
		t.Fatalf("B playing shows %q, A's favicon", shown(m))
	}
}
