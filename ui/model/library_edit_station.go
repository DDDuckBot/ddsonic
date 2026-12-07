package model

// ddsonic: e and x in Radio → Favorites edit and remove a station of the
// listener's own, a row library.CustomStation names. e opens the add form
// (library_add_station.go) filled with the station's address and name. x
// asks over the list, as the playlist manager asks before deleting: y
// removes it, any other key keeps it. Both save to radios.toml off the UI
// goroutine; Favorites is then reread and radio's catalog sync, which the
// save starts, updates search. What is playing is not touched: a station
// edited or removed while it plays plays on, as it started.

import (
	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/ui"
)

// libRemoveStation is the question x asks before removing a station.
type libRemoveStation struct {
	editor library.StationEditor
	url    string // the station's stream, its identity in radios.toml
	name   string
}

var (
	libEditStationKeys   = []libKeyHelp{{[]string{"e"}, "e", "Edit"}, {[]string{"x"}, "x", "Remove"}}
	libRemoveStationKeys = []libKeyHelp{
		{[]string{"y", "Y"}, "y", "Remove"},
		{[]string{"n", "esc"}, "n Esc", "Keep"},
	}
)

// libOwnStation is the station of the listener's own under the cursor, and
// Favorites' StationEditor, when e and x apply there: in a loaded
// Favorites whose provider edits stations, with no form or question open.
func (m Model) libOwnStation() (library.StationEditor, library.Entry, bool) {
	adder, ok := m.libStationAdder()
	if !ok || m.lib.removing != nil {
		return nil, library.Entry{}, false
	}
	editor, ok := adder.(library.StationEditor)
	f := m.libTop()
	if !ok || f.cursor < 0 || f.cursor >= len(f.entries) {
		return nil, library.Entry{}, false
	}
	e := f.entries[f.cursor]
	if _, own := library.CustomStation(e); !own {
		return nil, library.Entry{}, false
	}
	return editor, e, true
}

// libEditStationKeys is e's and x's row, on a station of the listener's own.
func (m Model) libEditStationKeys() []libKeyHelp {
	if _, _, ok := m.libOwnStation(); ok {
		return libEditStationKeys
	}
	return nil
}

// libOpenEditStation opens the form, filled with the station's address and
// name, the text cursor at each one's end.
func (m *Model) libOpenEditStation() {
	editor, e, ok := m.libOwnStation()
	if !ok {
		return
	}
	adder, _ := m.libStationAdder()
	url, _ := library.CustomStation(e)
	m.textInput = textEditor{}
	m.lib.adding = &libAddStation{adder: adder, editor: editor, editing: url, url: url, name: e.Track.Title}
}

// libAskRemoveStation asks whether to remove the station under the cursor.
func (m *Model) libAskRemoveStation() {
	editor, e, ok := m.libOwnStation()
	if !ok {
		return
	}
	url, _ := library.CustomStation(e)
	m.lib.removing = &libRemoveStation{editor: editor, url: url, name: e.Track.Title}
}

// handleLibRemoveStationKey answers the question: y removes the station,
// off the UI goroutine; any other key keeps it.
func (m *Model) handleLibRemoveStationKey(msg tea.KeyPressMsg) tea.Cmd {
	r := m.lib.removing
	m.lib.removing = nil
	if k := msg.String(); k != "y" && k != "Y" {
		return nil
	}
	return func() tea.Msg {
		return libStationRemovedMsg{name: r.name, err: r.editor.RemoveStation(r.url)}
	}
}

// libStationRemovedMsg reports the end of a removal.
type libStationRemovedMsg struct {
	name string
	err  error
}

// libStationRemoved shows the outcome of a removal; a removed station
// leaves Favorites, which is reread.
func (m *Model) libStationRemoved(msg libStationRemovedMsg) tea.Cmd {
	if msg.err != nil {
		m.status.Errorf(statusTTLDefault, "Station not removed: %s", libAddStationError(msg.err))
		return m.libraryCatalogChanged(catalog.Radio) // radios.toml may have changed under it
	}
	m.status.Showf(statusTTLMedium, "Removed station: %s", msg.name)
	return m.libraryCatalogChanged(catalog.Radio)
}

// libRemoveStationLines is the question as the line over the list.
func (m Model) libRemoveStationLines() []string {
	r := m.lib.removing
	if r == nil {
		return nil
	}
	return []string{playlistSelectedStyle.Render(truncate("> Remove \""+r.name+"\"? [y/n]", ui.PanelWidth))}
}
