package model

// ddsonic: the key table of each library view (Library, Search Results,
// Library Search, Queue). A view's table lists the library's own keys and
// the cliamp keys it passes through. The gate (handleLibraryKey) passes
// exactly the table's cliamp keys, and the key bar at the bottom and the
// keymap overlay's entries render the table, so a cliamp key works in a view
// if and only if it is listed. The library's own keys are handled in
// handleLibraryKey's switch, except q, which handleKey handles; a new one
// needs its row here too. One row follows the selection: f, on a directory
// station (library_favorite.go).

import (
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/bjarneo/cliamp/internal/appdir"
)

// libKeyHelp is one row of a view's keys.
type libKeyHelp struct {
	keys     []string // KeyPressMsg.String values handled for this row
	keyLabel string
	label    string
}

// libKeyView is one view's key table.
type libKeyView struct {
	title string
	own   []libKeyHelp // handled by the library
	pass  []libKeyHelp // reach cliamp's own handlers through the gate
}

var (
	libMoveKeys = []libKeyHelp{
		{[]string{"up", "k", "down", "j"}, "j k", "Move"},
		{[]string{"g", "home", "G", "end"}, "g G", "Top, bottom"},
		{[]string{"pgup", "ctrl+u", "pgdown", "ctrl+d"}, "PgUp PgDn", "Page"},
	}
	libOpenKey    = libKeyHelp{[]string{"enter", "l", "right"}, "Enter l", "Open"}
	libBackKey    = libKeyHelp{[]string{"esc", "h", "left", "backspace"}, "Esc h", "Back"}
	libPauseKey   = libKeyHelp{[]string{"space"}, "Space", "Pause"}
	libQuitKey    = libKeyHelp{[]string{"q"}, "q", "Quit"}
	libQueueKey   = libKeyHelp{[]string{"tab"}, "Tab", "Queue"}
	libHintsKey   = libKeyHelp{[]string{"H"}, "H", "Hints"}
	libRefreshKey = libKeyHelp{[]string{"r"}, "r", "Sync"}
	// libEQKey passes in the queue always; it is listed only where e
	// cycles the preset (eqCycleEnabled).
	libEQKey = libKeyHelp{[]string{"e"}, "e", "EQ"}
	// libSkipKey is the library's previous/next track, in every view but
	// the search input.
	libSkipKey = libKeyHelp{[]string{"p", "n"}, "p n", "Prev, next"}
	// libSourceKey and libTypeKey step through search's sources and the
	// shown source's result types, in the query and the results, where each
	// selector shows (libSearchTabsKey).
	libSourceKey = libKeyHelp{[]string{"shift+up", "shift+down"}, "Shift ↑ ↓", "Source"}
	libTypeKey   = libKeyHelp{[]string{"shift+left", "shift+right"}, "Shift ← →", "Type"}

	// In search results, the back keys return to the query instead.
	libResultBackKeys = []libKeyHelp{
		{[]string{"/", "esc", "h", "left", "backspace"}, "/ Esc h", "Query"},
		libPauseKey, libSkipKey, libQueueKey, libQuitKey,
	}
	// The search input takes q as text.
	libSearchInputKeys = []libKeyHelp{
		{[]string{"enter", "down", "tab"}, "Enter Tab", "Results"},
		{[]string{"esc"}, "Esc", "Close"},
		{[]string{"ctrl+u"}, "Ctrl+U", "Clear"},
	}
	libQueueKeys = []libKeyHelp{
		{[]string{"tab", "esc", "b"}, "Tab Esc", "Library"},
		libSkipKey,
		{[]string{"X"}, "X", "Clear queue"}, // library_queue_clear.go
		{[]string{"u"}, "u", "Undo"},        // the queue's own: cliamp's u loads a URL (#325)
	}

	// libPlayerKeys are cliamp's transport keys, live in every view but the
	// search input.
	libPlayerKeys = []libKeyHelp{
		{[]string{"s"}, "s", "Stop"},
		{[]string{"+", "=", "-"}, "+ -", "Volume"},
		{[]string{"M"}, "M", "Mute"},  // mute_ddsonic.go
		{[]string{"Z"}, "Z", "Sleep"}, // the sleep timer (sleep_ddsonic.go)
		libHintsKey,                   // Full, Minimal, Off (key_hints.go)
		{[]string{"?"}, "?", "Help"},  // the keymap: this view's keys, whatever the bar shows (#330)
	}

	// libQueuePassKeys are cliamp's queue keys, live while the queue has the
	// screen. Ctrl+I (Metadata, which terminals send as Tab) and m (Mono)
	// stay swallowed; n and p are the library's.
	libQueuePassKeys = slices.Concat(libMoveKeys, []libKeyHelp{
		{[]string{"enter"}, "Enter", "Play"},
		libPauseKey,
		{[]string{"left", "right"}, "← →", "Seek"},
		{[]string{"shift+left", "shift+right"}, "Shift ← →", "Seek far"},
		{[]string{"/"}, "/", "Filter"},
		{[]string{"z"}, "z", "Shuffle"},
		{[]string{"r"}, "r", "Repeat"},
		{[]string{"a"}, "a", "Play next"},
		{[]string{"A"}, "A", "Up next"},
		{[]string{"x"}, "x", "Remove"},
		{[]string{"shift+up", "shift+down"}, "Shift ↑ ↓", "Reorder"},
		libEQKey,
		{[]string{"v"}, "v", "Visualizer"},
		{[]string{"[", "]"}, "[ ]", "Speed"},
		{[]string{"i"}, "i", "Info"},
		{[]string{"y"}, "y", "Lyrics"},
		{[]string{"J"}, "J", "Jump"}, // #325: J, not Ctrl+J
		libQuitKey,                   // for the bar: handleKey quits on q before the gate
	})

	// The gate's sets, read from the tables.
	libraryPassthroughKeys = libKeySet(libPlayerKeys)
	queuePassthroughKeys   = libKeySet(libQueuePassKeys)
)

func libKeySet(rows []libKeyHelp) map[string]bool {
	set := make(map[string]bool)
	for _, r := range rows {
		for _, k := range r.keys {
			set[k] = true
		}
	}
	return set
}

// libraryKeyView is the key table of the library view in front: the queue
// while Tab has handed it the screen, else the top of the stack.
func (m Model) libraryKeyView() libKeyView {
	if !m.lib.visible {
		pass := slices.Concat(libQueuePassKeys, libPlayerKeys)
		if !m.eqCycleEnabled() {
			pass = slices.DeleteFunc(pass, func(r libKeyHelp) bool { return r.label == libEQKey.label })
		}
		return libKeyView{title: "Queue", own: slices.Concat(libQueueKeys, m.libFavoriteKeys()), pass: pass}
	}
	if m.lib.adding != nil { // the form takes every other key as text
		return m.libAddFormKeyView()
	}
	if m.lib.removing != nil { // the question takes every key
		return libKeyView{title: "Remove Station", own: libRemoveStationKeys}
	}
	if m.lib.enrichAsking { // ddsonic: library_settings_metadata_ddsonic.go
		return libKeyView{title: "Metadata Enrichment", own: libMetadataAskKeys}
	}
	open := libOpenKey
	if m.libSettingSelected() { // ddsonic: Enter changes a setting (library_settings.go)
		open = m.libSettingKey()
	}
	own := slices.Concat(libMoveKeys, []libKeyHelp{open}, m.libFavoriteKeys(), m.libAddStationKeys(), m.libEditStationKeys(), m.libTransferStationKeys(), m.libStationDetailsKeys(), m.libSurpriseKeys(), m.libPinKeys())
	if _, searching := m.libSearchLevel(); searching {
		if m.lib.searchInput { // the input takes every other key as text
			return libKeyView{title: "Library Search", own: slices.Concat(libSearchInputKeys, m.libSearchTabsKey())}
		}
		return libKeyView{title: "Search Results", own: slices.Concat(own, m.libSearchTabsKey(), libResultBackKeys), pass: libPlayerKeys}
	}
	if f := m.libTop(); f.filter.input { // ddsonic: the filter's line takes every other key as text (#329)
		return libKeyView{title: "Filter", own: libFilterInputKeys}
	}
	if m.libTop().filter.on {
		own = append(own, libFilterClearKey)
	}
	if back := libBackKey; len(m.lib.stack) > 1 {
		if m.libTop().filter.on { // Esc clears the filter first
			back = libKeyHelp{[]string{"h", "left", "backspace"}, "h", "Back"}
		}
		own = append(own, back)
	}
	if m.libFilterable() { // a menu has no / (#329, owner 7571189253)
		own = append(own, libFilterKey)
	}
	own = append(own, m.libSortKeys()...) // ddsonic: #297
	// ddsonic: X clears Recently Played (library_recent.go).
	own = append(own, m.libClearKeys()...)
	own = append(own, libPauseKey, libSkipKey, libQueueKey)
	if m.lib.refresh != nil {
		own = append(own, libRefreshKey)
	}
	own = append(own, libQuitKey)
	return libKeyView{title: "Library", own: own, pass: libPlayerKeys}
}

// has reports whether key is live in the view.
func (v libKeyView) has(key string) bool {
	return slices.ContainsFunc(slices.Concat(v.own, v.pass), func(r libKeyHelp) bool {
		return slices.Contains(r.keys, key)
	})
}

// libraryOnScreen reports whether one of the library's views is in front,
// rather than a cliamp screen or overlay opened over it.
func (m Model) libraryOnScreen() bool {
	if !m.libraryEnabled() {
		return false
	}
	s := m.activeScreen()
	return s == screenLibrary || s == screenMain
}

// libraryQuitsOnQ reports whether q quits at once: the library is enabled
// and no text input, nor a cliamp screen the library does not open, has the
// keyboard. Over the library's own overlays (Up next, track info, lyrics,
// the keymap ? opens over them) it quits too. The cliamp screens are
// listed defensively: the library swallows the keys that open them.
func (m Model) libraryQuitsOnQ() bool {
	if !m.libraryEnabled() {
		return false
	}
	switch {
	case m.keymap.searching, m.jumping, m.urlInputting, m.search.active,
		m.devicePicker.visible, m.plPicker.visible, m.fileBrowser.visible, m.spotSearch.visible,
		m.themePicker.visible, m.visPicker.visible, m.plManager.visible:
		return false
	}
	if m.lib.visible && (m.lib.adding != nil || m.lib.removing != nil || m.lib.enrichAsking) {
		return false // the add-station form takes q as text, the question as No
	}
	if m.lib.visible && m.libTop().filter.input { // ddsonic: the filter's text (#329)
		return false
	}
	_, searching := m.libSearchLevel()
	return !(m.lib.visible && searching && m.lib.searchInput)
}

// libMinBodyRows is the list height the key bar never takes rows from: a
// terminal too short for the whole bar shows its first rows.
const libMinBodyRows = 3

// libKeyBar renders the view's keys, wrapped to width, in at most the rows
// the layout gave it (all of them before any layout). ok is false when no
// library view is in front.
func (m Model) libKeyBar(width int) (bar string, ok bool) {
	if !m.libraryOnScreen() {
		return "", false
	}
	lines := m.libKeyBarLines(width)
	if n := m.lib.barRows; n > 0 && len(lines) > n {
		lines = lines[:n]
	}
	return strings.Join(lines, "\n"), true
}

// libMinimalKeys are the keys whose rows a library view's bar keeps in
// Minimal: moving, open or play, back, the filter, pause, the queue
// switch, quit, the hint toggle and the keymap. A row stays when it handles
// any of them.
var libMinimalKeys = []string{"up", "enter", "esc", "/", "space", "tab", "q", "H", "?"}

// libMinimalRows keeps the rows of a view's table that Minimal shows. A question
// or form (Add Station, Remove Station) keeps all its rows: each answers it.
// A pending confirmation keeps the row that answers it (ddsonic: X Confirm
// clear, while Recently Played's X has asked; library_recent.go).
func (m Model) libMinimalRows(rows []libKeyHelp) []libKeyHelp {
	if m.lib.visible && (m.lib.adding != nil || m.lib.removing != nil || m.lib.enrichAsking) {
		return rows
	}
	return slices.DeleteFunc(slices.Clone(rows), func(r libKeyHelp) bool {
		if r.label == libConfirmRecentKey.label {
			return false
		}
		return !slices.ContainsFunc(r.keys, func(k string) bool { return slices.Contains(libMinimalKeys, k) })
	})
}

func (m Model) libKeyBarLines(width int) []string {
	v := m.libraryKeyView()
	rows := slices.Concat(v.own, v.pass)
	if m.keyHints == keyHintsMinimal {
		rows = m.libMinimalRows(rows)
	}
	var lines []string
	line := ""
	for _, r := range rows {
		hint := helpKey(r.keyLabel, r.label)
		switch {
		case line == "":
			line = hint
		case lipgloss.Width(line)+1+lipgloss.Width(hint) <= width:
			line += " " + hint
		default:
			lines = append(lines, ansi.Truncate(line, width, ""))
			line = hint
		}
	}
	if line != "" {
		lines = append(lines, ansi.Truncate(line, width, ""))
	}
	return lines
}

// libFitKeyBar gives the key bar its rows for a frame of width and a body of
// body rows before the bar, and returns the rows beyond the one the layout
// already counts for the hint bar.
func (m *Model) libFitKeyBar(width, body int) int {
	m.lib.barRows = 0
	if !m.libraryOnScreen() {
		return 0
	}
	extra := max(0, min(len(m.libKeyBarLines(width))-1, body-libMinBodyRows))
	m.lib.barRows = 1 + extra
	return extra
}

// libraryKeymapEntries lists the view's keys, for the keymap overlay. In
// search it is Search's help (#325): first Search's own keys (the selectors
// and the way between the query and the results), then the query syntax,
// then the view's other keys.
func (m Model) libraryKeymapEntries() []keymapEntry {
	v := m.libraryKeyView()
	rows := slices.Concat(v.own, v.pass)
	var out []keymapEntry
	if _, searching := m.libSearchLevel(); searching {
		lead := m.libSearchTabsKey()
		if m.lib.searchInput {
			lead = append(lead, libSearchInputKeys...)
		} else {
			lead = append(lead, libResultBackKeys[0]) // / Esc h: the query
		}
		out = append(out, keymapEntry{action: "— Search —", divider: true})
		for _, r := range lead {
			out = append(out, keymapEntry{key: r.keyLabel, action: r.label})
		}
		out = append(out, keymapEntry{divider: true}) // a blank line between sections (#325)
		out = append(out, libSearchSyntaxHelp...)
		rows = slices.DeleteFunc(rows, func(r libKeyHelp) bool {
			return slices.ContainsFunc(lead, func(l libKeyHelp) bool { return l.keyLabel == r.keyLabel && l.label == r.label })
		})
	}
	if len(out) > 0 {
		out = append(out, keymapEntry{divider: true})
	}
	out = append(out, keymapEntry{action: "— current: " + v.title + " —", divider: true})
	for _, r := range rows {
		out = append(out, keymapEntry{key: r.keyLabel, action: r.label})
	}
	switch v.title {
	case "Library":
		out = append(out, libHelpPointers...)
	case "Queue":
		out = append(out, libHelpPointers[0], libHelpPointers[2])
	}
	return out
}

// libHelpPointers point from help to what is elsewhere (#330, ErgoDuck): the
// player keys a Tab away in the Queue, and the shell route that creates a
// saved playlist, which the TUI does not.
var libHelpPointers = []keymapEntry{
	{action: "— elsewhere —", divider: true},
	{key: "Tab", action: "Queue: seek, speed, Track Info and lyrics"},
	{key: appdir.Name + ` playlist create "Name"`, action: "Create a saved playlist from the shell"},
}

// libSearchSyntaxHelp is search's query syntax, which only the keymap
// (contextual help) and the user guide teach: never the screen (#325).
var libSearchSyntaxHelp = []keymapEntry{
	{action: "— search query —", divider: true},
	{key: "bee sym", action: "Every word, as a prefix"},
	{key: `"…"`, action: "Exact phrase"},
	{key: "artist: album: title: genre:", action: "One field"},
	{key: "/…/", action: "Regular expression, any case"},
	{key: "artist:/…/", action: "Regular expression in one field"},
}

// libOverlayKeymapEntries are the keys that still work over an overlay the
// library opened (Track Info, Lyrics, Up Next, Jump): the overlay takes the
// rest, so help lists no main-screen keys there (#330, ErgoDuck 112).
func (m Model) libOverlayKeymapEntries() []keymapEntry {
	var out []keymapEntry
	for _, r := range []libKeyHelp{libHintsKey, libQuitKey} {
		if r.label == libQuitKey.label && !m.libraryQuitsOnQ() {
			continue
		}
		out = append(out, keymapEntry{key: r.keyLabel, action: r.label})
	}
	return out
}
