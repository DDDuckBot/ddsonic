package cmd

// ddsonic (#330): history's human listing draws stored metadata through the
// terminal text sanitizer, like the playlist listings; --json keeps every
// stored value byte for byte.

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/history"
	"github.com/bjarneo/cliamp/playlist"
)

// Benign stored metadata: a line break and a tab inside a title, and
// legitimate non-ASCII text that must reach the screen unchanged.
const (
	historyFixtureTitle  = "Morning\nSide\tA"
	historyFixtureArtist = "Café Ensemble — 東京 ♪"
)

func recordHistoryFixture(t *testing.T) {
	t.Helper()
	store := history.New()
	if store == nil {
		t.Fatal("history store unavailable")
	}
	tr := playlist.Track{Path: "/music/fixture.flac", Title: historyFixtureTitle, Artist: historyFixtureArtist, Album: "Ünïcode Album"}
	if err := store.Record(tr, time.Now().Add(-2*time.Minute)); err != nil {
		t.Fatal(err)
	}
}

func TestHistoryShowDrawsMetadataAsPlainText(t *testing.T) {
	setupTestEnv(t)
	recordHistoryFixture(t)

	out, err := captureStdout(t, func() error { return HistoryShow(0, false) })
	if err != nil {
		t.Fatalf("HistoryShow: %v", err)
	}
	assertTerminalSafe(t, out)
	want := "    1. " + historyFixtureArtist + " - Morning Side A  (2m ago)\n"
	if !strings.HasSuffix(out, want) {
		t.Errorf("history output = %q, want the entry on one line as %q", out, want)
	}
	if lines := strings.Count(out, "\n"); lines != 3 {
		t.Errorf("history output has %d lines, want header, blank line and one entry: %q", lines, out)
	}
}

func TestHistoryJSONKeepsStoredMetadataVerbatim(t *testing.T) {
	setupTestEnv(t)
	recordHistoryFixture(t)

	js, err := captureStdout(t, func() error { return HistoryShow(0, true) })
	if err != nil {
		t.Fatalf("HistoryShow json: %v", err)
	}
	if !json.Valid([]byte(js)) {
		t.Fatalf("history --json is not valid JSON: %q", js)
	}
	// encoding/json escapes the line break and tab and passes UTF-8 through.
	if !strings.Contains(js, `"title": "Morning\nSide\tA"`) || !strings.Contains(js, `"artist": "`+historyFixtureArtist+`"`) {
		t.Errorf("history --json encoding changed: %q", js)
	}
	var got []struct {
		Title  string `json:"title"`
		Artist string `json:"artist"`
		Album  string `json:"album"`
	}
	if err := json.Unmarshal([]byte(js), &got); err != nil || len(got) != 1 {
		t.Fatalf("history --json = %q (%v), want one entry", js, err)
	}
	if got[0].Title != historyFixtureTitle || got[0].Artist != historyFixtureArtist || got[0].Album != "Ünïcode Album" {
		t.Errorf("history --json entry = %+v, want the stored values unchanged", got[0])
	}
}
