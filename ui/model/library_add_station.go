package model

// ddsonic: a in Radio → Favorites adds a station of the listener's own.
// The form asks for the stream's address, then its name, over the list,
// one line each; the address is checked when Enter leaves it, so a typo is
// corrected before the name is asked. Saving appends the station to
// radios.toml, which waits for a file lock and the disk, so it runs as a
// command and libStationAddedMsg brings the outcome. Favorites then lists
// the station, and radio's catalog sync, which the save starts, puts it in
// search.

import (
	"errors"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/external/radio"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/ui"
)

// The form's steps.
const (
	addStepURL = iota
	addStepName
)

// The form's text fields, for the shared text editor.
const (
	libAddURLField  = "lib-add-station-url"
	libAddNameField = "lib-add-station-name"
)

// libAddStation is the add-station form while it is open.
type libAddStation struct {
	adder  library.StationAdder
	step   int
	url    string
	name   string
	err    string // why the last Enter was refused, until the next edit
	saving bool   // the save is running; the form takes no keys but Esc
}

var (
	libAddStationKey = libKeyHelp{[]string{"a"}, "a", "Add station"}
	libAddFormKeys   = []libKeyHelp{
		{[]string{"enter"}, "Enter", "Next"},
		{[]string{"esc"}, "Esc", "Cancel"},
		{[]string{"ctrl+u"}, "Ctrl+U", "Clear"},
	}
	libAddFormSaveKeys = []libKeyHelp{
		{[]string{"enter"}, "Enter", "Add"},
		{[]string{"esc"}, "Esc", "Cancel"},
		{[]string{"ctrl+u"}, "Ctrl+U", "Clear"},
	}
)

// libStationAdder is the list in front's StationAdder, when a can add a
// station there: in a loaded Favorites, with no form open.
func (m Model) libStationAdder() (library.StationAdder, bool) {
	if !m.libraryEnabled() || !m.lib.visible || m.lib.adding != nil {
		return nil, false
	}
	if _, searching := m.libSearchLevel(); searching {
		return nil, false
	}
	f := m.libTop()
	adder, ok := f.level.(library.StationAdder)
	return adder, ok && !f.loading() && f.err == nil
}

// libAddStationKeys is a's row, where a adds a station.
func (m Model) libAddStationKeys() []libKeyHelp {
	if _, ok := m.libStationAdder(); ok {
		return []libKeyHelp{libAddStationKey}
	}
	return nil
}

// libAddFormKeyView is the form's key table.
func (m Model) libAddFormKeyView() libKeyView {
	if m.lib.adding.step == addStepName {
		return libKeyView{title: "Add Station", own: libAddFormSaveKeys}
	}
	return libKeyView{title: "Add Station", own: libAddFormKeys}
}

// libOpenAddStation opens the form where a adds a station.
func (m *Model) libOpenAddStation() {
	if adder, ok := m.libStationAdder(); ok {
		m.lib.adding = &libAddStation{adder: adder}
	}
}

// field is the field the form is on, by its editor name.
func (a *libAddStation) field() (name string, value *string) {
	if a.step == addStepName {
		return libAddNameField, &a.name
	}
	return libAddURLField, &a.url
}

// handleLibAddStationKey is the form's keys: every key but Enter, Esc and
// the editor's is text.
func (m *Model) handleLibAddStationKey(msg tea.KeyPressMsg) tea.Cmd {
	a := m.lib.adding
	if msg.String() == "esc" {
		m.lib.adding = nil
		return nil
	}
	if a.saving {
		return nil
	}
	if msg.String() != "enter" {
		field, value := a.field()
		if m.editText(field, value, msg) {
			a.err = ""
		}
		return nil
	}
	if a.step == addStepURL {
		if err := radio.CheckStationURL(a.url); err != nil {
			a.err = libAddStationError(err)
			return nil
		}
		a.step, a.err = addStepName, ""
		return nil
	}
	if strings.TrimSpace(a.name) == "" {
		a.err = libAddStationError(radio.ErrStationName)
		return nil
	}
	a.saving = true
	adder, name, url := a.adder, a.name, a.url
	return func() tea.Msg {
		_, err := adder.AddStation(name, url)
		return libStationAddedMsg{form: a, name: strings.TrimSpace(name), err: err}
	}
}

// libAddStationPaste puts pasted text in the form's field.
func (m *Model) libAddStationPaste(content string) {
	a := m.lib.adding
	if a.saving {
		return
	}
	field, value := a.field()
	m.insertText(field, value, strings.ReplaceAll(strings.ReplaceAll(content, "\r", ""), "\n", ""))
	a.err = ""
}

// libStationAddedMsg reports the end of the save the form started.
type libStationAddedMsg struct {
	form *libAddStation
	name string
	err  error
}

// libStationAdded shows the outcome of a save. A refusal returns the form
// to the field to correct; a failure to save keeps it, to try again. A
// saved station closes the form, and Favorites is reread.
func (m *Model) libStationAdded(msg libStationAddedMsg) tea.Cmd {
	a := msg.form
	a.saving = false
	open := m.lib.adding == a // Esc may have closed it meanwhile
	switch {
	case msg.err == nil:
		if open {
			m.lib.adding = nil
		}
		m.status.Showf(statusTTLMedium, "Added station: %s", msg.name)
		return m.libraryCatalogChanged(catalog.Radio)
	case !open:
		m.status.Errorf(statusTTLDefault, "Station not added: %s", libAddStationError(msg.err))
	case errors.Is(msg.err, radio.ErrStationURL), errors.Is(msg.err, radio.ErrStationExists):
		a.step, a.err = addStepURL, libAddStationError(msg.err)
	default:
		a.err = libAddStationError(msg.err)
	}
	return nil
}

// libAddStationError is err as the form says it: a refusal's reason alone,
// with an upper-case start.
func libAddStationError(err error) string {
	text := err.Error()
	for _, reason := range []error{radio.ErrStationURL, radio.ErrStationName, radio.ErrStationExists} {
		if errors.Is(err, reason) {
			text = reason.Error()
		}
	}
	return strings.ToUpper(text[:1]) + text[1:]
}

// libAddStationLines is the form as the lines over the list.
func (m Model) libAddStationLines() []string {
	a := m.lib.adding
	if a == nil {
		return nil
	}
	var lines []string
	if a.step == addStepURL {
		lines = append(lines, m.promptHeader(libAddURLField, "Stream address", a.url))
	} else {
		lines = append(lines,
			dimStyle.Render(truncate("  Stream address: "+a.url, ui.PanelWidth)),
			m.promptHeader(libAddNameField, "Name", a.name))
	}
	switch {
	case a.saving:
		lines = append(lines, dimStyle.Render("  Adding…"))
	case a.err != "":
		lines = append(lines, errorStyle.Render(truncate("  "+a.err, ui.PanelWidth)))
	}
	return lines
}
