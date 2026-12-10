package model

// ddsonic: the queue view's keys (M7.1). Each passes the library gate and has
// its cliamp effect; overlays open over the queue and close back to it.

import (
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/bjarneo/cliamp/playlist"
)

// soundEngine records the mono and speed changes the fake engine drops.
type soundEngine struct {
	*playbackFakeEngine
	mono  bool
	speed float64
}

func (e *soundEngine) ToggleMono()        { e.mono = !e.mono }
func (e *soundEngine) Mono() bool         { return e.mono }
func (e *soundEngine) SetSpeed(s float64) { e.speed = s }
func (e *soundEngine) Speed() float64     { return e.speed }

// queueKey builds the key presses libKey cannot: modified keys.
func queueKey(s string) tea.KeyPressMsg {
	switch s {
	case "shift+up":
		return tea.KeyPressMsg{Code: tea.KeyUp, Mod: tea.ModShift}
	case "shift+down":
		return tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModShift}
	case "ctrl+z":
		return tea.KeyPressMsg{Code: 'z', Mod: tea.ModCtrl}
	case "ctrl+j":
		return tea.KeyPressMsg{Code: 'j', Mod: tea.ModCtrl}
	case "ctrl+i":
		return tea.KeyPressMsg{Code: 'i', Mod: tea.ModCtrl}
	}
	return libKey(s)
}

func queuePress(m Model, key string) Model {
	updated, _ := m.Update(queueKey(key))
	return updated.(Model)
}

// newQueueModel plays the Mahler 5 album from the library at its first track
// and shows the queue.
func newQueueModel(t *testing.T) (Model, *soundEngine) {
	t.Helper()
	eng := &soundEngine{playbackFakeEngine: &playbackFakeEngine{}, speed: 1}
	m := newLibraryModel(testLibraryRoot())
	m.player = eng
	for _, k := range []string{"j", "l", "l", "j", "l", "enter", "tab"} {
		m = libPress(t, m, k)
	}
	if m.activeScreen() != screenMain || m.playlist.Len() != 3 {
		t.Fatalf("setup: screen %v, %d tracks; want the queue of 3", m.activeScreen(), m.playlist.Len())
	}
	return m, eng
}

func TestQueueKeysPassGate(t *testing.T) {
	m, _ := newQueueModel(t)
	for _, key := range []string{
		"z", "r", "a", "A", "x", "shift+up", "shift+down",
		"e", "[", "]", "i", "y", "J", "shift+left", "shift+right",
	} {
		if msg := queueKey(key); msg.String() != key {
			t.Fatalf("queueKey(%q).String() = %q", key, msg.String())
		}
		if _, handled := m.handleLibraryKey(queueKey(key)); handled {
			t.Errorf("queue key %q is swallowed", key)
		}
	}
	// ddsonic (#325): Ctrl+J and Ctrl+Z are retired for J and u; u is the
	// queue's own, so cliamp's Load URL behind it stays unreachable.
	for _, key := range []string{"m", "ctrl+i", "<", ">", ",", ".", "ctrl+j", "ctrl+z"} {
		if _, handled := m.handleLibraryKey(queueKey(key)); !handled {
			t.Errorf("queue key %q reaches cliamp, want it swallowed", key)
		}
	}
}

func TestQueueKeyEffects(t *testing.T) {
	tests := []struct {
		name  string
		keys  []string
		check func(t *testing.T, m Model, eng *soundEngine)
	}{
		{"z shuffles", []string{"z"}, func(t *testing.T, m Model, _ *soundEngine) {
			if !m.playlist.Shuffled() {
				t.Error("shuffle is off")
			}
		}},
		{"r cycles repeat", []string{"r"}, func(t *testing.T, m Model, _ *soundEngine) {
			if got := m.playlist.Repeat(); got != playlist.RepeatAll {
				t.Errorf("repeat = %v, want all", got)
			}
		}},
		{"a queues the selected track next", []string{"j", "j", "a"}, func(t *testing.T, m Model, _ *soundEngine) {
			if m.playlist.QueueLen() != 1 || m.playlist.QueuePosition(2) < 0 {
				t.Errorf("queued %d, track III at %d; want track III queued", m.playlist.QueueLen(), m.playlist.QueuePosition(2))
			}
		}},
		{"x removes the playing track, u restores it", []string{"x"}, func(t *testing.T, m Model, _ *soundEngine) {
			if m.playlist.Len() != 2 {
				t.Fatalf("after x: %d tracks, want 2", m.playlist.Len())
			}
			if !strings.Contains(m.status.text, "(u to undo)") {
				t.Errorf("after x: status %q, want the u hint", m.status.text)
			}
			if m = queuePress(m, "ctrl+z"); m.playlist.Len() != 2 {
				t.Fatalf("after the retired Ctrl+Z: %d tracks, want 2", m.playlist.Len())
			}
			m = queuePress(m, "u")
			if m.playlist.Len() != 3 || m.urlInputting {
				t.Errorf("after u: %d tracks, URL input %v; want 3 and no URL input", m.playlist.Len(), m.urlInputting)
			}
		}},
		{"shift+down moves the track", []string{"shift+down"}, func(t *testing.T, m Model, _ *soundEngine) {
			if tr, _ := m.playlist.Track(1); tr.Path != "I" || m.plCursor != 1 {
				t.Errorf("track 1 = %q, cursor %d; want I moved down with the cursor", tr.Path, m.plCursor)
			}
		}},
		{"shift+up moves it back", []string{"shift+down", "shift+up"}, func(t *testing.T, m Model, _ *soundEngine) {
			if tr, _ := m.playlist.Track(0); tr.Path != "I" || m.plCursor != 0 {
				t.Errorf("track 0 = %q, cursor %d; want I back on top", tr.Path, m.plCursor)
			}
		}},
		{"e cycles the EQ preset", []string{"e"}, func(t *testing.T, m Model, _ *soundEngine) {
			if m.eqPresetIdx != 0 {
				t.Errorf("preset index = %d, want the first preset", m.eqPresetIdx)
			}
		}},
		{"m does nothing", []string{"m"}, func(t *testing.T, _ Model, eng *soundEngine) {
			if eng.mono {
				t.Error("m turned mono on")
			}
		}},
		{"n plays the next track", []string{"n"}, func(t *testing.T, m Model, _ *soundEngine) {
			if got := m.playlist.Index(); got != 1 {
				t.Errorf("playing index %d, want 1", got)
			}
		}},
		{"p after n plays the first again", []string{"n", "p"}, func(t *testing.T, m Model, _ *soundEngine) {
			if got := m.playlist.Index(); got != 0 {
				t.Errorf("playing index %d, want 0", got)
			}
		}},
		{"] and [ change speed", []string{"]", "]", "["}, func(t *testing.T, _ Model, eng *soundEngine) {
			if eng.speed != 1.25 {
				t.Errorf("speed = %v, want 1.25", eng.speed)
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, eng := newQueueModel(t)
			m.eqPresetIdx = -1
			for _, k := range tt.keys {
				m = queuePress(m, k)
			}
			if m.activeScreen() != screenMain {
				t.Errorf("screen = %v, want the queue", m.activeScreen())
			}
			tt.check(t, m, eng)
		})
	}
}

func TestQueueOverlaysReturnToQueue(t *testing.T) {
	tests := []struct {
		key, closeKey string
		screen        topLevelScreen
	}{
		{"A", "esc", screenQueue},
		{"i", "esc", screenInfo},
		{"y", "esc", screenLyrics},
		{"J", "esc", screenJump},
	}
	for _, tt := range tests {
		t.Run(tt.key, func(t *testing.T) {
			m, _ := newQueueModel(t)
			m = queuePress(m, tt.key)
			if got := m.activeScreen(); got != tt.screen {
				t.Fatalf("after %q: screen %v, want %v", tt.key, got, tt.screen)
			}
			m = queuePress(m, tt.closeKey)
			if got := m.activeScreen(); got != screenMain {
				t.Errorf("after closing: screen %v, want the queue", got)
			}
		})
	}
}

// r is repeat in the queue and sync in the library.
func TestQueueRepeatLibrarySync(t *testing.T) {
	m, _ := newQueueModel(t)
	synced := 0
	m.lib.refresh = func(string) { synced++ }
	m = queuePress(m, "r")
	if m.playlist.Repeat() != playlist.RepeatAll || synced != 0 {
		t.Fatalf("queue r: repeat %v, %d syncs; want repeat all and no sync", m.playlist.Repeat(), synced)
	}
	m = libPress(t, m, "tab")
	m = queuePress(m, "r")
	if m.playlist.Repeat() != playlist.RepeatAll || synced != 1 {
		t.Errorf("library r: repeat %v, %d syncs; want repeat unchanged and one sync", m.playlist.Repeat(), synced)
	}
}

// p and n skip from the library views too, and are text in the search input.
func TestSkipKeysInTheLibrary(t *testing.T) {
	m, _ := newQueueModel(t)
	m = libPress(t, m, "tab") // back to the library
	if !m.lib.visible {
		t.Fatal("setup: the library is not in front")
	}
	m = libPress(t, m, "n")
	if got := m.playlist.Index(); got != 1 {
		t.Errorf("n in the library: playing %d, want 1", got)
	}
	m = libPress(t, m, "p")
	if got := m.playlist.Index(); got != 0 {
		t.Errorf("p in the library: playing %d, want 0", got)
	}

	s, _ := newSearchModel(t)
	s = typeText(t, libEnter(t, s, "Search"), "pn") // #329: Search opens from its row only
	if sl, _ := s.libSearchLevel(); sl.Query() != "pn" {
		t.Errorf("query = %q, want p and n typed", sl.Query())
	}
}

// ddsonic (#325): in the Queue, J jumps to a time and u undoes, decoded
// from what each terminal and multiplexer sends; the retired Ctrl+J and
// Ctrl+Z do neither.
func TestTerminalJumpAndUndoInQueue(t *testing.T) {
	terminals := []struct {
		name, term, shiftJ, ctrlJ, ctrlZ string
	}{
		{"xterm legacy", "xterm-256color", "J", "", "\x1a"},
		{"xterm modifyOtherKeys", "xterm-256color", "\x1b[27;2;74~", "\x1b[27;5;106~", "\x1b[27;5;122~"},
		{"kitty protocol", "xterm-kitty", "J", "\x1b[106;5u", "\x1b[122;5u"},
		{"kitty alternate keys", "xterm-kitty", "\x1b[106:74;2u", "\x1b[106;5u", "\x1b[122;5u"},
		{"tmux", "tmux-256color", "J", "", "\x1a"},
		{"screen", "screen-256color", "J", "", "\x1a"},
		{"rxvt-unicode", "rxvt-unicode-256color", "J", "", "\x1a"},
		{"linux console", "linux", "J", "", "\x1a"},
	}
	for _, kt := range terminals {
		t.Run(kt.name, func(t *testing.T) {
			m, _ := newQueueModel(t)
			if kt.ctrlJ != "" { // legacy Ctrl+J is the newline byte
				if m = feed(t, m, kt.term, kt.ctrlJ); m.jumping {
					t.Fatal("the retired Ctrl+J opened Jump to time")
				}
			}
			m = feed(t, m, kt.term, kt.shiftJ)
			if !m.jumping {
				t.Fatal("J did not open Jump to time")
			}
			m = queuePress(m, "esc")
			m = feed(t, m, kt.term, "x")
			if m.playlist.Len() != 2 {
				t.Fatalf("x: %d tracks, want 2", m.playlist.Len())
			}
			if m = feed(t, m, kt.term, kt.ctrlZ); m.playlist.Len() != 2 {
				t.Fatalf("the retired Ctrl+Z: %d tracks, want 2", m.playlist.Len())
			}
			if m = feed(t, m, kt.term, "u"); m.playlist.Len() != 3 || m.urlInputting {
				t.Errorf("u: %d tracks, URL input %v; want 3 and no URL input", m.playlist.Len(), m.urlInputting)
			}
		})
	}
}

// Up next's d and c say u undoes them, and u does.
func TestUpNextUndoesWithU(t *testing.T) {
	m, _ := newQueueModel(t)
	m = queuePress(queuePress(m, "j"), "a") // queue track II
	m = queuePress(m, "A")
	m = queuePress(m, "d")
	if m.playlist.QueueLen() != 0 || !strings.Contains(m.status.text, "(u to undo)") {
		t.Fatalf("d: queued %d, status %q; want none and the u hint", m.playlist.QueueLen(), m.status.text)
	}
	if m = queuePress(m, "u"); m.playlist.QueueLen() != 1 || m.activeScreen() != screenQueue {
		t.Errorf("u: queued %d on %v; want the track back in Up next", m.playlist.QueueLen(), m.activeScreen())
	}
}

// The Metadata section's header in the queue's sidebar is the word alone
// (Final Feathers §3, #318): the library has no Ctrl+I, so it names no key.
func TestQueueMetadataHeaderNamesNoKey(t *testing.T) {
	m, _ := newQueueModel(t)
	m.SetShowMetadata(true)
	m = resized(t, m, 160, 48)
	view := ansi.Strip(m.View().Content)
	if !regexp.MustCompile(`(?m)Metadata\s*─*\s*$`).MatchString(view) {
		t.Fatalf("no Metadata header in the queue's sidebar:\n%s", view)
	}
	if strings.Contains(view, "Ctrl+I") {
		t.Errorf("the queue names Ctrl+I:\n%s", view)
	}
	m = queuePress(m, "?")
	if keymap := ansi.Strip(m.View().Content); !strings.Contains(keymap, "Hints") || strings.Contains(keymap, "Ctrl+I") {
		t.Errorf("the queue's keymap names Ctrl+I, or is not open:\n%s", keymap)
	}
}
