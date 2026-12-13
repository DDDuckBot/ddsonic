package model

// ddsonic (#330, ErgoDuck): help lists the keys that work where it was
// opened, and the live sequence reads as the Queue while saved collections
// stay Playlists.

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// keymapRows is the keymap's selectable rows as "key action".
func keymapRows(m Model) []string {
	var out []string
	for _, e := range m.keymap.entries {
		if !e.divider {
			out = append(out, e.key+" "+e.action)
		}
	}
	return out
}

// Over the library's overlays, the overlay takes every key but its own,
// help, the hint toggle and q: help lists only those, not cliamp's main
// screen keys (ErgoDuck capture 112: w, p, u and A).
func TestOverlayHelpOverLibraryListsOnlyLiveKeys(t *testing.T) {
	queue, _ := newQueueModel(t)
	overlays := map[string]Model{
		"Track Info": queuePress(libClone(queue), "i"),
		"Up Next":    queuePress(libClone(queue), "A"),
	}
	for name, m := range overlays {
		m = queuePress(m, "?")
		if !m.keymap.visible {
			t.Fatalf("%s: ? did not open help", name)
		}
		rows := keymapRows(m)
		for _, dead := range []string{"w ", "p ", "u Load", "A ", "Space ", "o ", "x "} {
			if i := slices.IndexFunc(rows, func(r string) bool { return strings.HasPrefix(r, dead) }); i >= 0 {
				t.Errorf("%s: help lists %q, which the overlay swallows", name, rows[i])
			}
		}
		for _, e := range m.keymap.entries {
			if e.divider && strings.Contains(e.action, "player & library") {
				t.Errorf("%s: help lists cliamp's player & library section", name)
			}
		}
		if !slices.Contains(rows, "q Quit") {
			t.Errorf("%s: help lacks q Quit: %q", name, rows)
		}
	}
	info := queuePress(queuePress(libClone(queue), "i"), "?")
	for _, want := range []string{"Esc Close", "j k Scroll"} {
		if !slices.Contains(keymapRows(info), want) {
			t.Errorf("Track Info help lacks %q: %q", want, keymapRows(info))
		}
	}
}

// Help's ? and Esc return to the view it was opened from, and its footer
// says so; the views' ? opens their own keys, not "All keys" (ErgoDuck 038,
// 041: help is contextual).
func TestHelpLabelsAreContextualAndReturn(t *testing.T) {
	for name, m := range libViews(t) {
		if name == "Library Search" { // ? is text there once typed
			continue
		}
		if bar := ansi.Strip(strings.Join(m.libKeyBarLines(400), " ")); !barHas(bar, "Help") || strings.Contains(bar, "All keys") {
			t.Errorf("%s: bar %q, want ? Help and no All keys", name, bar)
		}
		help := queuePress(libClone(m), "?")
		footer := ansi.Strip(help.keymapHelpLine())
		if !strings.Contains(footer, "Esc ?") || !barHas(footer, "Back") || barHas(footer, "Help") {
			t.Errorf("%s: help footer %q, want Esc ? Back", name, footer)
		}
		if back := queuePress(help, "?"); back.keymap.visible || back.activeScreen() != m.activeScreen() {
			t.Errorf("%s: ? in help did not return", name)
		}
	}
}

// The live sequence Tab shows is the Queue in its title, its header, its
// filter's help and its undo; saved collections stay Playlists (ErgoDuck
// 027, 034, 103).
func TestQueueReadsAsQueue(t *testing.T) {
	for _, width := range []int{80, 120} {
		m := albumModel(t)
		m = libPress(t, m, "enter")
		m = libPress(t, m, "tab")
		m = resized(t, m, width, 24+16*(width-80)/40)
		wantInView(t, viewText(m), []string{"[Queue]", "Queue ──"}, []string{"[Playlist]", "Playlist ──"})

		filtered := typeText(t, libPress(t, libClone(m), "/"), "autumn")
		wantInView(t, viewText(filtered), []string{"[Queue]", "Queue ──"}, []string{"Playlist"})
		if mode, label := filtered.keymapContext(); mode != commandModeSearch || label != "Queue Filter" {
			t.Errorf("%d: the queue filter's help is %q", width, label)
		}

		upNext := libPress(t, libClone(m), "a") // play next: the Up Next count, not the queue's
		wantInView(t, viewText(upNext), []string{"[Up next: 1]"}, []string{"[Queue: 1]"})

		m = libPress(t, m, "x")
		m = libPress(t, m, "u")
		if got := m.status.text; got != "Restored previous queue state" {
			t.Errorf("%d: undo status %q", width, got)
		}
	}
}

// Library help points to what is a Tab away, and help filtered for
// "playlist" finds the shell route that creates one (ErgoDuck 041: No
// matches; the expert found seek, speed and Info only in the Queue).
func TestHelpPointsToQueueAndPlaylistCreate(t *testing.T) {
	views := libViews(t)
	for _, name := range []string{"Library", "Library below the root", "Queue"} {
		m := queuePress(libClone(views[name]), "?")
		m = queuePress(m, "/")
		m = typeText(t, m, "playlist")
		var rows []string
		for _, i := range m.keymap.filtered {
			rows = append(rows, m.keymap.entries[i].key+" "+m.keymap.entries[i].action)
		}
		if !slices.ContainsFunc(rows, func(r string) bool { return strings.HasPrefix(r, "ddsonic playlist create") }) {
			t.Errorf("%s: help filtered for playlist lists %q, want the create route", name, rows)
		}
		if strings.Contains(viewText(m), "No matches") {
			t.Errorf("%s: help filtered for playlist shows No matches", name)
		}
		back := queuePress(queuePress(m, "esc"), "esc")
		if back.keymap.visible || back.activeScreen() != views[name].activeScreen() {
			t.Errorf("%s: Esc Esc did not return from filtered help", name)
		}
	}
	m := queuePress(libClone(views["Library"]), "?")
	m = typeText(t, queuePress(m, "/"), "info")
	if len(m.keymap.filtered) == 0 || m.keymap.entries[m.keymap.filtered[0]].key != "Tab" {
		t.Errorf("Library help filtered for info: %d rows, want Tab's Queue pointer first", len(m.keymap.filtered))
	}
}
