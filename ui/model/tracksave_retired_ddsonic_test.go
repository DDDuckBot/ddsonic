package model

// ddsonic: Track Save, which copied the current track into a downloads
// folder (Ctrl+S, the "save" operation), was retired. Ctrl+S does nothing in
// its place, the keymap does not list it, and a "save" request that reaches
// the TUI anyway copies nothing.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/ipc"
	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/ui"
)

// savableTrackModel has a current track that the old Save would have copied:
// a downloaded temporary file. HOME is a fresh folder, so the old default
// destination (~/Music/ddsonic) can be checked for.
func savableTrackModel(t *testing.T) (Model, *playbackFakeEngine, string, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	source := filepath.Join(t.TempDir(), "download.mp3")
	if err := os.WriteFile(source, []byte("synthetic audio"), 0o600); err != nil {
		t.Fatal(err)
	}
	engine := &playbackFakeEngine{}
	pl := playlist.New()
	pl.Add(playlist.Track{Path: source, Title: "Song", Artist: "Artist"})
	pl.SetIndex(0)
	m := Model{player: engine, playlist: pl, vis: ui.NewVisualizer(float64(engine.SampleRate()))}
	return m, engine, home, source
}

func assertNothingSaved(t *testing.T, home, source string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(home, "Music")); !os.IsNotExist(err) {
		t.Errorf("a Music folder appeared (stat: %v)", err)
	}
	entries, err := os.ReadDir(filepath.Dir(source))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("the source's folder holds %d entries, want only the source", len(entries))
	}
	if data, err := os.ReadFile(source); err != nil || string(data) != "synthetic audio" {
		t.Errorf("the source changed: %q, %v", data, err)
	}
}

func TestCtrlSIsInert(t *testing.T) {
	m, engine, home, source := savableTrackModel(t)

	if cmd := m.handleKey(keyMsg(t, "ctrl+s")); cmd != nil {
		t.Errorf("Ctrl+S returned a command")
	}
	if m.status.text != "" {
		t.Errorf("status = %q, want nothing", m.status.text)
	}
	if len(engine.playCalls) != 0 || m.playlist.Len() != 1 || m.playlist.Index() != 0 {
		t.Errorf("Ctrl+S changed playback or the playlist")
	}
	assertNothingSaved(t, home, source)
}

func TestKeymapDoesNotOfferTrackSave(t *testing.T) {
	m := newLayoutTestModel(120, 40)
	for _, e := range m.buildKeymapEntries() {
		if e.key == "Ctrl+S" || strings.Contains(strings.ToLower(e.action), "save/download") {
			t.Errorf("keymap lists %q %q", e.key, e.action)
		}
	}
	for _, c := range commandRegistry {
		for _, k := range c.Keys {
			if k == "ctrl+s" {
				t.Errorf("command registry binds ctrl+s to %q", c.Label)
			}
		}
	}
}

// The server refuses "save" before it reaches the TUI (it is not in the
// registry); were it to arrive, the TUI fails it and copies nothing.
func TestV2SaveCopiesNothing(t *testing.T) {
	m, engine, home, source := savableTrackModel(t)
	jobs := ipc.NewJobStore()
	job, err := jobs.Create("save")
	if err != nil {
		t.Fatal(err)
	}
	updated, cmd := m.Update(V2RequestMsg{Request: ipc.V2Request{Operation: "save"}, Jobs: jobs, JobID: job.ID})
	if cmd != nil {
		t.Errorf("save returned a command")
	}
	done, ok := jobs.Get(job.ID)
	if !ok || done.State != ipc.JobFailed || done.Error == nil || done.Error.Code != ipc.V2ErrorCodeUnavailable {
		t.Fatalf("job = %#v", done)
	}
	if len(engine.playCalls) != 0 || updated.(Model).playlist.Len() != 1 {
		t.Errorf("save changed playback or the playlist")
	}
	assertNothingSaved(t, home, source)
}
