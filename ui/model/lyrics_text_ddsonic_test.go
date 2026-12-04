package model

// ddsonic: lyric lines from providers and file tags pass through the shared
// terminal text sanitizer before they are drawn, in synced and plain modes.

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/bjarneo/cliamp/lyrics"
	"github.com/bjarneo/cliamp/playlist"
)

func TestLyricLineText(t *testing.T) {
	tests := []struct{ in, want string }{
		{"Ordinary line", "Ordinary line"},
		{"Évora — Café, 夜の歌", "Évora — Café, 夜の歌"},
		{"", "♪"},
		{"bell\x07here", "bellhere"},
		{"nul\x00del\x7f", "nuldel"},
		{"c1\u0085mark", "c1mark"},
		{"tab\tinside", "tab inside"},
		{"\x07", "♪"},
	}
	for _, tt := range tests {
		if got := lyricLineText(tt.in); got != tt.want {
			t.Errorf("lyricLineText(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

// renderedLyricLines returns the plain text of each drawn lyric row.
func renderedLyricLines(m Model) []string {
	var rows []string
	for _, row := range strings.Split(m.renderLyricsBody(), "\n") {
		if text := strings.TrimSpace(ansi.Strip(row)); text != "" {
			rows = append(rows, text)
		}
	}
	return rows
}

func assertLyricRows(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("rows = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("row %d = %q, want %q", i, got[i], want[i])
		}
	}
	for _, row := range got {
		if strings.ContainsFunc(row, func(r rune) bool { return r == 0x07 || r == 0x00 || r == 0x7f || r == 0x85 }) {
			t.Errorf("row %q still carries a control character", row)
		}
	}
}

func lyricsTextTestModel(position time.Duration) Model {
	m := keybindingTestModel()
	m.plVisible = 10
	m.lyrics.visible = true
	m.playlist.Replace([]playlist.Track{{Title: "Song", Artist: "Artist", Path: "/tmp/song.flac", DurationSecs: 180}})
	m.playlist.SetIndex(0)
	m.player.(*playbackFakeEngine).position = position
	return m
}

func TestLyricsViewSanitizesPlainLyrics(t *testing.T) {
	m := lyricsTextTestModel(0)
	m.lyrics.lines = []lyrics.Line{
		{Text: "First\x07 line"},
		{Text: ""},
		{Text: "Café — 夜\x00"},
	}
	if m.lyricsHaveTimestamps() {
		t.Fatal("plain lyrics must not count as synced")
	}
	assertLyricRows(t, renderedLyricLines(m), []string{"First line", "♪", "Café — 夜"})
}

func TestLyricsViewSanitizesSyncedLyrics(t *testing.T) {
	m := lyricsTextTestModel(3 * time.Second)
	m.lyrics.lines = []lyrics.Line{
		{Start: 1 * time.Second, Text: "Early\x7f line"},
		{Start: 2 * time.Second, Text: ""},
		{Start: 3 * time.Second, Text: "Now\u0085 sung"},
		{Start: 4 * time.Second, Text: "Later 夜"},
	}
	if !m.lyricsSyncable() || !m.lyricsHaveTimestamps() {
		t.Fatal("test lyrics must render in synced mode")
	}
	assertLyricRows(t, renderedLyricLines(m), []string{"Early line", "♪", "Now sung", "Later 夜"})

	// The active line is still the one whose timestamp was reached.
	body := m.renderLyricsBody()
	want := playlistSelectedStyle.Render("  " + "Now sung")
	if !strings.Contains(body, want) {
		t.Errorf("synced view %q does not highlight %q", body, "Now sung")
	}
}
