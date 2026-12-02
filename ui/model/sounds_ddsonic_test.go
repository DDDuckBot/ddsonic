package model

// ddsonic: Sounds (#47) in the library. Noise plays the way any library
// track does: Enter replaces the queue and plays it alone.

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/internal/noise"
	"github.com/bjarneo/cliamp/library"
)

func TestSoundsPlaysNoiseLikeATrack(t *testing.T) {
	m := newLibraryModel(library.Root(library.Sources{Sounds: true}))
	for _, k := range []string{"enter", "enter", "j", "enter"} { // Sounds, Generated Noise, Pink noise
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
	for _, k := range []string{"enter", "enter", "enter"} { // White noise
		m = libPress(t, m, k)
	}
	m.cachedPos = 83 * time.Second
	line := m.renderTimeStatus()
	if !strings.Contains(line, "01:23") || strings.Contains(line, "/") {
		t.Errorf("time line %q, want 01:23 alone", line)
	}
}
