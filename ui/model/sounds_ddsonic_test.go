package model

// ddsonic: Sounds (#47) in the library. Noise plays the way any library
// track does: Enter replaces the queue and plays it alone.

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/catalog/sqlite"
	"github.com/bjarneo/cliamp/internal/ambient"
	"github.com/bjarneo/cliamp/internal/noise"
	"github.com/bjarneo/cliamp/library"
)

func TestSoundsPlaysNoiseLikeATrack(t *testing.T) {
	m := newLibraryModel(library.Root(library.Sources{Sounds: true}))
	for _, k := range []string{"enter", "j", "enter", "j", "enter"} { // Sounds, Generated Noise, Pink noise
		m = libPress(t, m, k)
	}
	if got := libCrumb(m); got != "Music / Sounds / Generated Noise" {
		t.Fatalf("breadcrumb %q", got)
	}
	eng := m.player.(*playbackFakeEngine)
	if !slices.Equal(eng.playCalls, []string{noise.URI(noise.Pink)}) || eng.stopCalls == 0 {
		t.Fatalf("play calls %v after %d stops, want pink noise after stopping what played", eng.playCalls, eng.stopCalls)
	}
	if m.playlist.Len() != 4 || m.playlist.Index() != 1 {
		t.Errorf("queue %d at %d, want the four colors at pink", m.playlist.Len(), m.playlist.Index())
	}
	if row := m.libSourceRow(40); !strings.Contains(row, "Sounds") {
		t.Errorf("SRC row %q, want Sounds", row)
	}

	// The info view says what it is, in the words of the description.
	m.plCursor = m.playlist.Index()
	info := map[string]string{}
	for _, f := range m.metadataFields() {
		info[f.label] = f.value
	}
	if info["Title"] != "Pink noise" || info["Type"] != "Generated noise" || info["About"] != noise.Pink.Description() {
		t.Errorf("info %v", info)
	}

	// Quitting while noise plays saves nothing to resume.
	eng.position = 90 * time.Second
	m.quit()
	if path, secs, _ := m.ResumeState(); path != "" || secs != 0 {
		t.Errorf("resume state %q at %d s, want none", path, secs)
	}
}

// Noise has no length: the time line shows how long it has played, not a
// duration of 00:00.
func TestSoundsTimeHasNoLength(t *testing.T) {
	m := newLibraryModel(library.Root(library.Sources{Sounds: true}))
	for _, k := range []string{"enter", "j", "enter", "enter"} { // White noise
		m = libPress(t, m, k)
	}
	m.cachedPos = 83 * time.Second
	line := m.renderTimeStatus()
	if !strings.Contains(line, "01:23") || strings.Contains(line, "/") {
		t.Errorf("time line %q, want 01:23 alone", line)
	}
}

// An ambient recording plays the way a stream does: off the Update
// goroutine, since its first play downloads it, showing Buffering until it
// starts. It is a Sound with no length, and the info view says what it is.
func TestSoundsPlaysAmbientRecordingOffUpdate(t *testing.T) {
	m := newLibraryModel(library.Root(library.Sources{Sounds: true, AmbientSounds: ambient.Recordings}))
	for _, k := range []string{"enter", "enter", "j"} { // Sounds, Ambient Sounds, Boat
		m = libPress(t, m, k)
	}
	m, cmd := libPlay(t, m)
	if got := libCrumb(m); got != "Music / Sounds / Ambient Sounds" {
		t.Fatalf("breadcrumb %q", got)
	}
	eng := m.player.(*playbackFakeEngine)
	boat := ambient.URI(ambient.Recordings[1])
	if len(eng.playCalls) != 0 || !m.buffering {
		t.Fatalf("play calls %v, buffering %v; want the start left to a command", eng.playCalls, m.buffering)
	}
	msg := streamPlayedFrom(t, cmd)
	if msg.path != boat || !slices.Equal(eng.playCalls, []string{boat}) {
		t.Fatalf("started %q, play calls %v; want Boat", msg.path, eng.playCalls)
	}
	updated, _ := m.Update(msg)
	m = updated.(Model)
	if m.buffering || m.err != nil {
		t.Fatalf("after start: buffering %v, err %v", m.buffering, m.err)
	}
	if m.playlist.Len() != len(ambient.Recordings) || m.playlist.Index() != 1 {
		t.Errorf("queue %d at %d, want the recordings at Boat", m.playlist.Len(), m.playlist.Index())
	}
	if row := m.libSourceRow(40); !strings.Contains(row, "Sounds") {
		t.Errorf("SRC row %q, want Sounds", row)
	}
	m.plCursor = m.playlist.Index()
	info := map[string]string{}
	for _, f := range m.metadataFields() {
		info[f.label] = f.value
	}
	if info["Title"] != "Boat" || info["Type"] != "Ambient recording" || info["Credit"] != "Falcet, CC0 1.0; edited by Porrumentzio for Blanket" {
		t.Errorf("info %v", info)
	}
	m.cachedPos = 83 * time.Second
	if line := m.renderTimeStatus(); !strings.Contains(line, "01:23") || strings.Contains(line, "/") {
		t.Errorf("time line %q, want 01:23 alone", line)
	}
}

// A recording that cannot play says why.
func TestSoundsAmbientFailureIsShown(t *testing.T) {
	m := newLibraryModel(library.Root(library.Sources{Sounds: true, AmbientSounds: ambient.Recordings}))
	for _, k := range []string{"enter", "enter"} { // Sounds, Ambient Sounds
		m = libPress(t, m, k)
	}
	m, cmd := libPlay(t, m) // Birds
	msg := streamPlayedFrom(t, cmd)
	msg.err = errors.New("Birds: download failed: the server answered 404 Not Found")
	updated, _ := m.Update(msg)
	m = updated.(Model)
	if m.buffering || m.err == nil || !strings.Contains(m.err.Error(), "download failed") {
		t.Fatalf("buffering %v, err %v; want the failure shown", m.buffering, m.err)
	}
}

// libPlay presses Enter on a track and returns, unrun, the command its
// play leaves.
func libPlay(t *testing.T, m Model) (Model, tea.Cmd) {
	t.Helper()
	updated, cmd := m.Update(libKey("enter"))
	return updated.(Model), cmd
}

// Search finds a recording in Sounds' tab before it is ever downloaded,
// starting nothing, and Enter plays it as browsing does: the recordings
// queued from it, started off Update, with Sounds as its source and its
// description in track info.
func TestSoundsSearchPlaysARecording(t *testing.T) {
	store, err := sqlite.Open(context.Background(), filepath.Join(t.TempDir(), "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	m := newLibraryModel(library.Root(library.Sources{Radio: &plainProv{}, Catalog: store, Sounds: true, AmbientSounds: ambient.Recordings}))
	m = libEnter(t, m, "Search")
	m = typeText(t, m, "cockpit")
	eng := m.player.(*playbackFakeEngine)
	if got := libRowTitles(m); !slices.Equal(got, []string{"Spaceship 1", "Spaceship 2"}) || m.lib.searchTab != library.SoundsSource {
		t.Fatalf("results %v in tab %q, want the spaceships in Sounds", got, m.lib.searchTab)
	}
	if tabs := libSearchTabLine(m); !strings.Contains(tabs, "Radio") || strings.Index(tabs, "Radio") > strings.Index(tabs, "[Sounds]") {
		t.Errorf("tab strip %q, want Radio, then Sounds shown", tabs)
	}
	m = libPress(t, m, "enter")
	m = libPress(t, m, "j")
	if len(eng.playCalls) != 0 || m.buffering {
		t.Fatalf("play calls %v, buffering %v; search started something", eng.playCalls, m.buffering)
	}

	m, cmd := libPlay(t, m)
	updated, cmd := m.Update(cmd())
	m = updated.(Model)
	spaceship := ambient.URI(ambient.Recordings[7])
	if msg := streamPlayedFrom(t, cmd); msg.path != spaceship || !slices.Equal(eng.playCalls, []string{spaceship}) {
		t.Fatalf("started %q, play calls %v; want Spaceship 2", msg.path, eng.playCalls)
	}
	if m.playlist.Len() != len(ambient.Recordings) || m.playlist.Index() != 7 {
		t.Errorf("queue %d at %d, want the recordings at Spaceship 2", m.playlist.Len(), m.playlist.Index())
	}
	if row := m.libSourceRow(40); !strings.Contains(row, "Sounds") {
		t.Errorf("SRC row %q, want Sounds", row)
	}
	m.plCursor = m.playlist.Index()
	info := map[string]string{}
	for _, f := range m.metadataFields() {
		info[f.label] = f.value
	}
	if info["Title"] != "Spaceship 2" || info["Type"] != "Ambient recording" || info["About"] != "Low spacecraft cockpit machinery and air rumble" || info["Credit"] != "Tim Verberne, CC0 1.0" {
		t.Errorf("info %v", info)
	}
}
