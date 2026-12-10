package model

// ddsonic (#318, Frozen Duck): the house style (AGENTS.md) on the strings
// the final editorial audit corrected. Ongoing activity ends in a typographic
// ellipsis; a short status or error, empty state included, ends without a
// period. Each is checked whole, so a trailing "." or "..." fails.

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/bjarneo/cliamp/library"
)

// lineTexts are s's lines without styling or surrounding spaces.
func lineTexts(s string) []string {
	var out []string
	for _, l := range strings.Split(ansi.Strip(s), "\n") {
		out = append(out, strings.TrimSpace(l))
	}
	return out
}

func wantLine(t *testing.T, what, s, want string) {
	t.Helper()
	if !slices.Contains(lineTexts(s), want) {
		t.Errorf("%s: no line %q in:\n%s", what, want, ansi.Strip(s))
	}
}

func TestPlaybackStatesEndInAnEllipsis(t *testing.T) {
	m := newLibraryModel(library.Menu("Music"))
	m.seek.active = true
	if got := ansi.Strip(m.renderTimeStatus()); !strings.Contains(got, "⟳ Seeking…") {
		t.Errorf("seeking: %q, want ⟳ Seeking…", got)
	}
	m.seek.active = false
	m.buffering, m.bufferingAt = true, time.Now()
	if got := ansi.Strip(m.renderTimeStatus()); !strings.Contains(got, "◌ Buffering…") || strings.Contains(got, "...") {
		t.Errorf("buffering: %q, want ◌ Buffering…", got)
	}
	m.bufferingAt = time.Now().Add(-3 * time.Second)
	if got := ansi.Strip(m.renderTimeStatus()); !strings.Contains(got, "◌ Buffering… (3s)") {
		t.Errorf("buffering a while: %q, want ◌ Buffering… (3s)", got)
	}
}

func TestShortMessagesEndWithoutAPeriod(t *testing.T) {
	m := libPress(t, newLibraryModel(library.Menu("Music", library.Entry{Title: "Empty", Open: library.Menu("Empty")})), "enter")
	wantLine(t, "empty list", m.renderLibraryBody(), "Nothing here")

	m = albumModel(t)
	for _, seq := range []string{"/", "z", "z", "z"} {
		m = pressSeq(t, m, seq)
	}
	wantLine(t, "filter without a match", viewText(m), "No matches")

	m = newLibraryModel(library.Menu("Music"))
	m.lyrics.visible, m.lyrics.loading = true, true
	wantLine(t, "lyrics loading", m.renderLyricsBody(), "Searching for lyrics…")

	m = newLibraryModel(library.Menu("Music"))
	m.spotSearch = spotSearchState{visible: true, screen: spotSearchInput}
	m.handleSpotSearchKey(libKey("enter"))
	if got := m.spotSearch.err; got != "Enter a search query" {
		t.Errorf("empty Spotify search: %q, want Enter a search query", got)
	}

	m.spotSearch = spotSearchState{visible: true, screen: spotSearchPlaylist}
	if body := m.renderSpotSearchBody(); !slices.ContainsFunc(lineTexts(body), func(l string) bool { return strings.HasSuffix(l, "+ New Playlist…") }) {
		t.Errorf("Add to Playlist: no + New Playlist… row in:\n%s", ansi.Strip(body))
	}
}
