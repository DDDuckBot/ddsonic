package model

// ddsonic: the info view's artwork for live radio (#38), from synthetic
// fixtures only: album artwork identified for the recording playing now,
// else the station artwork its provider may show, else none.

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/artwork"
	"github.com/bjarneo/cliamp/playlist"
)

const (
	radioA    = "https://radio.invalid/a"
	radioB    = "https://radio.invalid/b"
	stationA  = "https://radio.invalid/a.png" // A's permitted station artwork
	albumSong = "https://art.invalid/song.png"
	albumNext = "https://art.invalid/next.png"
)

// radioArtModel is the queue holding live stations A (with station
// artwork) and B (without), A playing "Artist - Song", the cursor on A.
func radioArtModel(t *testing.T, f *fakeArt) (Model, *soundEngine) {
	t.Helper()
	m, eng := newQueueModel(t)
	m.SetFrameBorder(true)
	m.SetArtwork(f.load)
	m = resized(t, m, 120, 40)
	a := playlist.Track{Path: radioA, Title: "Station A", Stream: true, Realtime: true,
		ProviderMeta: map[string]string{artwork.StationArtMeta: stationA}}
	b := playlist.Track{Path: radioB, Title: "Station B", Stream: true, Realtime: true}
	m.playlist.Replace([]playlist.Track{a, b})
	m.playlist.SetIndex(0)
	m.plCursor = 0
	m.setPlaybackTrack(a)
	eng.playing = true
	m.streamTitle = "Artist - Song"
	return m, eng
}

// send hands m msg and delivers what follows, as the program would.
func send(t *testing.T, m Model, msg tea.Msg) (Model, string) {
	t.Helper()
	updated, cmd := m.Update(msg)
	return deliver(t, updated.(Model), cmd)
}

// shown is the key of the artwork the info view shows, or "".
func shown(m Model) string {
	if !hasArt(m) {
		return ""
	}
	_, key := m.libInfoArt()
	return key
}

func TestInfoShowsStationArtwork(t *testing.T) {
	f := &fakeArt{have: map[string]bool{stationA: true}}
	m, _ := radioArtModel(t, f)
	m, raw := press(t, m, "i")
	if shown(m) != stationA || !strings.Contains(raw, "f=100") {
		t.Fatalf("station A shows %q (sent %q), want its station artwork", shown(m), raw)
	}
	checkFrame(t, m, 120, 40)
	if out := stripAnsi(m.View().Content); !strings.Contains(out, "Playing: Artist - Song") {
		t.Errorf("the metadata is gone:\n%s", out)
	}
	for _, msg := range []tea.Msg{tickMsg{}, seekTickMsg{}} {
		if _, raw := send(t, m, msg); strings.Contains(raw, "\x1b_G") || f.calls != 1 {
			t.Errorf("%T sent %q after %d loads", msg, raw, f.calls)
		}
	}
	// Station B has none: nothing, not A's.
	m, _ = press(t, m, "esc")
	m, _ = press(t, m, "j")
	m, _ = press(t, m, "i")
	if hasArt(m) {
		t.Errorf("station B shows %q", shown(m))
	}
}

// Album artwork identified for the recording playing now comes first, and
// only while that recording plays: the next song, a stop, or another
// station falls back to the station artwork or nothing.
func TestInfoRecordingArtworkFirstAndNeverStale(t *testing.T) {
	f := &fakeArt{have: map[string]bool{stationA: true, albumSong: true, albumNext: true}}
	m, eng := radioArtModel(t, f)
	m, _ = press(t, m, "i")
	if shown(m) != stationA {
		t.Fatalf("before identification: %q, want the station artwork", shown(m))
	}
	m, raw := send(t, m, RecordingArtworkMsg{Station: radioA, StreamTitle: "Artist - Song", URL: albumSong})
	if shown(m) != albumSong || !strings.Contains(raw, "f=100") {
		t.Fatalf("identified: %q (sent %q), want the album artwork", shown(m), raw)
	}

	// Identifications for another song or station are not taken.
	for _, msg := range []RecordingArtworkMsg{
		{Station: radioA, StreamTitle: "Someone - Else", URL: albumNext},
		{Station: radioB, StreamTitle: "Artist - Song", URL: albumNext},
		{Station: radioA, StreamTitle: "", URL: albumNext},
	} {
		if m, _ = send(t, m, msg); shown(m) != albumSong {
			t.Errorf("%+v replaced the artwork with %q", msg, shown(m))
		}
	}

	// The next song on the station: back to the station artwork, and a late
	// identification of the previous song is not taken.
	m.streamTitle = "Other - Tune"
	m, _ = send(t, m, tickMsg{})
	if shown(m) != stationA {
		t.Errorf("next song: %q, want the station artwork", shown(m))
	}
	m, _ = send(t, m, RecordingArtworkMsg{Station: radioA, StreamTitle: "Artist - Song", URL: albumSong})
	if shown(m) != stationA {
		t.Errorf("a late identification shows %q", shown(m))
	}
	m, _ = send(t, m, RecordingArtworkMsg{Station: radioA, StreamTitle: "Other - Tune", URL: albumNext})
	if shown(m) != albumNext {
		t.Errorf("next song identified: %q", shown(m))
	}

	// Stopped: the recording is no longer playing.
	eng.playing = false
	m, _ = send(t, m, tickMsg{})
	if shown(m) != stationA {
		t.Errorf("stopped: %q, want the station artwork", shown(m))
	}
	eng.playing = true
	m, _ = send(t, m, tickMsg{})
	if shown(m) != albumNext {
		t.Errorf("playing again: %q", shown(m))
	}

	// Another station selected: never A's artwork.
	m, _ = press(t, m, "esc")
	m, _ = press(t, m, "j")
	m, _ = press(t, m, "i")
	if hasArt(m) {
		t.Errorf("station B shows %q", shown(m))
	}
}

// Starting playback forgets the previous identification: the same station
// playing the same title again shows its station artwork until identified
// anew. Another source's track shows its own artwork.
func TestInfoRecordingArtworkClearedByPlayback(t *testing.T) {
	f := &fakeArt{have: map[string]bool{stationA: true, albumSong: true, "https://i.invalid/cover": true}}
	m, _ := radioArtModel(t, f)
	m, _ = press(t, m, "i")
	m, _ = send(t, m, RecordingArtworkMsg{Station: radioA, StreamTitle: "Artist - Song", URL: albumSong})
	if shown(m) != albumSong {
		t.Fatalf("identified: %q", shown(m))
	}
	m, _ = press(t, m, "esc")
	m, _ = press(t, m, "enter") // plays station A again
	m.streamTitle = "Artist - Song"
	m, _ = press(t, m, "i")
	if shown(m) != stationA {
		t.Errorf("replayed: %q, want the station artwork", shown(m))
	}

	// The queue replaced by another source under the open view.
	m.playlist.Replace([]playlist.Track{{Path: "spotify:track:x", Title: "X", AlbumArtURL: "https://i.invalid/cover"}})
	m.plCursor = 0
	m, _ = send(t, m, tickMsg{})
	if shown(m) != "https://i.invalid/cover" {
		t.Errorf("another source: %q, want its album artwork", shown(m))
	}
}

// Identified album artwork that turns out to have no image falls back to
// the station artwork.
func TestInfoMissingAlbumArtworkFallsBackToStation(t *testing.T) {
	f := &fakeArt{have: map[string]bool{stationA: true}}
	m, _ := radioArtModel(t, f)
	m, _ = press(t, m, "i")
	m, _ = send(t, m, RecordingArtworkMsg{Station: radioA, StreamTitle: "Artist - Song", URL: albumSong})
	if shown(m) != stationA || f.calls != 2 {
		t.Errorf("album artwork missing: %q after %d loads, want the station artwork", shown(m), f.calls)
	}
}

// With artwork off nothing loads, an identification is ignored, and the
// view is cliamp's.
func TestInfoRadioArtworkOff(t *testing.T) {
	f := &fakeArt{have: map[string]bool{stationA: true, albumSong: true}}
	m, _ := radioArtModel(t, f)
	m.SetArtwork(nil)
	m, raw := press(t, m, "i")
	m, more := send(t, m, RecordingArtworkMsg{Station: radioA, StreamTitle: "Artist - Song", URL: albumSong})
	if hasArt(m) || f.calls != 0 || strings.Contains(raw+more, "\x1b_G") {
		t.Errorf("artwork off: shows %v after %d loads, sent %q", hasArt(m), f.calls, raw+more)
	}
}
