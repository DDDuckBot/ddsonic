package model

// ddsonic (#325, owner decisions 7534304922 and 7533343730): which keys are
// text. ? opens the keymap and H cycles the key hints wherever the keyboard
// navigates; while a text input has the keyboard every printable key is
// text, those two as much as s or q. Shift+Backspace is Backspace.

import tea "charm.land/bubbletea/v2"

// textEntry reports whether a text input has the keyboard. It follows
// handleKey's order of who takes a key: the first screen or overlay shown
// decides, and the library decides last.
func (m Model) textEntry() bool {
	switch {
	case m.fullVis:
		return false
	case m.keymap.visible:
		return m.keymap.searching
	case m.devicePicker.visible:
		return false
	case m.plPicker.visible:
		return m.plPicker.screen == plPickerNewName
	case m.fileBrowser.visible:
		return m.fileBrowser.searching
	case m.spotSearch.visible:
		return m.spotSearch.screen == spotSearchInput || m.spotSearch.screen == spotSearchNewName
	case m.navBrowser.visible:
		return m.navBrowser.searching
	case m.themePicker.visible:
		return m.themePicker.filtering
	case m.visPicker.visible:
		return m.visPicker.filtering
	case m.plManager.visible:
		return m.plManager.filtering || m.plManager.screen == plMgrScreenNewName || m.plManager.screen == plMgrScreenRename
	case m.subs.visible:
		return m.subs.filtering
	case m.queue.visible, m.showInfo, m.lyrics.visible:
		return false
	case m.jumping, m.urlInputting, m.search.active, m.provSearch.active:
		return true
	}
	if !m.libraryVisible() {
		return false
	}
	if m.lib.adding != nil { // the station form (library_add_station.go)
		return true
	}
	if m.libTop().filter.input { // ddsonic: the inline filter (#329)
		return true
	}
	_, searching := m.libSearchLevel()
	return searching && m.lib.searchInput
}

// appKey reports whether key, ? or H, is the application's here rather than
// text: no text input has the keyboard, and a library view in front lists
// it (its questions take every key).
func (m Model) appKey(key string) bool {
	if m.textEntry() {
		return false
	}
	return !m.libraryOnScreen() || m.libraryKeyView().has(key)
}

// libSearchQueryEmpty reports whether Search's input, in front, has the
// keyboard with nothing typed: the one place ? is not text but Search's help
// (#325, owner decision 7541959767). With a query, ? is text there.
func (m Model) libSearchQueryEmpty() bool {
	if m.activeScreen() != screenLibrary || m.lib.adding != nil || m.lib.removing != nil || m.lib.enrichAsking || !m.lib.searchInput {
		return false
	}
	sl, searching := m.libSearchLevel()
	return searching && sl.Query() == ""
}

// handleHelpAndHintKeys opens the keymap on ? and cycles the key hints on
// H, where they are the application's. It reports whether it took msg.
func (m *Model) handleHelpAndHintKeys(msg tea.KeyPressMsg) bool {
	switch key := msg.String(); {
	case key == "H" && m.appKey(key):
		m.cycleKeyHints()
		m.adjustScroll()
		return true
	case key == "?" && !m.keymap.visible && (m.appKey(key) || m.libSearchQueryEmpty()): // the keymap's own ? closes it
		if m.fullVis {
			m.exitFullVisualizer()
		}
		m.openKeymap()
		return true
	}
	return false
}

// normalizeBackspace makes Shift+Backspace Backspace everywhere, as legacy
// terminals already send it; the kitty keyboard protocol and xterm's
// modifyOtherKeys, which ddsonic turns on, tell them apart. The kitty
// protocol also reports Caps Lock and Num Lock with Backspace, whose name
// leaves them out: Shift with a lock key on is still Shift (#329, Pretty
// Good Duck §12). In a text input Ctrl+H is Backspace too, as in readline:
// some terminals (rxvt-unicode, or one set to send ^H for Backspace) send ^H
// for Shift+Backspace, which is then indistinguishable from Ctrl+H.
func (m Model) normalizeBackspace(msg tea.KeyPressMsg) tea.KeyPressMsg {
	switch {
	case msg.Code == tea.KeyBackspace && msg.Mod&^textLockMods == tea.ModShift:
		msg.Mod &^= tea.ModShift
	case msg.Code == 'h' && msg.Mod == tea.ModCtrl && msg.Text == "" && m.textEntry():
		msg = tea.KeyPressMsg{Code: tea.KeyBackspace}
	}
	return msg
}

// textLockMods are the lock keys a terminal may report with a key; they
// change no key's meaning here, and a key's name leaves them out.
const textLockMods = tea.ModCapsLock | tea.ModNumLock | tea.ModScrollLock
