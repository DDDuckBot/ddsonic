package main

// ddsonic (#330): status draws the snapshot's text fields through the
// terminal text sanitizer, as the playlist listings do; status --json keeps
// the snapshot byte for byte.

import (
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/internal/appdir"
	"github.com/bjarneo/cliamp/ipc"
)

// statusFixture is benign player metadata: a line break and a tab in the
// title and repeat mode, and legitimate non-ASCII text in the artist and EQ
// preset that must reach the screen unchanged.
func statusFixture() ipc.RuntimeSnapshot {
	shuffle := false
	return ipc.RuntimeSnapshot{
		State: "playing",
		Track: &ipc.TrackInfo{Title: "Morning\nSide\tA", Artist: "Café Ensemble — 東京 ♪", Path: "/m/a.flac",
			ProviderMeta: map[string]string{appdir.Name + ".source": "spotify"}},
		Volume: -6, Shuffle: &shuffle, Repeat: "all\n", EQPreset: "Bässe\tWarm",
	}
}

func TestBinaryStatusDrawsSnapshotTextAsPlainLines(t *testing.T) {
	bin := builtDdsonic(t)
	dir := serveSnapshot(t, statusFixture())
	stdout, stderr, exit := runDdsonic(t, bin, dir, "status")
	if exit != 0 || stderr != "" {
		t.Fatalf("status = exit %d, stderr %q", exit, stderr)
	}
	for i, r := range stdout {
		if r != '\n' && (r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f)) {
			t.Fatalf("status output has control character %U at byte %d: %q", r, i, stdout)
		}
	}
	want := "State: playing\n" +
		"Track: Morning Side A\n" +
		"Artist: Café Ensemble — 東京 ♪\n" +
		"Source: Spotify\n" +
		"Volume: -6 dB\n" +
		"Shuffle: off\n" +
		"Repeat: all \n" +
		"EQ: Bässe Warm\n"
	if stdout != want {
		t.Errorf("status =\n%q\nwant\n%q", stdout, want)
	}
}

// The JSON form of the same snapshot passes the fields through as sent.
func TestBinaryStatusJSONKeepsSnapshotTextVerbatim(t *testing.T) {
	bin := builtDdsonic(t)
	dir := serveSnapshot(t, statusFixture())
	stdout, stderr, exit := runDdsonic(t, bin, dir, "status", "--json")
	if exit != 0 || stderr != "" {
		t.Fatalf("status --json = exit %d, stderr %q", exit, stderr)
	}
	for _, field := range []string{
		`"title": "Morning\nSide\tA"`,
		`"artist": "Café Ensemble — 東京 ♪"`,
		`"repeat": "all\n"`,
		`"eq_preset": "Bässe\tWarm"`,
	} {
		if !strings.Contains(stdout, field) {
			t.Errorf("status --json lacks %s:\n%s", field, stdout)
		}
	}
}
