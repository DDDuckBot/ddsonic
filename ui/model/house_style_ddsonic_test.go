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

// Up next (A in the queue) is titled as its key and the docs name it, and
// its bar uses the library's labels for the same keys (#318, Frozen Duck):
// j k Move and u Undo. Its keys work as before.
func TestUpNextIsTitledUpNextWithTheLibraryKeyLabels(t *testing.T) {
	m, _ := newQueueModel(t)
	for _, k := range []string{"j", "a", "j", "a", "A"} { // queue tracks II and III
		m = queuePress(m, k)
	}
	if m.activeScreen() != screenQueue || m.playlist.QueueLen() != 2 {
		t.Fatalf("setup: screen %v, queued %d; want Up next with 2", m.activeScreen(), m.playlist.QueueLen())
	}
	m = resized(t, m, 120, 40)
	view := ansi.Strip(m.View().Content)
	for _, want := range []string{"── Up Next  1/2 ─", "[Up Next]", "j k  Move", "u  Undo"} {
		if !strings.Contains(view, want) {
			t.Errorf("Up next: no %q in:\n%s", want, view)
		}
	}
	for _, stale := range []string{"── Queue ", "[Queue]", "Up Down  Navigate", "Undo latest queue change"} {
		if strings.Contains(view, stale) {
			t.Errorf("Up next: still %q in:\n%s", stale, view)
		}
	}

	keymap := ansi.Strip(queuePress(m, "?").View().Content)
	for _, want := range []string{"— current: Up Next —", "Move", "Undo"} {
		if !strings.Contains(keymap, want) {
			t.Errorf("keymap over Up next: no %q in:\n%s", want, keymap)
		}
	}
	for _, stale := range []string{"current: Queue", "Navigate", "Undo latest queue change"} {
		if strings.Contains(keymap, stale) {
			t.Errorf("keymap over Up next: still %q in:\n%s", stale, keymap)
		}
	}

	for _, step := range []struct {
		key  string
		want int
	}{{"j", 1}, {"k", 0}, {"down", 1}, {"up", 0}} {
		if m = queuePress(m, step.key); m.queue.cursor != step.want || m.activeScreen() != screenQueue {
			t.Errorf("%s: cursor %d on %v, want %d in Up next", step.key, m.queue.cursor, m.activeScreen(), step.want)
		}
	}
}
