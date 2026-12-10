package model

// ddsonic: the metadata_enrichment setting in Track Info, from synthetic
// fixtures only. Off (the default), Track Info shows the track's own
// artwork, else the station's own (which needs the artwork setting alone,
// dispatch §11), or nothing; it takes no identified artwork, and ends with
// a muted hint; on, the hint is gone and identified artwork is taken.
// Nothing here reaches any service.

import (
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/playlist"
)

const (
	wantHint = "Metadata enrichment disabled"
	ownArt   = "https://art.invalid/own.png" // the source's own cover URL
)

// enrichModel is the queue holding live station A, playing "Artist -
// Song", with its own cover URL ownURL ("" for none), the cursor on it,
// enrichment as on says.
func enrichModel(t *testing.T, f *fakeArt, ownURL string, on bool) Model {
	t.Helper()
	m, eng := newQueueModel(t)
	m.SetFrameBorder(true)
	m.SetArtwork(f.load)
	if on {
		m.SetMetadataEnrichment(true)
	}
	m = resized(t, m, 120, 40)
	a := playlist.Track{Path: radioA, Title: "Station A", Stream: true, Realtime: true, AlbumArtURL: ownURL}
	m.playlist.Replace([]playlist.Track{a})
	m.playlist.SetIndex(0)
	m.plCursor = 0
	m.setPlaybackTrack(a)
	eng.playing = true
	m.streamTitle = "Artist - Song"
	return m
}

// Off by default: identified album artwork is not taken, so Track Info
// shows the source's own artwork, and the station's own when it has none
// or it is missing.
func TestInfoEnrichmentOffShowsOnlyOwnArtwork(t *testing.T) {
	f := &fakeArt{have: map[string]bool{ownArt: true, stationA: true, albumSong: true}}
	m := enrichModel(t, f, ownArt, false)
	m, _ = send(t, m, stationArtworkMsg{station: radioA, url: stationA})
	m, _ = send(t, m, RecordingArtworkMsg{Station: radioA, StreamTitle: "Artist - Song", URL: albumSong})
	m, _ = press(t, m, "i")
	if shown(m) != ownArt || f.calls != 1 {
		t.Fatalf("enrichment off: shows %q after %d loads, want only the source's own artwork", shown(m), f.calls)
	}
	// Taken after the view opened: still not.
	m, _ = send(t, m, RecordingArtworkMsg{Station: radioA, StreamTitle: "Artist - Song", URL: albumSong})
	if shown(m) != ownArt || f.calls != 1 {
		t.Errorf("a later identification shows %q after %d loads", shown(m), f.calls)
	}

	// Not kept while off: turned on afterwards, the earlier inputs stay out.
	m.SetMetadataEnrichment(true)
	m, _ = send(t, m, tickMsg{})
	if shown(m) != ownArt {
		t.Errorf("inputs taken while off show %q once on", shown(m))
	}
	// Taken while on, then turned off: no longer shown.
	m, _ = send(t, m, RecordingArtworkMsg{Station: radioA, StreamTitle: "Artist - Song", URL: albumSong})
	if shown(m) != albumSong {
		t.Fatalf("on: %q, want the identified artwork", shown(m))
	}
	m.SetMetadataEnrichment(false)
	m, _ = send(t, m, tickMsg{})
	if shown(m) != ownArt {
		t.Errorf("turned off: %q, want the source's own artwork", shown(m))
	}

	// The source's own artwork missing: the station's own, not enrichment.
	f = &fakeArt{have: map[string]bool{stationA: true, albumSong: true}}
	m = enrichModel(t, f, ownArt, false)
	m, _ = send(t, m, stationArtworkMsg{station: radioA, url: stationA})
	m, _ = press(t, m, "i")
	if shown(m) != stationA || f.calls != 2 {
		t.Errorf("own artwork missing: shows %q after %d loads, want the station's", shown(m), f.calls)
	}

	// None of its own: the station's own, and no identified artwork.
	f = &fakeArt{have: map[string]bool{stationA: true, albumSong: true}}
	m = enrichModel(t, f, "", false)
	m, _ = send(t, m, stationArtworkMsg{station: radioA, url: stationA})
	m, _ = send(t, m, RecordingArtworkMsg{Station: radioA, StreamTitle: "Artist - Song", URL: albumSong})
	m, _ = press(t, m, "i")
	if shown(m) != stationA || f.calls != 1 {
		t.Errorf("no own artwork: shows %q after %d loads, want the station's", shown(m), f.calls)
	}
	// The identification sent while off is not kept for when it is on.
	m.SetMetadataEnrichment(true)
	m, _ = send(t, m, tickMsg{})
	if shown(m) != stationA || f.calls != 1 {
		t.Errorf("identification taken while off shows %q once on (%d loads)", shown(m), f.calls)
	}
}

// On, the source's own artwork keeps its place: below the identified
// album artwork and above the station artwork, which it falls back to when
// the source's own is missing.
func TestInfoEnrichmentOnKeepsSourcePreference(t *testing.T) {
	f := &fakeArt{have: map[string]bool{ownArt: true, stationA: true}}
	m := enrichModel(t, f, ownArt, true)
	m, _ = send(t, m, stationArtworkMsg{station: radioA, url: stationA})
	m, _ = press(t, m, "i")
	if shown(m) != ownArt {
		t.Fatalf("own and station artwork: %q, want the source's own", shown(m))
	}
	m, _ = send(t, m, RecordingArtworkMsg{Station: radioA, StreamTitle: "Artist - Song", URL: albumSong})
	if shown(m) != ownArt {
		t.Errorf("identified artwork missing: %q, want the source's own", shown(m))
	}

	f = &fakeArt{have: map[string]bool{stationA: true}}
	m = enrichModel(t, f, ownArt, true)
	m, _ = send(t, m, stationArtworkMsg{station: radioA, url: stationA})
	m, _ = press(t, m, "i")
	if shown(m) != stationA {
		t.Errorf("own artwork missing: %q, want the station artwork", shown(m))
	}
}

// Off, Track Info ends with the muted hint, beside artwork or not; on, it
// is gone.
func TestInfoEnrichmentHint(t *testing.T) {
	muted := dimStyle.Render("  " + wantHint)
	for _, tt := range []struct {
		name string
		have map[string]bool
	}{
		{"with artwork", map[string]bool{ownArt: true}},
		{"text only", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeArt{have: tt.have}
			m := enrichModel(t, f, ownArt, false)
			m, _ = press(t, m, "i")
			lines := m.infoLines()
			if lines[len(lines)-1] != muted {
				t.Errorf("last line %q, want the muted hint %q", lines[len(lines)-1], muted)
			}
			if out := stripAnsi(m.View().Content); strings.Count(out, wantHint) != 1 || hasArt(m) != (tt.have != nil) {
				t.Errorf("view (art %v):\n%s", hasArt(m), out)
			}
			checkFrame(t, m, 120, 40)

			m = enrichModel(t, f, ownArt, true)
			m, _ = press(t, m, "i")
			if out := stripAnsi(m.View().Content); strings.Contains(out, "enrichment") || !strings.Contains(out, "Title: Station A") {
				t.Errorf("enrichment on still hints:\n%s", out)
			}
		})
	}
}

// The hint is Track Info's alone: Station Details, and an info view with no
// track, have none.
func TestInfoEnrichmentHintOnlyInTrackInfo(t *testing.T) {
	m := openTrending(t, detailedStation())
	libSelect(t, &m, "Radio Uno")
	m = libPress(t, m, "i")
	if out := viewText(m); !strings.Contains(out, "Station Details") || strings.Contains(out, wantHint) {
		t.Errorf("Station Details:\n%s", out)
	}

	m, _ = newQueueModel(t)
	m.playlist = playlist.New()
	m.showInfo = true
	if lines := strings.Join(m.infoLines(), "\n"); strings.Contains(lines, wantHint) || !strings.Contains(lines, "No track metadata available.") {
		t.Errorf("no track:\n%s", lines)
	}
}
