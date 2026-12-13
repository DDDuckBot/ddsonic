package model

// ddsonic: Track Info's source precision row (#330), observed in the rows
// Track Info and the metadata sidebar render.

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/bjarneo/cliamp/playlist"
)

// precisionWAV is a plain WAVE file: tag 1 integer PCM, 3 IEEE float.
func precisionWAV(tag uint16, rate uint32, bits uint16) []byte {
	const channels = 2
	align := uint16(channels * bits / 8)
	f := binary.LittleEndian.AppendUint16(nil, tag)
	f = binary.LittleEndian.AppendUint16(f, channels)
	f = binary.LittleEndian.AppendUint32(f, rate)
	f = binary.LittleEndian.AppendUint32(f, rate*uint32(align))
	f = binary.LittleEndian.AppendUint16(f, align)
	f = binary.LittleEndian.AppendUint16(f, bits)
	body := append([]byte("WAVEfmt "), binary.LittleEndian.AppendUint32(nil, uint32(len(f)))...)
	body = append(body, f...)
	body = append(body, "data\x10\x00\x00\x00"...)
	body = append(body, make([]byte, 16)...)
	return append(append([]byte("RIFF"), binary.LittleEndian.AppendUint32(nil, uint32(len(body)))...), body...)
}

// precisionFLAC is a FLAC stream head whose STREAMINFO declares rate and bits.
func precisionFLAC(rate, bits int) []byte {
	si := make([]byte, 34)
	binary.BigEndian.PutUint16(si[0:2], 4096)
	binary.BigEndian.PutUint16(si[2:4], 4096)
	si[10], si[11] = byte(rate>>12), byte(rate>>4)
	si[12] = byte(rate<<4) | 1<<1 | byte((bits-1)>>4)
	si[13] = byte((bits-1)&0x0f) << 4
	return append(append([]byte("fLaC\x80\x00\x00\x22"), si...), make([]byte, 16)...)
}

func precisionFile(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// precisionSettle delivers msg, then the messages of the commands that
// result, once: the probe's answer among them.
func precisionSettle(t *testing.T, m Model, msg tea.Msg) Model {
	t.Helper()
	next, cmd := m.Update(msg)
	m = next.(Model)
	for _, out := range msgsOf(cmd) {
		next, _ = m.Update(out)
		m = next.(Model)
	}
	return m
}

func infoRow(m Model, label string) (string, bool) {
	for _, line := range m.infoLines() {
		line = strings.TrimSpace(ansi.Strip(line))
		if v, ok := strings.CutPrefix(line, label+": "); ok {
			return v, true
		}
	}
	return "", false
}

func TestTrackInfoShowsDeclaredSourcePrecision(t *testing.T) {
	for _, tt := range []struct {
		name, file string
		data       []byte
		want       string // "" no row
	}{
		{"32-bit integer WAV 44.1 kHz", "a.wav", precisionWAV(1, 44100, 32), "32-bit integer"},
		{"16-bit integer WAV 48 kHz", "a.WAV", precisionWAV(1, 48000, 16), "16-bit integer"},
		{"32-bit float WAV 96 kHz", "a.wav", precisionWAV(3, 96000, 32), "32-bit float"},
		{"64-bit float WAV 192 kHz", "a.wave", precisionWAV(3, 192000, 64), "64-bit float"},
		{"32-bit FLAC 192 kHz", "a.flac", precisionFLAC(192000, 32), "32-bit integer"},
		{"24-bit FLAC 96 kHz", "a.flac", precisionFLAC(96000, 24), "24-bit integer"},
		{"16-bit FLAC 44.1 kHz", "a.flac", precisionFLAC(44100, 16), "16-bit integer"},
		{"malformed WAV", "a.wav", precisionWAV(1, 48000, 32)[:30], ""},
		{"compressed WAV", "a.wav", precisionWAV(2, 48000, 16), ""},
		{"FLAC header in an MP3 name", "a.mp3", precisionFLAC(48000, 24), ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := newColumnTestModel(120, 30)
			m.playlist.SetTrack(0, playlist.Track{Path: precisionFile(t, tt.file, tt.data), Title: "Song", DurationSecs: 60})
			m.plCursor = 0
			m.showInfo = true
			if _, ok := infoRow(m, "Source precision"); ok {
				t.Fatal("precision shown before any read")
			}
			m = precisionSettle(t, m, nil)
			got, ok := infoRow(m, "Source precision")
			if tt.want == "" {
				if ok {
					t.Fatalf("unknown source shows Source precision %q", got)
				}
				return
			}
			if got != tt.want {
				t.Fatalf("Source precision = %q (shown %v), want %q\n%s", got, ok, tt.want, ansi.Strip(strings.Join(m.infoLines(), "\n")))
			}
			lines := ansi.Strip(strings.Join(m.infoLines(), "\n"))
			if strings.Index(lines, "Length: 1:00") > strings.Index(lines, "Source precision") {
				t.Fatalf("row out of place:\n%s", lines)
			}
			m.showInfo = false // the sidebar shows beside the playlist
			m.SetShowMetadata(true)
			pane := ansi.Strip(strings.Join(m.renderMetadataPane(8), "\n"))
			// The sidebar truncates to its column; Track Info has it whole.
			var row string
			for line := range strings.SplitSeq(pane, "\n") {
				if v, ok := strings.CutPrefix(line, "Source precision "); ok {
					row = strings.TrimSuffix(v, "…")
				}
			}
			if len(row) < len("NN-bit ") || !strings.HasPrefix(tt.want, row) {
				t.Fatalf("sidebar lacks the row:\n%s", pane)
			}
		})
	}
}

// shownPrecision is the Source precision row's value, "" none.
func shownPrecision(m Model) string {
	v, _ := infoRow(m, "Source precision")
	return v
}

func TestSourcePrecisionFollowsTheSelection(t *testing.T) {
	m := newColumnTestModel(120, 30)
	a := precisionFile(t, "a.wav", precisionWAV(3, 48000, 32))
	b := precisionFile(t, "b.flac", precisionFLAC(44100, 16))
	m.playlist.SetTrack(0, playlist.Track{Path: a, Title: "A"})
	m.playlist.SetTrack(1, playlist.Track{Path: b, Title: "B"})
	m.plCursor = 0
	m.SetShowMetadata(true)

	next, askA := m.Update(nil)
	m = next.(Model)
	next, askB := m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m = next.(Model)
	answersA, answersB := msgsOf(askA), msgsOf(askB)
	deliver := func(msgs []tea.Msg) {
		for _, msg := range msgs {
			next, _ := m.Update(msg)
			m = next.(Model)
		}
	}

	deliver(answersA) // late: the selection has moved on
	if got := shownPrecision(m); got != "" {
		t.Fatalf("B shows A's late answer %q", got)
	}
	deliver(answersB)
	if got := shownPrecision(m); got != "16-bit integer" {
		t.Fatalf("B = %q, want 16-bit integer", got)
	}
	deliver(answersA)
	if got := shownPrecision(m); got != "16-bit integer" {
		t.Fatalf("a late answer replaced B's: %q", got)
	}

	// Selecting A again asks again, and sees the file as it is now.
	if err := os.WriteFile(a, precisionWAV(1, 48000, 24), 0o600); err != nil {
		t.Fatal(err)
	}
	m = precisionSettle(t, m, tea.KeyPressMsg{Code: tea.KeyUp})
	if got := shownPrecision(m); got != "24-bit integer" {
		t.Fatalf("reselected A = %q, want 24-bit integer", got)
	}
}

func TestSourcePrecisionOnlyForLocalFiles(t *testing.T) {
	local := precisionFLAC(96000, 24)
	for _, track := range []playlist.Track{
		{Path: "https://example.invalid/a.flac", Title: "Remote", Stream: true},
		{Path: "file:///music/a.flac", Title: "File URI"},
		{Path: "ssh://example.invalid/music/a.flac", Title: "SSH"},
		{Path: "navidrome:a.flac", Title: "Provider"},
	} {
		t.Run(track.Title, func(t *testing.T) {
			m := newColumnTestModel(120, 30)
			m.playlist.SetTrack(0, track)
			m.plCursor = 0
			m.showInfo = true
			m = precisionSettle(t, m, nil)
			if v, ok := infoRow(m, "Source precision"); ok {
				t.Fatalf("non-local track shows %q", v)
			}
		})
	}
	t.Run("hidden views ask nothing", func(t *testing.T) {
		m := newColumnTestModel(120, 30)
		path := precisionFile(t, "a.flac", local)
		m.playlist.SetTrack(0, playlist.Track{Path: path, Title: "Local"})
		m.plCursor = 0
		m = precisionSettle(t, m, nil)
		m.showInfo = true
		if v, ok := infoRow(m, "Source precision"); ok {
			t.Fatalf("answer kept from a hidden view: %q", v)
		}
		m = precisionSettle(t, m, nil)
		if v, _ := infoRow(m, "Source precision"); v != "24-bit integer" {
			t.Fatalf("opened Track Info = %q, want 24-bit integer", v)
		}
	})
}

// precisionDeliver hands each message to m.Update and returns the model.
func precisionDeliver(m Model, msgs []tea.Msg) Model {
	for _, msg := range msgs {
		next, _ := m.Update(msg)
		m = next.(Model)
	}
	return m
}

// A file read, left and selected again asks again: after a rewrite it shows
// what it declares now, and the read made before the rewrite, arriving late
// for the same path, never replaces the newer answer.
func TestSourcePrecisionReasksAfterLeavingTheFile(t *testing.T) {
	const was, now = "32-bit float", "16-bit integer"
	keyI := tea.KeyPressMsg{Code: 'i', Text: "i"}
	for _, tt := range []struct {
		name       string
		sidebar    bool    // the Metadata sidebar, else Track Info
		away, back tea.Msg // leave the file, then return to it
	}{
		{"through a file it does not read", true, tea.KeyPressMsg{Code: tea.KeyDown}, tea.KeyPressMsg{Code: tea.KeyUp}},
		{"by closing and reopening Track Info", false, keyI, keyI},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := newColumnTestModel(120, 30)
			a := precisionFile(t, "a.wav", precisionWAV(3, 48000, 32))
			m.playlist.SetTrack(0, playlist.Track{Path: a, Title: "A"})
			m.playlist.SetTrack(1, playlist.Track{Path: precisionFile(t, "b.mp3", nil), Title: "B"})
			m.plCursor = 0
			if tt.sidebar {
				m.SetShowMetadata(true)
			} else {
				m.showInfo = true
			}
			m = precisionSettle(t, m, nil)
			if got := shownPrecision(m); got != was {
				t.Fatalf("A = %q, want %q", got, was)
			}

			// Leave and return, holding back the read this return makes
			// (of the file as it was).
			m = precisionSettle(t, m, tt.away)
			next, ask := m.Update(tt.back)
			m = next.(Model)
			older := msgsOf(ask)
			if m.plCursor != 0 || m.showInfo == tt.sidebar {
				t.Fatalf("did not return to A in the view (cursor %d, Track Info %v)", m.plCursor, m.showInfo)
			}

			if err := os.WriteFile(a, precisionWAV(1, 48000, 16), 0o600); err != nil {
				t.Fatal(err)
			}
			m = precisionSettle(t, m, tt.away)
			m = precisionSettle(t, m, tt.back)
			if got := shownPrecision(m); got != now {
				t.Fatalf("A rewritten = %q, want %q", got, now)
			}
			m = precisionDeliver(m, older)
			if got := shownPrecision(m); got != now {
				t.Fatalf("an older read of A replaced the newer: %q", got)
			}
		})
	}
}

// An older read of the same file, arriving before the newer read answers,
// does not show as the newer selection's answer.
func TestSourcePrecisionRefusesAnOlderReadOfTheSameFile(t *testing.T) {
	m := newColumnTestModel(120, 30)
	a := precisionFile(t, "a.flac", precisionFLAC(96000, 24))
	m.playlist.SetTrack(0, playlist.Track{Path: a, Title: "A"})
	m.playlist.SetTrack(1, playlist.Track{Path: "https://example.invalid/b", Title: "B", Stream: true})
	m.plCursor = 0
	m.SetShowMetadata(true)

	next, askOld := m.Update(nil)
	m = next.(Model)
	older := msgsOf(askOld) // A read as 24-bit
	if err := os.WriteFile(a, precisionFLAC(96000, 32), 0o600); err != nil {
		t.Fatal(err)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m = next.(Model)
	next, askNew := m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	m = next.(Model)

	m = precisionDeliver(m, older)
	if got := shownPrecision(m); got != "" {
		t.Fatalf("the newer selection shows an older read: %q", got)
	}
	m = precisionDeliver(m, msgsOf(askNew))
	if got := shownPrecision(m); got != "32-bit integer" {
		t.Fatalf("A = %q, want 32-bit integer", got)
	}
}
