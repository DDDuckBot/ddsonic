package model

// ddsonic: I and E in Radio → Favorites. I asks for a station file (TOML,
// M3U, M3U8 or PLS) and adds its new stations as the listener's own, as a
// does; E asks for a new file (.toml or .m3u) and writes the stations
// Favorites lists to it. Each asks over the list in the add form's prompt
// (library_add_station.go), and reads or writes off the UI goroutine;
// libStationsTransferredMsg brings the outcome. The status line gives
// counts only: never the file, nor a station or address from it.

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/external/radio"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/resolve"
	"github.com/bjarneo/cliamp/ui"
)

// libTransfer is the import or export prompt while it is open.
type libTransfer struct {
	export   bool
	importer library.StationImporter
	path     string
}

const libTransferField = "lib-transfer-path"

var (
	libTransferKeys = []libKeyHelp{{[]string{"I"}, "I", "Import"}, {[]string{"E"}, "E", "Export"}}
	libImportKeys   = []libKeyHelp{
		{[]string{"enter"}, "Enter", "Import"},
		{[]string{"esc"}, "Esc", "Cancel"},
		{[]string{"ctrl+u"}, "Ctrl+U", "Clear"},
	}
	libExportKeys = []libKeyHelp{
		{[]string{"enter"}, "Enter", "Export"},
		{[]string{"esc"}, "Esc", "Cancel"},
		{[]string{"ctrl+u"}, "Ctrl+U", "Clear"},
	}
	errTransferPath = errors.New("give the file's full path, starting with / or ~/")
	errImportSave   = errors.New("could not save the stations; nothing was imported")
)

// libStationImporter is Favorites' StationImporter, where I and E apply:
// where a adds a station.
func (m Model) libStationImporter() (library.StationImporter, bool) {
	adder, ok := m.libStationAdder()
	if !ok {
		return nil, false
	}
	importer, ok := adder.(library.StationImporter)
	return importer, ok
}

// libTransferStationKeys is I's and E's row, in Favorites.
func (m Model) libTransferStationKeys() []libKeyHelp {
	if _, ok := m.libStationImporter(); ok {
		return libTransferKeys
	}
	return nil
}

// libTransferKeyView is the prompt's key table.
func (m Model) libTransferKeyView() libKeyView {
	if m.lib.adding.transfer.export {
		return libKeyView{title: "Export Favorites", own: libExportKeys}
	}
	return libKeyView{title: "Import Stations", own: libImportKeys}
}

// libOpenTransfer opens the import prompt, or the export prompt.
func (m *Model) libOpenTransfer(export bool) {
	importer, ok := m.libStationImporter()
	if !ok {
		return
	}
	m.textInput = textEditor{}
	m.lib.adding = &libAddStation{transfer: &libTransfer{export: export, importer: importer}}
}

// libStartTransfer reads and imports the file, or writes the export, off
// the UI goroutine. The export is of the stations Favorites lists now.
func (m *Model) libStartTransfer(a *libAddStation) tea.Cmd {
	path, err := transferPath(a.transfer.path)
	if err != nil {
		a.err = libTransferError(err, "")
		return nil
	}
	a.saving = true
	if a.transfer.export {
		var stations []playlist.Track
		channels := 0
		for _, e := range m.libTop().entries {
			switch {
			case e.Track != nil:
				stations = append(stations, *e.Track)
			case e.Channel != nil:
				channels++
			}
		}
		return func() tea.Msg {
			res, err := radio.ExportStations(path, stations)
			if err != nil {
				return libStationsTransferredMsg{form: a, err: err, failed: "Could not write the file"}
			}
			return libStationsTransferredMsg{form: a, status: exportStatus(res, channels)}
		}
	}
	importer := a.transfer.importer
	return func() tea.Msg {
		stations, err := resolve.StationFile(path)
		if err != nil {
			return libStationsTransferredMsg{form: a, err: err, failed: "Could not read the file"}
		}
		if len(stations) == 0 {
			return libStationsTransferredMsg{form: a, status: "No stations in that file"}
		}
		added, duplicate, invalid, err := importer.ImportStations(stations)
		if err != nil {
			// Its reason may be the file's or radios.toml's: say only what it means.
			return libStationsTransferredMsg{form: a, err: errImportSave, failed: errImportSave.Error()}
		}
		return libStationsTransferredMsg{form: a, status: importStatus(added, duplicate, invalid), changed: added > 0}
	}
}

// transferPath is the prompt's path as a full path: ~ is the home folder.
func transferPath(typed string) (string, error) {
	path := strings.TrimSpace(typed)
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", errTransferPath
		}
		path = filepath.Join(home, path[1:])
	}
	if !filepath.IsAbs(path) {
		return "", errTransferPath
	}
	return filepath.Clean(path), nil
}

func countOf(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// importStatus is an import's outcome, in counts.
func importStatus(added, duplicate, invalid int) string {
	parts := []string{"No new stations"}
	if added > 0 {
		parts[0] = "Imported " + countOf(added, "station", "stations")
	}
	if duplicate > 0 {
		parts = append(parts, countOf(duplicate, "duplicate", "duplicates")+" skipped")
	}
	if invalid > 0 {
		parts = append(parts, countOf(invalid, "entry", "entries")+" not a stream, left out")
	}
	return strings.Join(parts, " · ")
}

// exportStatus is an export's outcome, in counts.
func exportStatus(res radio.ExportResult, channels int) string {
	parts := []string{"Exported " + countOf(res.Written, "station", "stations")}
	if res.Redacted > 0 {
		parts = append(parts, countOf(res.Redacted, "address", "addresses")+" without its credentials")
	}
	if channels > 0 {
		parts = append(parts, countOf(channels, "channel", "channels")+" not exported")
	}
	if res.Omitted > 0 {
		parts = append(parts, countOf(res.Omitted, "station", "stations")+" not a stream, left out")
	}
	return strings.Join(parts, " · ")
}

// libTransferError is err as the prompt says it, naming neither the file
// nor anything in it: a known reason, or failed.
func libTransferError(err error, failed string) string {
	text := failed
	switch {
	case errors.Is(err, errTransferPath):
		text = errTransferPath.Error()
	case errors.Is(err, resolve.ErrStationFileKind), errors.Is(err, resolve.ErrStationFileType), errors.Is(err, resolve.ErrStationFileSize), errors.Is(err, resolve.ErrStationFileHLS):
		text = err.Error()
	case errors.Is(err, radio.ErrExportFormat), errors.Is(err, radio.ErrExportExists):
		text = err.Error()
	case errors.Is(err, fs.ErrNotExist):
		text = "no such file or folder"
	case errors.Is(err, fs.ErrPermission):
		text = "permission denied"
	}
	return strings.ToUpper(text[:1]) + text[1:]
}

// libStationsTransferredMsg reports the end of an import or export.
type libStationsTransferredMsg struct {
	form    *libAddStation
	status  string // the outcome in counts, when it succeeded
	changed bool   // an import added stations
	err     error
	failed  string // what to say of an err with no reason of its own
}

// libStationsTransferred shows the outcome. A refusal or failure keeps the
// prompt with the reason; success closes it, and Favorites is reread when
// an import added stations.
func (m *Model) libStationsTransferred(msg libStationsTransferredMsg) tea.Cmd {
	a := msg.form
	a.saving = false
	open := m.lib.adding == a // Esc may have closed it meanwhile
	if msg.err != nil {
		reason := libTransferError(msg.err, msg.failed)
		if open {
			a.err = reason
		} else {
			m.status.Errorf(statusTTLDefault, "%s", reason)
		}
		return nil
	}
	if open {
		m.lib.adding = nil
	}
	m.status.Showf(statusTTLMedium, "%s", msg.status)
	if msg.changed {
		return m.libraryCatalogChanged(catalog.Radio)
	}
	return nil
}

// libTransferLines is the prompt as the lines over the list.
func (m Model) libTransferLines(a *libAddStation) []string {
	label, busy := "Import stations from file (.toml .m3u .m3u8 .pls)", "  Importing…"
	if a.transfer.export {
		label, busy = "Export Favorites to new file (.toml .m3u)", "  Exporting…"
	}
	lines := []string{m.promptHeader(libTransferField, label, a.transfer.path)}
	switch {
	case a.saving:
		lines = append(lines, dimStyle.Render(busy))
	case a.err != "":
		lines = append(lines, errorStyle.Render(truncate("  "+a.err, ui.PanelWidth)))
	}
	return lines
}
