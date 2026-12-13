package model

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/ui"
)

type savedPlaybackContext struct {
	track    playlist.Track
	tracks   []playlist.Track
	index    int
	position int
}

func (s *savedPlaybackContext) save(track playlist.Track, position int, tracks []playlist.Track, index int) {
	s.track, s.position, s.tracks, s.index = track, position, tracks, index
}

func (s savedPlaybackContext) check(t *testing.T, tracks []playlist.Track, index int) {
	t.Helper()
	if s.index != index || s.track.Path != tracks[index].Path || !reflect.DeepEqual(s.tracks, tracks) {
		t.Fatalf("saved track %q, index %d, context %+v; want index %d in %+v", s.track.Path, s.index, s.tracks, index, tracks)
	}
}

func advancePlaybackContext(m Model, engine *playbackFakeEngine, gapless bool) Model {
	if gapless {
		engine.gaplessAdvanced = true
		updated, _ := m.Update(tickMsg(time.Now()))
		return updated.(Model)
	}
	m.nextTrack()
	return m
}

func TestPlaybackContextOverlappingReplacement(t *testing.T) {
	for _, gapless := range []bool{false, true} {
		t.Run(fmt.Sprintf("gapless=%t", gapless), func(t *testing.T) {
			old := []playlist.Track{{Path: "a.mp3"}, {Path: "b.mp3"}}
			pl := playlist.New()
			pl.Add(old...)
			engine := &playbackFakeEngine{position: 19 * time.Second}
			m := Model{player: engine, playlist: pl, provider: commandsTestProvider{name: "Test"}, vis: ui.NewVisualizer(44100)}
			m.SetVisualizer("none")
			var saved savedPlaybackContext
			m.SetResumeSaver(saved.save)
			m.playCurrentTrack()
			saved.check(t, old, 0)

			// Even an entry carrying the old source must get fresh replacement provenance.
			replacement := []playlist.Track{pl.Tracks()[1], {Path: "c.mp3"}}
			m.replacePlayerPlaylist(replacement)
			if !m.playbackDetached {
				t.Fatal("replacement did not detach the playing track")
			}
			m.cachedPos = engine.position
			m.tickResumeSave(m.lastResumeSave.Add(resumeSaveInterval))
			saved.check(t, old, 0)
			detached := m
			detached.quit()
			if context, index := detached.ResumeContext(); index != 0 || !reflect.DeepEqual(context, old) {
				t.Fatalf("detached quit context = (%+v, %d), want old source", context, index)
			}

			m = advancePlaybackContext(m, engine, gapless)
			if m.playbackDetached || m.playingTrack.Path != "b.mp3" {
				t.Fatalf("replacement activation = detached:%t track:%q", m.playbackDetached, m.playingTrack.Path)
			}
			saved.check(t, []playlist.Track{old[1], {Path: "c.mp3"}}, 0)
		})
	}
}

func TestDuplicatePlaybackContextPersistenceAndRestore(t *testing.T) {
	for _, attached := range []bool{false, true} {
		t.Run(fmt.Sprintf("attached=%t", attached), func(t *testing.T) {
			tracks := []playlist.Track{{Path: "a.mp3"}, {Path: "b.mp3"}, {Path: "a.mp3"}, {Path: "c.mp3"}}
			pl := playlist.New()
			engine := &playbackFakeEngine{}
			m := Model{player: engine, playlist: pl, vis: ui.NewVisualizer(44100)}
			var saved savedPlaybackContext
			if attached {
				pl.Add(tracks...)
			}
			m.SetResumeSaver(saved.save)
			if !attached {
				pl.Add(tracks...)
			}
			pl.SetIndex(2)
			m.playCurrentTrack()
			saved.check(t, tracks, 2)

			// Moving the selection to the other A must not change the active entry.
			pl.SetIndex(0)
			engine.position = 17 * time.Second
			m.cachedPos = engine.position
			m.tickResumeSave(m.lastResumeSave.Add(resumeSaveInterval))
			saved.check(t, tracks, 2)
			if saved.position != 17 {
				t.Fatalf("periodic save position = %d, want 17", saved.position)
			}
			m.quit()
			context, index := m.ResumeContext()
			if index != 2 || !reflect.DeepEqual(context, tracks) {
				t.Fatalf("quit context = (%+v, %d), want duplicate at index 2", context, index)
			}

			data, err := json.Marshal(context)
			if err != nil {
				t.Fatal(err)
			}
			var restored []playlist.Track
			if err := json.Unmarshal(data, &restored); err != nil {
				t.Fatal(err)
			}
			pl = playlist.New()
			pl.Add(restored...)
			engine = &playbackFakeEngine{}
			m = Model{player: engine, playlist: pl, vis: ui.NewVisualizer(44100)}
			m.SetResumeSaver(saved.save)
			m.SetInitialTrack(index)
			m.SetResume(tracks[index].Path, 17)
			if pl.Index() != 2 || len(engine.playCalls) != 0 {
				t.Fatal("restore did not select the duplicate without playback")
			}
			m.playCurrentTrack()
			saved.check(t, tracks, 2)
			if saved.position != 17 {
				t.Fatalf("restored save position = %d, want 17", saved.position)
			}
			m.nextTrack()
			saved.check(t, tracks, 3)
		})
	}
}

func TestSetResumeSaverPreservesPlaylistState(t *testing.T) {
	pl := playlist.New()
	pl.Add(playlist.Track{Path: "a"}, playlist.Track{Path: "b"}, playlist.Track{Path: "c"}, playlist.Track{Path: "d"})
	pl.SetIndex(2)
	pl.ToggleShuffle()
	pl.SetRepeat(playlist.RepeatAll)
	pl.Queue(3)
	pl.Queue(1)
	pl.Next()
	want := playlist.New()
	want.Restore(pl.Snapshot())
	m := Model{playlist: pl}
	m.SetResumeSaver(func(playlist.Track, int, []playlist.Track, int) {})
	if pl.Index() != want.Index() || !pl.CurrentIsQueued() || !pl.Shuffled() || pl.Repeat() != playlist.RepeatAll || pl.QueueLen() != 1 {
		t.Fatal("enabling context tracking changed playback state")
	}
	for range 4 {
		gotTrack, gotOK := pl.Next()
		wantTrack, wantOK := want.Next()
		if gotOK != wantOK || gotTrack.Path != wantTrack.Path || pl.Index() != want.Index() {
			t.Fatalf("playback order changed: got %q, want %q", gotTrack.Path, wantTrack.Path)
		}
		if context, index := gotTrack.PlaybackContext(); len(context) != 4 || index != pl.Index() {
			t.Fatalf("initial track context = (%+v, %d), want original entry", context, index)
		}
	}
}

func TestPlaybackContextSelectionWithoutSaver(t *testing.T) {
	tracks := []playlist.Track{{Path: "a.mp3"}, {Path: "b.mp3"}, {Path: "a.mp3"}}
	pl := playlist.New()
	pl.Add(tracks...)
	m := Model{player: &playbackFakeEngine{position: time.Second}, playlist: pl}
	m.SetInitialTrack(2)
	pl.SetIndex(0)
	m.playCurrentTrack()
	m.quit()
	if context, index := m.ResumeContext(); index != 0 || !reflect.DeepEqual(context, tracks) {
		t.Fatalf("quit context = (%+v, %d), want active duplicate at index 0", context, index)
	}
}
