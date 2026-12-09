package model

// ddsonic: #319, Cover Duck §21. Pinned Library destinations. P pins the
// selection when it is a destination the Library can pin (library/pins.go):
// a source's row on the Music root, or a list its menus lead to. P on a pin,
// or on its destination, unpins it. Shift+↑ ↓ on a pin moves it among the
// pins shown. A change saves the whole list first (config.toml
// library_pins), as Settings saves its values; a failed save changes
// nothing. The root then reloads at once, keeping its cursor on the same
// row, so Back still returns to the row that was opened.

import (
	"slices"
	"strings"

	"github.com/bjarneo/cliamp/library"
)

var (
	libPinKey     = libKeyHelp{[]string{"P"}, "P", "Pin"}
	libUnpinKey   = libKeyHelp{[]string{"P"}, "P", "Unpin"}
	libMovePinKey = libKeyHelp{[]string{"shift+up", "shift+down"}, "Shift ↑ ↓", "Move pin"}
)

// SetLibraryPins sets up pinning: pins are the ones the root lists (the
// same as library.Sources.Pins), save what persists a changed list, or nil
// to persist nothing. Without it, nothing can be pinned.
func (m *Model) SetLibraryPins(pins *library.Pins, save func([]library.Pin) error) {
	m.lib.pins, m.lib.pinSave = pins, save
}

// libPinTarget is the destination P would pin or unpin, and its title. ok
// is false for anything else: an item, a list deeper than the Library's
// destinations, Search, Settings, a list loading or failed, the search
// views. Below the root, the destination is named by the IDs of the rows
// opened on the way, after its source's row or after a pin's own path, so
// a list has one identity whichever way it was reached.
func (m Model) libPinTarget() (pin library.Pin, title string, ok bool) {
	if m.lib.pins == nil || !m.libraryVisible() {
		return pin, "", false
	}
	if _, searching := m.libSearchLevel(); searching {
		return pin, "", false
	}
	f := m.libTop()
	if f.loading() || f.err != nil || f.cursor < 0 || f.cursor >= len(f.entries) {
		return pin, "", false
	}
	e := f.entries[f.cursor]
	if len(m.lib.stack) == 1 {
		if p, ok := library.PinOf(e); ok {
			return p, e.Title, true
		}
		pin = library.Pin{Source: e.Source}
	} else {
		var path []string
		for i := range m.lib.stack[:len(m.lib.stack)-1] {
			opened := &m.lib.stack[i]
			if opened.cursor < 0 || opened.cursor >= len(opened.entries) {
				return pin, "", false
			}
			row := opened.entries[opened.cursor]
			switch p, isPin := library.PinOf(row); {
			case i == 0 && isPin:
				pin.Source = p.Source
				if p.Dest != "" {
					path = append(path, p.Dest)
				}
			case i == 0:
				pin.Source = row.Source
			default:
				path = append(path, row.ID)
			}
		}
		pin.Dest = strings.Join(append(path, e.ID), "/")
		if e.ID == "" || !library.PinnableDest(pin.Source, pin.Dest) {
			return pin, "", false
		}
	}
	if e.Open == nil {
		return pin, "", false
	}
	if _, valid := library.ParsePin(pin.Key()); !valid {
		return pin, "", false
	}
	return pin, e.Title, true
}

// libPinKeys are P's row for the selection, and Shift+↑ ↓'s on a pin when
// more than one shows.
func (m Model) libPinKeys() []libKeyHelp {
	pin, _, ok := m.libPinTarget()
	if !ok {
		return nil
	}
	if !slices.Contains(m.lib.pins.List(), pin) {
		return []libKeyHelp{libPinKey}
	}
	keys := []libKeyHelp{libUnpinKey}
	if _, onPin := m.libSelectedPin(); onPin && len(m.libShownPins()) > 1 {
		keys = append(keys, libMovePinKey)
	}
	return keys
}

// libSelectedPin is the pin the root's highlighted row shows, while the
// root is in front.
func (m Model) libSelectedPin() (library.Pin, bool) {
	if m.lib.pins == nil || !m.libraryVisible() || len(m.lib.stack) != 1 {
		return library.Pin{}, false
	}
	f := m.libTop()
	if f.cursor < 0 || f.cursor >= len(f.entries) {
		return library.Pin{}, false
	}
	return library.PinOf(f.entries[f.cursor])
}

// libShownPins are the pins the root shows, in order.
func (m Model) libShownPins() []library.Pin {
	var out []library.Pin
	for _, e := range m.lib.stack[0].entries {
		if p, ok := library.PinOf(e); ok {
			out = append(out, p)
		}
	}
	return out
}

// libTogglePin pins or unpins the selection. A sixth pin is refused: the
// limit counts the pins hidden with their source too.
func (m *Model) libTogglePin() {
	pin, title, ok := m.libPinTarget()
	if !ok {
		return
	}
	list := m.lib.pins.List()
	if i := slices.Index(list, pin); i >= 0 {
		if m.libSavePins(slices.Delete(list, i, i+1)) {
			m.status.Showf(statusTTLDefault, "Unpinned %s", title)
		}
		return
	}
	if len(list) >= library.MaxPins {
		m.status.Show("Up to five pins. Unpin one first.", statusTTLDefault)
		return
	}
	if m.libSavePins(append(list, pin)) {
		m.status.Showf(statusTTLDefault, "Pinned %s", title)
	}
}

// libMovePin moves the highlighted pin past the shown pin above or below
// it; a hidden pin keeps its place. Nothing moves past either end.
func (m *Model) libMovePin(down bool) {
	pin, ok := m.libSelectedPin()
	if !ok {
		return
	}
	shown := m.libShownPins()
	at := slices.Index(shown, pin)
	next := at - 1
	if down {
		next = at + 1
	}
	if next < 0 || next >= len(shown) {
		return
	}
	list := m.lib.pins.List()
	i, j := slices.Index(list, pin), slices.Index(list, shown[next])
	list[i], list[j] = list[j], list[i]
	m.libSavePins(list)
}

// libSavePins saves list, then makes it the pins and reloads the root. A
// failed save changes nothing and says why.
func (m *Model) libSavePins(list []library.Pin) bool {
	if m.lib.pinSave != nil {
		if err := m.lib.pinSave(list); err != nil {
			m.status.Errorf(statusTTLDefault, "Pins not changed: %s", err)
			return false
		}
	}
	m.lib.pins.Set(list)
	m.libReloadRoot()
	return true
}

// libReloadRoot reloads the Music root in place, keeping its cursor on the
// same row: the pin it showed, or the row with the same title. Its load is
// static (library.Root), so it runs here.
func (m *Model) libReloadRoot() {
	root := &m.lib.stack[0]
	key := ""
	if root.cursor >= 0 && root.cursor < len(root.entries) {
		key = libRootRowKey(root.entries[root.cursor])
	}
	entries, err := root.level.Load(m.libContext())
	if err != nil {
		return
	}
	root.setLoaded(entries)
	root.cursor = min(root.cursor, max(len(root.entries)-1, 0))
	for i, e := range root.entries {
		if libRootRowKey(e) == key {
			root.cursor = i
			break
		}
	}
	if len(m.lib.stack) == 1 {
		m.libAdjustScroll()
	}
}

// libRootRowKey names a root row across reloads: a pin by its ID, any other
// row by its title, unique on the root.
func libRootRowKey(e library.Entry) string {
	if e.ID != "" {
		return e.ID
	}
	return "title:" + e.Title
}
