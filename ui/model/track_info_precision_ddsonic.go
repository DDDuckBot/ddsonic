package model

// ddsonic: Track Info's source precision (#330). For a local WAV or FLAC
// file, Track Info and the metadata sidebar show the sample precision the
// file declares in its own header: the WAV fmt chunk (integer or IEEE float,
// and an extensible format's declared valid bits) or FLAC's STREAMINFO
// (internal/sourceprecision). Nothing is inferred from the decoder, the
// FFmpeg transport (bit_depth), the mixer or the device, and the row says
// nothing about what reaches the hardware. A file whose header is missing,
// unsupported or malformed shows no row.
//
// Rendering never reads the file. While a view shows metadata, Update asks
// once for the selected file, on a command, with a few bounded reads; the
// answer is kept for that path only and refused once the selection has
// moved on. Selecting the file again asks again.

import (
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/internal/sourceprecision"
	"github.com/bjarneo/cliamp/playlist"
)

// sourcePrecisionState is what was asked about the selected local file.
type sourcePrecisionState struct {
	path  string // the file asked about; "" none
	value string // what it declares, "" unknown or not yet answered
}

// sourcePrecisionMsg is a file's answer: its declared precision, or "".
type sourcePrecisionMsg struct{ path, value string }

// precisionPath is the local WAV or FLAC file track is, if it is one.
func precisionPath(track playlist.Track) (string, bool) {
	path := track.Path
	if path == "" || track.Stream || playlist.IsURL(path) || hasURIScheme(path) {
		return "", false
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".wav", ".wave", ".flac":
		return path, true
	}
	return "", false
}

// precisionSync asks about the selected file while a view shows metadata,
// and keeps the answer for the file still asked about. Update calls it
// after every message.
func (m *Model) precisionSync(msg tea.Msg, cmd tea.Cmd) tea.Cmd {
	if a, ok := msg.(sourcePrecisionMsg); ok && a.path == m.precision.path {
		m.precision.value = a.value
	}
	if m.quitting || !m.showMetadata && !m.showInfo {
		return cmd
	}
	path, ok := precisionPath(m.selectedMetadataTrack())
	if !ok || path == m.precision.path {
		return cmd
	}
	m.precision = sourcePrecisionState{path: path}
	return tea.Batch(cmd, func() tea.Msg {
		p, _ := sourceprecision.File(path)
		return sourcePrecisionMsg{path, p.String()}
	})
}

// sourcePrecision is the precision track's file declared, "" when unknown
// or not yet answered.
func (m Model) sourcePrecision(track playlist.Track) string {
	if path, ok := precisionPath(track); ok && path == m.precision.path {
		return m.precision.value
	}
	return ""
}
