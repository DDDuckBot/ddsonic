package model

// ddsonic (#325, owner decisions 7534304922 and 7533343730): ? opens the
// keymap and H cycles the key hints where the keyboard navigates; in a text
// input both are text, as s is. Ctrl+K and Ctrl+G are no longer ddsonic's.
// Shift+Backspace is Backspace in every text input.
//
// The keys arrive as bytes, decoded by the reader Bubble Tea builds for
// $TERM (uv.NewTerminalReader), in the encodings terminals really send:
// legacy bytes, xterm's modifyOtherKeys (which ddsonic turns on) and the
// kitty keyboard protocol (whose disambiguation ddsonic turns on).

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
)

// keyTerminal is what one terminal sends for the keys under test.
type keyTerminal struct {
	name, term                         string
	shiftH, question, shiftBS, plainBS string
	ctrlK, ctrlG                       string
}

var keyTerminals = []keyTerminal{
	{"xterm legacy", "xterm-256color", "H", "?", "\x7f", "\x7f", "\x0b", "\x07"},
	{"xterm modifyOtherKeys", "xterm-256color", "\x1b[27;2;72~", "\x1b[27;2;63~", "\x1b[27;2;127~", "\x7f", "\x1b[27;5;107~", "\x1b[27;5;103~"},
	{"kitty protocol", "xterm-kitty", "H", "?", "\x1b[127;2u", "\x7f", "\x1b[107;5u", "\x1b[103;5u"},
	{"kitty alternate keys", "xterm-kitty", "\x1b[104:72;2u", "\x1b[47:63;2u", "\x1b[127;2u", "\x7f", "\x1b[107;5u", "\x1b[103;5u"},
	{"tmux", "tmux-256color", "H", "?", "\x1b[27;2;127~", "\x7f", "\x0b", "\x07"},
	{"screen", "screen-256color", "H", "?", "\x7f", "\x7f", "\x0b", "\x07"},
	{"rxvt-unicode", "rxvt-unicode-256color", "H", "?", "\x08", "\x7f", "\x0b", "\x07"},
	{"linux console", "linux", "H", "?", "\x7f", "\x7f", "\x0b", "\x07"},
	{"backspace sends ^H", "xterm-256color", "H", "?", "\x08", "\x08", "\x0b", "\x07"},
}

// termKeys decodes seq as Bubble Tea's reader for term does.
func termKeys(t *testing.T, term, seq string) []tea.KeyPressMsg {
	t.Helper()
	r := uv.NewTerminalReader(bytes.NewReader([]byte(seq)), term)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	events := make(chan uv.Event, 64)
	err := r.StreamEvents(ctx, events)
	if err != nil && !errors.Is(err, io.EOF) {
		t.Fatalf("%s: decoding %q: %v", term, seq, err)
	}
	close(events)
	var keys []tea.KeyPressMsg
	for ev := range events {
		if k, ok := ev.(uv.KeyPressEvent); ok {
			keys = append(keys, tea.KeyPressMsg(k))
		}
	}
	if len(keys) == 0 {
		t.Fatalf("%s: %q decodes to no key", term, seq)
	}
	return keys
}

// feed sends what the terminal decodes from seq through Update, running
// the library's commands, as a terminal session would.
func feed(t *testing.T, m Model, term, seq string) Model {
	t.Helper()
	for _, k := range termKeys(t, term, seq) {
		updated, cmd := m.Update(k)
		m = libRun(t, updated.(Model), cmd)
	}
	return m
}

func searchQuery(m Model) string {
	sl, _ := m.libSearchLevel()
	return sl.Query()
}

// In the Search query, ?, H and s are text and Shift+Backspace deletes as
// Backspace does; Ctrl+K and Ctrl+G do nothing. From the results, ?
// opens Search's help and Esc closes it with the query, its cursor, the
// selectors, the results and their focus as they were; H cycles the hints
// Full, Minimal, Off, Full; Ctrl+K and Ctrl+G still do nothing.
func TestTerminalKeysInSearch(t *testing.T) {
	for _, kt := range keyTerminals {
		t.Run(kt.name, func(t *testing.T) {
			m, loads := newSelectorSearch(t, selectorRows)
			m = libEnter(t, m, "Search") // #329: Search opens from its row only
			// ddsonic (#325, 7541959767): with the query empty, ? opens
			// Search's help; closing it returns to the empty query.
			m = feed(t, m, kt.term, kt.question)
			if !m.keymap.visible || !slices.Contains(keymapKeys(m.keymap.entries), `"…"`) {
				t.Fatalf("? on the empty query: keymap %v %v, want Search's help", m.keymap.visible, keymapKeys(m.keymap.entries))
			}
			m = feed(t, m, kt.term, kt.question) // ? closes it, as Esc does
			if q := searchQuery(m); m.keymap.visible || q != "" || !m.lib.searchInput {
				t.Fatalf("after the help: keymap %v, query %q, input %v; want the empty query", m.keymap.visible, q, m.lib.searchInput)
			}
			m = feed(t, m, kt.term, kt.question)
			m = libPress(t, m, "esc")
			if q := searchQuery(m); m.keymap.visible || q != "" || !m.lib.searchInput {
				t.Fatalf("after Esc: keymap %v, query %q, input %v; want the empty query", m.keymap.visible, q, m.lib.searchInput)
			}
			m = feed(t, m, kt.term, "b"+kt.shiftH+kt.question+"s")
			if q := searchQuery(m); q != "bH?s" || m.keymap.visible || m.keyHints != keyHintsFull || !m.lib.searchInput {
				t.Fatalf("typed b H ? s: query %q, keymap %v, hints %v, input %v; want the text alone", q, m.keymap.visible, m.keyHints, m.lib.searchInput)
			}
			m = feed(t, m, kt.term, kt.shiftBS)
			if q := searchQuery(m); q != "bH?" {
				t.Fatalf("Shift+Backspace: query %q, want bH?", q)
			}
			m = feed(t, m, kt.term, kt.plainBS)
			if q := searchQuery(m); q != "bH" {
				t.Fatalf("Backspace: query %q, want bH", q)
			}
			m = feed(t, m, kt.term, kt.ctrlK+kt.ctrlG)
			if q := searchQuery(m); q != "bH" || m.keymap.visible || m.keyHints != keyHintsFull {
				t.Fatalf("Ctrl+K Ctrl+G in the query: query %q, keymap %v, hints %v", q, m.keymap.visible, m.keyHints)
			}
			m = feed(t, m, kt.term, "\x1b[D") // the text cursor between b and H
			m = libPress(t, m, "shift+down")  // Spotify
			m = feed(t, m, kt.term, "\r")     // into the results
			if m.lib.searchInput {
				t.Fatal("Enter left the query focused")
			}
			m = libPress(t, m, "down")
			tab, typ, f := m.lib.searchTab, m.lib.searchType, m.libTop()
			cursor := f.cursor
			loaded := len(*loads)

			m = feed(t, m, kt.term, kt.question)
			if !m.keymap.visible {
				t.Fatal("? in the results did not open the help")
			}
			if keys := keymapKeys(m.keymap.entries); !slices.Contains(keys, `"…"`) || !slices.Contains(keys, "Shift ↑ ↓") {
				t.Errorf("Search help %v, want its selectors and syntax", keys)
			}
			m = feed(t, m, kt.term, kt.question) // ? closes it, as Esc does
			if m.keymap.visible {
				t.Fatal("? did not close the help")
			}
			m = feed(t, m, kt.term, kt.question)
			m = libPress(t, m, "esc")
			if m.keymap.visible {
				t.Fatal("Esc did not close the help")
			}
			if q := searchQuery(m); q != "bH" || m.lib.searchInput || m.lib.searchTab != tab || m.lib.searchType != typ || m.libTop().cursor != cursor {
				t.Errorf("after the help: query %q input %v %q/%q cursor %d; want bH, results, %q/%q, %d",
					q, m.lib.searchInput, m.lib.searchTab, m.lib.searchType, m.libTop().cursor, tab, typ, cursor)
			}
			if len(*loads) != loaded {
				t.Errorf("the help loaded %v", (*loads)[loaded:])
			}

			for _, want := range []keyHintMode{keyHintsMinimal, keyHintsOff, keyHintsFull} {
				m = feed(t, m, kt.term, kt.shiftH)
				if m.keyHints != want {
					t.Fatalf("H in the results: hints %v, want %v", m.keyHints, want)
				}
			}
			m = feed(t, m, kt.term, kt.ctrlK+kt.ctrlG)
			if m.keymap.visible || m.keyHints != keyHintsFull {
				t.Errorf("Ctrl+K Ctrl+G in the results: keymap %v, hints %v; want neither", m.keymap.visible, m.keyHints)
			}

			m = feed(t, m, kt.term, "/") // back to the query, its cursor where it was
			m = feed(t, m, kt.term, "x")
			if q := searchQuery(m); q != "bxH" {
				t.Errorf("typed x after the help: query %q, want bxH", q)
			}
		})
	}
}

func keymapKeys(entries []keymapEntry) []string {
	var keys []string
	for _, e := range entries {
		if !e.divider {
			keys = append(keys, e.key)
		}
	}
	return keys
}

// The custom station form, the playlist name inputs and the provider's own
// search take ?, H and s as text and Shift+Backspace as Backspace, in each
// terminal's encoding.
func TestTerminalKeysInTextFields(t *testing.T) {
	type field struct {
		name  string
		open  func(t *testing.T) Model
		value func(Model) string
	}
	fields := []field{
		{"custom station address", func(t *testing.T) Model {
			m, _ := newFavModel(t)
			m = libEnter(t, m, "Radio")
			m = libEnter(t, m, "Favorites")
			return libPress(t, m, "a")
		}, func(m Model) string {
			for _, line := range strings.Split(ansi.Strip(m.renderLibraryBody()), "\n") {
				if _, v, ok := strings.Cut(line, "Stream address: "); ok {
					return strings.TrimSuffix(strings.TrimSpace(v), "_")
				}
			}
			return "<no address field>"
		}},
		{"playlist picker name", func(t *testing.T) Model {
			m := newLibraryModel(testLibraryRoot())
			m.plPicker.visible, m.plPicker.screen = true, plPickerNewName
			return m
		}, func(m Model) string { return m.plPicker.newName }},
		{"playlist manager name", func(t *testing.T) Model {
			m := newLibraryModel(testLibraryRoot())
			m.plManager.visible, m.plManager.screen = true, plMgrScreenNewName
			return m
		}, func(m Model) string { return m.plManager.newName }},
		{"provider search", func(t *testing.T) Model {
			m := newLibraryModel(testLibraryRoot())
			m.spotSearch.visible, m.spotSearch.screen = true, spotSearchInput
			return m
		}, func(m Model) string { return m.spotSearch.query }},
	}
	for _, kt := range keyTerminals {
		for _, f := range fields {
			t.Run(kt.name+"/"+f.name, func(t *testing.T) {
				m := f.open(t)
				m = feed(t, m, kt.term, "a"+kt.shiftH+kt.question+"s")
				if got := f.value(m); got != "aH?s" || m.keymap.visible || m.keyHints != keyHintsFull || m.quitting {
					t.Fatalf("typed a H ? s: %q, keymap %v, hints %v; want the text alone", got, m.keymap.visible, m.keyHints)
				}
				m = feed(t, m, kt.term, kt.shiftBS)
				if got := f.value(m); got != "aH?" {
					t.Errorf("Shift+Backspace: %q, want aH?", got)
				}
				m = feed(t, m, kt.term, kt.plainBS)
				if got := f.value(m); got != "aH" {
					t.Errorf("Backspace: %q, want aH", got)
				}
			})
		}
	}
}

// ? opens the keymap and H cycles the hints on every library view that
// navigates, whatever the hint mode; Ctrl+K and Ctrl+G do neither, there
// or over the queue manager. In Library Search's input ? and H are text.
func TestHelpAndHintKeysOnLibraryViews(t *testing.T) {
	for name, m := range libViews(t) {
		for _, mode := range []keyHintMode{keyHintsFull, keyHintsMinimal, keyHintsOff} {
			m := libClone(m)
			m.keyHints = mode
			for _, retired := range []string{"ctrl+k", "ctrl+g"} {
				updated, _ := libClone(m).Update(keyMsg(t, retired))
				if got := updated.(Model); got.keymap.visible || got.keyHints != mode {
					t.Errorf("%s: %s opened the keymap (%v) or cycled the hints (%v)", name, retired, got.keymap.visible, got.keyHints)
				}
			}
			updated, _ := libClone(m).Update(keyMsg(t, "?"))
			opened := updated.(Model).keymap.visible
			updated, _ = libClone(m).Update(keyMsg(t, "H"))
			cycled := updated.(Model).keyHints != mode
			if name == "Library Search" {
				if opened || cycled {
					t.Errorf("%s: ? opened the keymap (%v) or H cycled the hints (%v); want text", name, opened, cycled)
				}
				continue
			}
			if !opened || !cycled {
				t.Errorf("%s (%v): ? opened the keymap %v, H cycled the hints %v; want both", name, mode, opened, cycled)
			}
			if bar := ansi.Strip(strings.Join(m.libKeyBarLines(400), " ")); mode != keyHintsOff && (!strings.Contains(bar, "? ") || !strings.Contains(bar, "H ") || strings.Contains(bar, "Ctrl+K") || strings.Contains(bar, "Ctrl+G")) {
				t.Errorf("%s (%v): bar %q, want ? and H, not Ctrl+K or Ctrl+G", name, mode, bar)
			}
		}
	}
	m := queuePress(libViews(t)["Queue"], "A")
	updated, _ := m.Update(keyMsg(t, "ctrl+k"))
	if updated.(Model).keymap.visible {
		t.Error("Ctrl+K over the queue manager opened the keymap")
	}
	updated, _ = m.Update(keyMsg(t, "?"))
	if !updated.(Model).keymap.visible {
		t.Error("? over the queue manager did not open the keymap")
	}
}

// Search's help leads with Search: its selectors and the way back to the
// query, then the query syntax, then the view's other keys.
func TestSearchHelpLeadsWithSearch(t *testing.T) {
	m, _ := newSelectorSearch(t, selectorRows)
	m = libEnter(t, m, "Search") // #329: Search opens from its row only
	m = typeText(t, m, "b")
	m = libPress(t, m, "enter")
	m = libPress(t, m, "?")
	if !m.keymap.visible {
		t.Fatal("? did not open the help")
	}
	keys := keymapKeys(m.keymap.entries)
	at := func(key string) int {
		i := slices.Index(keys, key)
		if i < 0 {
			t.Fatalf("Search help %v lacks %q", keys, key)
		}
		return i
	}
	for _, key := range []string{"Shift ↑ ↓", "Shift ← →", "/ Esc h", "bee sym", `"…"`, "artist: album: title: genre:", "/…/", "artist:/…/"} {
		if i := at(key); i > at("j k") {
			t.Errorf("Search help lists %q after j k: %v", key, keys)
		}
	}
	if slices.ContainsFunc(keys, func(k string) bool { return k == "source:" || k == "type:" }) {
		t.Errorf("Search help teaches a retired operator: %v", keys)
	}
	// A blank line parts each section from the one before (#325, 7541891838).
	for i, e := range m.keymap.entries {
		if !e.divider || e.action == "" || i == 0 {
			continue
		}
		if prev := m.keymap.entries[i-1]; prev != (keymapEntry{divider: true}) {
			t.Errorf("Search help: %q follows %q, want a blank line", e.action, prev.action)
		}
	}
	if e := m.keymap.entries[0]; e.action != "— Search —" {
		t.Errorf("Search help opens with %q, want the Search divider", e.action)
	}
	seen := map[string]bool{}
	for _, e := range m.keymap.entries {
		if e.divider {
			continue
		}
		if id := e.key + "\x00" + e.action; seen[id] {
			t.Errorf("Search help repeats %q %q", e.key, e.action)
		}
		seen[e.key+"\x00"+e.action] = true
	}
}

// The keymap lists ? and H for help and hints wherever they work, and no
// application Ctrl+K or Ctrl+G anywhere.
func TestRetiredHelpAndHintBindings(t *testing.T) {
	reserved := ReservedKeys()
	for _, key := range []string{"ctrl+k", "ctrl+g"} {
		if reserved[key] {
			t.Errorf("%s is still reserved", key)
		}
	}
	for _, key := range []string{"?", "H"} {
		if !reserved[key] {
			t.Errorf("%s is not reserved", key)
		}
	}
	m := newLayoutTestModel(80, 24)
	for _, e := range m.buildKeymapEntries() {
		if strings.Contains(e.key, "Ctrl+K") || strings.Contains(e.key, "Ctrl+G") {
			t.Errorf("keymap lists %q %q", e.key, e.action)
		}
	}
}

// A malformed pattern's error stands for the results: Enter moves to it,
// where ? opens Search's help, and / returns to the query as it was. An
// empty query keeps the input: there is nothing to move to, and the
// results would take q and s as keys.
func TestSearchHelpFromAPatternError(t *testing.T) {
	m, _ := newPatternSearch(t)
	m = libEnter(t, m, "Search") // #329: Search opens from its row only
	m = libPress(t, m, "enter")
	if !m.lib.searchInput {
		t.Fatal("Enter on an empty query left the input")
	}
	m = typeText(t, m, "/(b/")
	m = libPress(t, m, "enter")
	if m.lib.searchInput || m.libTop().err == nil {
		t.Fatalf("Enter on a pattern error: input %v, error %v; want the error focused", m.lib.searchInput, m.libTop().err)
	}
	m = libPress(t, m, "?")
	if !m.keymap.visible || !slices.Contains(keymapKeys(m.keymap.entries), "/…/") {
		t.Fatalf("? on the error: keymap %v %v, want Search's help", m.keymap.visible, keymapKeys(m.keymap.entries))
	}
	m = libPress(t, m, "esc")
	m = libPress(t, m, "/")
	if q := searchQuery(m); q != "/(b/" || !m.lib.searchInput || m.keymap.visible {
		t.Errorf("back to the query: %q input %v keymap %v", q, m.lib.searchInput, m.keymap.visible)
	}
}

// Search's help, with a blank line between its sections, fits the frame at
// representative terminal sizes, and scrolling down reaches its last row
// (#325, 7541891838).
func TestSearchHelpSpacingFitsAndScrolls(t *testing.T) {
	for _, size := range []struct{ w, h int }{{80, 24}, {100, 30}, {120, 40}, {60, 18}} {
		t.Run(fmt.Sprintf("%dx%d", size.w, size.h), func(t *testing.T) {
			m, _ := newSelectorSearch(t, selectorRows)
			m = resized(t, m, size.w, size.h)
			m = libEnter(t, m, "Search") // #329: Search opens from its row only
			m = libPress(t, m, "?")
			if !m.keymap.visible {
				t.Fatal("? on the empty query did not open the help")
			}
			checkFrame(t, m, size.w, size.h)
			first := viewText(m)
			if !strings.Contains(first, "— Search —") {
				t.Fatalf("help view lacks its first section:\n%s", first)
			}
			last := m.keymap.entries[len(m.keymap.entries)-1]
			for range m.keymap.entries {
				m = libPress(t, m, "down")
			}
			m = libPress(t, m, "end")
			if view := viewText(m); !strings.Contains(view, last.action) {
				t.Errorf("scrolled to the end, the view lacks %q:\n%s", last.action, view)
			}
			checkFrame(t, m, size.w, size.h)
		})
	}
}
