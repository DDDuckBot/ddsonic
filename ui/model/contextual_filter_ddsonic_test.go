package model

// ddsonic (#329, owner decision 7586331292; Pretty Good Duck §§11–15): every
// contextual filter matches as the library's does: the name the row shows
// holds the text, contiguous, case and accents folded, and the matches keep
// the list's own order. Shift+Backspace is Backspace in each of them, in the
// encodings terminals send (keyTerminals, keys_help_hints_test.go, and the
// kitty protocol's lock modifiers below). Every fixture is synthetic.

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/provider"
	"github.com/bjarneo/cliamp/theme"
)

// hyprTracks is the owner's example (#329 7586331292) among neighbours: a
// fuzzy match finds H…y…p…r in "Thomas AKB - Omarchy Party", a contiguous
// one does not. Accented and differently cased names test the folding.
func hyprTracks() []playlist.Track {
	return []playlist.Track{
		{Path: "/m/1.mp3", Artist: "Thomas AKB", Title: "Omarchy Party"},
		{Path: "/m/2.mp3", Artist: "Zed", Title: "hyprland lullaby"},
		{Path: "/m/3.mp3", Artist: "Ryan R. Hughes", Title: "Hyprland After Dark"},
		{Path: "/m/4.mp3", Artist: "Antonín Dvořák", Title: "Humoresque"},
		{Path: "/m/5.mp3", Artist: "Ana", Title: "HYPR/ROUTE"},
	}
}

// lockKeyTerminals are the kitty keyboard protocol (Ghostty, kitty,
// Alacritty, WezTerm, foot) sending Shift+Backspace with a lock key on: the
// protocol reports Caps Lock (64) and Num Lock (128) in the modifiers of a
// key that types no text, as Backspace is (CSI 127 ; 1+mods u).
var lockKeyTerminals = []keyTerminal{
	{name: "kitty Num Lock", term: "xterm-kitty", shiftBS: "\x1b[127;130u", plainBS: "\x7f"},
	{name: "kitty Caps Lock", term: "xterm-kitty", shiftBS: "\x1b[127;66u", plainBS: "\x7f"},
	{name: "kitty Caps and Num Lock", term: "xterm-kitty", shiftBS: "\x1b[127;194u", plainBS: "\x7f"},
	{name: "kitty Num Lock Backspace", term: "xterm-kitty", shiftBS: "\x1b[127;130u", plainBS: "\x1b[127;129u"},
}

// queueModel is the library with tracks in the queue, the queue in front.
func queueModel(t *testing.T, tracks []playlist.Track) Model {
	t.Helper()
	album := library.TrackLevel("Mix", nil, func(context.Context) ([]playlist.Track, error) { return tracks, nil })
	m := newLibraryModel(library.Menu("Music", library.Entry{Title: "Mix", Open: album}))
	m = resized(t, m, 120, 40)
	m = libEnter(t, m, "Mix")
	m = libPress(t, m, "enter") // plays the list: every track in the queue
	m = libPress(t, m, "tab")
	if m.lib.visible || m.playlist.Len() != len(tracks) {
		t.Fatalf("queue: library visible %v, %d tracks", m.lib.visible, m.playlist.Len())
	}
	return m
}

// queueMatches is the queue filter's matches, as the rows show them.
func queueMatches(m Model) []string {
	var names []string
	for _, i := range m.search.results {
		tr, _ := m.playlist.Track(i)
		names = append(names, trackViewName(tr))
	}
	return names
}

// The owner's example in the queue: Hypr finds Hyprland After Dark, and not
// Omarchy Party; the matches keep the queue's order, whatever the case.
func TestQueueFilterHyprMatchesContiguously(t *testing.T) {
	m := queueModel(t, hyprTracks())
	m = pressSeq(t, m, "/")
	for _, seq := range []string{"H", "y", "p", "r"} {
		m = pressSeq(t, m, seq)
	}
	want := []string{"Zed - hyprland lullaby", "Ryan R. Hughes - Hyprland After Dark", "Ana - HYPR/ROUTE"}
	if got := queueMatches(m); !slices.Equal(got, want) {
		t.Fatalf("Hypr in the queue matches %q, want %q in queue order", got, want)
	}
}

// filterSurface is a contextual filter reached as a person reaches it, its
// text as the line shows it, and whether its line has the keyboard.
type filterSurface struct {
	name  string
	open  func(t *testing.T) Model
	text  func(Model) string
	input func(Model) bool
}

func filterSurfaces() []filterSurface {
	return []filterSurface{
		{"library list", func(t *testing.T) Model {
			return pressSeq(t, albumModel(t), "/")
		}, func(m Model) string { return m.libTop().filter.text },
			func(m Model) bool { return m.libTop().filter.input }},
		{"queue", func(t *testing.T) Model {
			return pressSeq(t, queueModel(t, hyprTracks()), "/")
		}, func(m Model) string { return m.search.query },
			func(m Model) bool { return m.search.active }},
		{"Local folders", func(t *testing.T) Model {
			return pressSeq(t, foldersModel(t, "Hyprland/", "Omarchy/", "a.mp3"), "/")
		}, func(m Model) string { return m.fileBrowser.search },
			func(m Model) bool { return m.fileBrowser.visible && m.fileBrowser.searching }},
	}
}

// foldersModel is Local → Folders opened from the library over a synthetic
// tree.
func foldersModel(t *testing.T, paths ...string) Model {
	t.Helper()
	m := newLibraryModel(library.Menu("Music", library.Entry{Title: "Folders", Intent: library.IntentFolders}))
	m.initialDir = fbTree(t, paths...)
	m = resized(t, m, 120, 40)
	m = libEnter(t, m, "Folders")
	if !m.fileBrowser.visible {
		t.Fatal("Folders did not open the file browser")
	}
	return m
}

// Shift+Backspace deletes the character before the cursor as Backspace
// does, in every contextual filter and every terminal's encoding, Num Lock
// or Caps Lock on included; the line keeps the keyboard.
func TestShiftBackspaceInEveryFilter(t *testing.T) {
	for _, kt := range slices.Concat(keyTerminals, lockKeyTerminals) {
		for _, s := range filterSurfaces() {
			t.Run(kt.name+"/"+s.name, func(t *testing.T) {
				m := feed(t, s.open(t), kt.term, "ab/c")
				if got := s.text(m); got != "ab/c" {
					t.Fatalf("typed ab/c: %q", got)
				}
				m = feed(t, m, kt.term, kt.shiftBS)
				if got := s.text(m); got != "ab/" || !s.input(m) {
					t.Fatalf("Shift+Backspace: %q, input %v; want ab/ with the keyboard", got, s.input(m))
				}
				m = feed(t, m, kt.term, kt.plainBS)
				if got := s.text(m); got != "ab" || !s.input(m) {
					t.Fatalf("Backspace: %q, input %v; want ab with the keyboard", got, s.input(m))
				}
			})
		}
	}
}

// queueHighlighted is the queue filter's highlighted track, "" without one.
func queueHighlighted(m Model) string {
	if m.search.cursor < 0 || m.search.cursor >= len(m.search.results) {
		return ""
	}
	tr, _ := m.playlist.Track(m.search.results[m.search.cursor])
	return trackViewName(tr)
}

// The queue's filter behaves as a list's (#329, §§13–14), from the
// terminal: / shows the whole queue with the highlighted track still
// highlighted; / is a character; the highlighted track stays highlighted
// while it matches, else the first match is; clearing the text shows the
// whole queue again; an empty result says so; Esc shows the whole queue
// with the track highlighted in the filter highlighted; Enter plays the
// highlighted match in the whole queue. Filtering alone changes neither the
// queue nor what plays.
func TestQueueFilterEditsClearsAndRestores(t *testing.T) {
	all := []string{"Thomas AKB - Omarchy Party", "Zed - hyprland lullaby", "Ryan R. Hughes - Hyprland After Dark", "Antonín Dvořák - Humoresque", "Ana - HYPR/ROUTE"}
	m := queueModel(t, hyprTracks())
	playing := m.playlist.Index()
	m = pressSeq(t, m, "\x1b[B")
	m = pressSeq(t, m, "\x1b[B") // Ryan R. Hughes, the third track
	m = pressSeq(t, m, "/")
	if got := queueMatches(m); !slices.Equal(got, all) || queueHighlighted(m) != all[2] {
		t.Fatalf("/ shows %q highlighting %q; want the whole queue on %q", got, queueHighlighted(m), all[2])
	}
	m = feed(t, m, "xterm-256color", "HYPR")
	if got := queueHighlighted(m); got != all[2] {
		t.Fatalf("typing moved the highlight to %q; want %q, which still matches", got, all[2])
	}
	m = feed(t, m, "xterm-256color", "/")
	if got := queueMatches(m); m.search.query != "HYPR/" || !slices.Equal(got, []string{all[4]}) || queueHighlighted(m) != all[4] {
		t.Fatalf("HYPR/: query %q matches %q on %q; want the literal slash to find %q", m.search.query, got, queueHighlighted(m), all[4])
	}
	m = feed(t, m, "xterm-kitty", "\x1b[127;2u") // Shift+Backspace
	if got := queueMatches(m); m.search.query != "HYPR" || len(got) != 3 || queueHighlighted(m) != all[4] {
		t.Fatalf("Shift+Backspace: query %q matches %q on %q", m.search.query, got, queueHighlighted(m))
	}
	m = feed(t, m, "xterm-256color", "\x7f\x7f\x7f\x7f")
	if got := queueMatches(m); m.search.query != "" || !slices.Equal(got, all) || queueHighlighted(m) != all[4] || !m.search.active {
		t.Fatalf("cleared: query %q shows %q on %q, active %v; want the whole queue on %q", m.search.query, got, queueHighlighted(m), m.search.active, all[4])
	}
	wantInView(t, viewText(m), []string{"1. Thomas AKB - Omarchy Party", "Humoresque", "5 matches of 5 total"}, []string{"Type to search"})
	m = feed(t, m, "xterm-256color", "dvorak")
	if got := queueMatches(m); !slices.Equal(got, []string{all[3]}) {
		t.Fatalf("dvorak matches %q, want Dvořák's track", got)
	}
	m = feed(t, m, "xterm-256color", "\x15zzz") // Ctrl+U, then no match
	wantInView(t, viewText(m), []string{"No matches", "0 matches of 5 total"}, []string{"Humoresque", "HYPR/ROUTE"})
	m = feed(t, m, "xterm-256color", "\x15hypr")
	m = pressSeq(t, m, "\x1b[B") // Ryan R. Hughes
	m = pressSeq(t, m, "\x1b")
	if m.search.active || m.plCursor != 2 {
		t.Fatalf("Esc: filter %v, cursor on track %d; want the whole queue on track 2", m.search.active, m.plCursor)
	}
	wantInView(t, viewText(m), []string{"1. Thomas AKB - Omarchy Party", "Humoresque", "Ana - HYPR/ROUTE"}, []string{"/ hypr"})
	if m.playlist.Len() != 5 || m.playlist.Index() != playing {
		t.Fatalf("filtering changed the queue: %d tracks, playing %d (was %d)", m.playlist.Len(), m.playlist.Index(), playing)
	}

	m = feed(t, pressSeq(t, m, "/"), "xterm-256color", "hypr")
	m = pressSeq(t, m, "\x1b[B") // Ana, after Ryan R. Hughes
	m = pressSeq(t, m, "\r")
	if m.search.active || m.playlist.Index() != 4 || m.playlist.Len() != 5 {
		t.Fatalf("Enter: filter %v, playing %d of %d; want Ana (4) of the whole queue", m.search.active, m.playlist.Index(), m.playlist.Len())
	}
}

// Local → Folders matches as the lists do: the name holds the text,
// contiguous, case and accents folded, and the matches keep the folder's
// order (folders first, A–Z or Z–A).
func TestFoldersFilterMatchesContiguouslyInOrder(t *testing.T) {
	m := foldersModel(t, "Hyprland After Dark/", "Omarchy Party/", "zz hypr/", "Ana - HYPR.mp3", "Émile hypr.flac", "h-y-p-r.mp3")
	m = feed(t, pressSeq(t, m, "/"), "xterm-256color", "Hypr")
	want := []string{"Hyprland After Dark/", "zz hypr/", "Ana - HYPR.mp3", "Émile hypr.flac"}
	if got := fbNames(&m); !slices.Equal(got, want) {
		t.Fatalf("Hypr in Folders lists %q, want %q", got, want)
	}
	m = feed(t, m, "xterm-256color", "\x15emile")
	if got := fbNames(&m); !slices.Equal(got, []string{"Émile hypr.flac"}) {
		t.Fatalf("emile lists %q, want Émile's file", got)
	}
}

// The owner's example in a playlist's tracks (#329 7586331292): Hypr finds
// Ryan R. Hughes - Hyprland After Dark and not Thomas AKB - Omarchy Party,
// as the queue does, in the playlist's order.
func TestPlaylistFilterHyprMatchesAsTheQueueDoes(t *testing.T) {
	pl := library.TrackLevel("Mix", nil, func(context.Context) ([]playlist.Track, error) { return hyprTracks(), nil })
	m := newLibraryModel(library.Menu("Music", library.Entry{Title: "Mix", Open: pl}))
	m = libEnter(t, resized(t, m, 120, 40), "Mix")
	m = feed(t, pressSeq(t, m, "/"), "xterm-256color", "Hypr")
	want := []string{"Zed - hyprland lullaby", "Ryan R. Hughes - Hyprland After Dark", "Ana - HYPR/ROUTE"}
	var got []string
	for _, e := range m.libTop().entries {
		got = append(got, libFilterName(e)) // the name the row shows
	}
	if !slices.Equal(got, want) {
		t.Fatalf("Hypr in the playlist shows %q, want %q", got, want)
	}

	q := feed(t, pressSeq(t, queueModel(t, hyprTracks()), "/"), "xterm-256color", "Hypr")
	if got := queueMatches(q); !slices.Equal(got, want) {
		t.Fatalf("the queue matches %q where the playlist shows %q", got, want)
	}
}

// pickerModel is a model with no library, as cliamp's own overlays run;
// open sets the overlay up as its key would.
func pickerModel(t *testing.T, open func(*Model)) Model {
	t.Helper()
	m := Model{player: &playbackFakeEngine{}, playlist: playlist.New(), plVisible: 10}
	m = resized(t, m, 120, 40)
	open(&m)
	return m
}

// The cliamp pickers and overlays filter as a list does (Pretty Good Duck
// §11; review of 87fb2788): the owner's Hypr finds Hyprland After Dark and
// not Omarchy Party, accents fold, and the matches keep the list's order.
// Each is typed through the terminal decoder; / and Backspace stay text
// keys.
func TestPickersFilterContiguouslyInOrder(t *testing.T) {
	type picker struct {
		name    string
		open    func(*Model)
		matches func(Model) []string
	}
	pls := []playlist.PlaylistInfo{{Name: "Omarchy Party"}, {Name: "zz hypr"}, {Name: "Hyprland After Dark"}, {Name: "Dvořák Favourites"}}
	names := func(idx []int, name func(int) string) []string {
		var out []string
		for _, i := range idx {
			out = append(out, name(i))
		}
		return out
	}
	pickers := []picker{
		{"subscribed shows", func(m *Model) {
			m.subs.visible = true
			m.subs.shows = []provider.SubscriptionInfo{{Name: "Omarchy Party", Author: "Thomas AKB"}, {Name: "zz", Author: "hypr fm"}, {Name: "Hyprland After Dark", Author: "Ryan R. Hughes"}, {Name: "Humoresque", Author: "Antonín Dvořák"}}
		}, func(m Model) []string {
			return names(m.subs.filtered, func(i int) string { return m.subs.shows[i].Name })
		}},
		{"playlist manager list", func(m *Model) {
			m.plManager.visible, m.plManager.screen, m.plManager.playlists = true, plMgrScreenList, pls
		}, func(m Model) []string {
			return names(m.plManager.filtered, func(i int) string { return m.plManager.playlists[i].Name })
		}},
		{"playlist manager tracks", func(m *Model) {
			m.plManager.visible, m.plManager.screen, m.plManager.tracks = true, plMgrScreenTracks, hyprTracks()
		}, func(m Model) []string {
			return names(m.plManager.filtered, func(i int) string { return trackViewName(m.plManager.tracks[i]) })
		}},
		{"theme picker", func(m *Model) {
			m.themes = []theme.Theme{{Name: "Omarchy Party"}, {Name: "zz hypr"}, {Name: "Hyprland After Dark"}, {Name: "Dvořák"}}
			m.themePicker.visible = true
		}, func(m Model) []string {
			return names(m.themePicker.filtered, m.themePickerName)
		}},
		{"visualizer picker", func(m *Model) {
			m.visPicker.visible = true
			m.visPicker.modes = []string{"Omarchy Party", "zz hypr", "Hyprland After Dark", "Dvořák"}
		}, func(m Model) []string {
			return names(m.visPicker.filtered, func(i int) string { return m.visPicker.modes[i] })
		}},
		{"provider list", func(m *Model) {
			m.focus, m.providerLists = focusProvider, pls
		}, func(m Model) []string {
			return names(m.provSearch.results, func(i int) string { return m.providerLists[i].Name })
		}},
		{"provider browser tracks", func(m *Model) {
			m.navBrowser.visible, m.navBrowser.mode, m.navBrowser.screen = true, navBrowseModeByAlbum, navBrowseScreenTracks
			m.navBrowser.prov = &commandsTestProvider{}
			m.navBrowser.tracks = hyprTracks()
		}, func(m Model) []string {
			return names(m.navBrowser.searchIdx, func(i int) string { return trackViewName(m.navBrowser.tracks[i]) })
		}},
	}
	hypr := map[string][]string{
		"playlist manager tracks": {"Zed - hyprland lullaby", "Ryan R. Hughes - Hyprland After Dark", "Ana - HYPR/ROUTE"},
		"provider browser tracks": {"Zed - hyprland lullaby", "Ryan R. Hughes - Hyprland After Dark", "Ana - HYPR/ROUTE"},
		"subscribed shows":        {"zz", "Hyprland After Dark"},
	}
	dvorak := map[string][]string{
		"playlist manager tracks": {"Antonín Dvořák - Humoresque"},
		"provider browser tracks": {"Antonín Dvořák - Humoresque"},
		"subscribed shows":        {"Humoresque"},
		"playlist manager list":   {"Dvořák Favourites"},
		"provider list":           {"Dvořák Favourites"},
	}
	for _, p := range pickers {
		t.Run(p.name, func(t *testing.T) {
			m := feed(t, pickerModel(t, p.open), "xterm-kitty", "/Hypr")
			want, ok := hypr[p.name]
			if !ok {
				want = []string{"zz hypr", "Hyprland After Dark"}
			}
			if got := p.matches(m); !slices.Equal(got, want) {
				t.Fatalf("Hypr matches %q, want %q in the list's order", got, want)
			}
			m = feed(t, m, "xterm-kitty", "\x1b[127;130u\x7f\x7f\x7fdvorak") // Shift+Backspace with Num Lock, then Backspace
			want, ok = dvorak[p.name]
			if !ok {
				want = []string{"Dvořák"}
			}
			if got := p.matches(m); !slices.Equal(got, want) {
				t.Fatalf("dvorak matches %q, want %q", got, want)
			}
		})
	}
}

// The keymap's filter (? then /, from the library) matches the key or the
// action as shown, contiguous and case folded: a subsequence finds nothing.
func TestKeymapFilterMatchesContiguously(t *testing.T) {
	m := albumModel(t)
	m = feed(t, m, "xterm-kitty", "?/")
	if !m.keymap.visible || !m.keymap.searching {
		t.Fatal("? then / did not open the keymap's filter")
	}
	m = feed(t, m, "xterm-kitty", "FILTER")
	if len(m.keymap.filtered) == 0 {
		t.Fatal("FILTER matches nothing; want the Filter key")
	}
	for _, i := range m.keymap.filtered {
		if e := m.keymap.entries[i]; !strings.Contains(strings.ToLower(e.key), "filter") && !strings.Contains(strings.ToLower(e.action), "filter") {
			t.Errorf("FILTER matched %q %q", e.key, e.action)
		}
	}
	m = feed(t, m, "xterm-kitty", "\x15fltr")
	if len(m.keymap.filtered) != 0 {
		t.Fatalf("a subsequence matched %d entries", len(m.keymap.filtered))
	}
}

// Where the cliamp overlays are reached (Pretty Good Duck review of
// 87fb2788): the library is the main screen in every ddsonic session
// (main.go SetLibrary), and its gate (handleLibraryKey) takes F, p, t and
// Ctrl+V in a list and in the queue before handleKey's switch that opens
// the subscribed shows, the playlist manager, the theme picker and the
// visualizer picker; focusProvider's / is behind the same gate. ? opens
// the keymap ahead of the gate.
func TestCliampOverlaysAreBehindTheLibraryGate(t *testing.T) {
	m := albumModel(t)
	m = pressSeq(t, m, "\r") // a queue to show
	for _, where := range []string{"library", "queue"} {
		if where == "queue" {
			m = pressSeq(t, m, "\t")
		}
		for _, seq := range []string{"F", "p", "t", "\x16", "N", "o"} {
			got := feed(t, libClone(m), "xterm-256color", seq)
			if got.subs.visible || got.plManager.visible || got.themePicker.visible || got.visPicker.visible || got.navBrowser.visible || got.provSearch.active {
				t.Errorf("%s: %q opened a cliamp overlay", where, seq)
			}
		}
		if got := feed(t, libClone(m), "xterm-256color", "?"); !got.keymap.visible {
			t.Errorf("%s: ? did not open the keymap", where)
		}
	}
}
