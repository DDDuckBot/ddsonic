package main

// ddsonic: quitting does not save the theme. A theme is saved when it is
// chosen (the picker, or the theme operation over IPC); what the player
// quits with may be a startup override, an expanded $NAME, a preview, or
// Default standing in for a configured theme that could not be found, and
// none of those may replace what config.toml holds. Quitting still keeps the
// resume point.

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/bjarneo/cliamp/internal/resume"
	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/theme"
)

// quitModel is the state the player quits with.
type quitModel struct{ theme string }

func (q quitModel) ThemeName() string { return q.theme }
func (q quitModel) ResumeState() (string, int, string) {
	return "/music/a.flac", 42, ""
}
func (q quitModel) ResumeContext() ([]playlist.Track, int) { return nil, 0 }

func quitConfig(t *testing.T, body string) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	dir := filepath.Join(t.TempDir(), "config")
	t.Setenv("DDSONIC_CONFIG_DIR", dir)
	path := filepath.Join(dir, "config.toml")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestQuitLeavesConfiguredThemeAlone(t *testing.T) {
	t.Setenv("DESKTOP_THEME_SYNTHETIC", "tokyo-night")
	for _, tc := range []struct {
		name    string
		initial string
		quitted string // what ThemeName() reports at quit
	}{
		// A custom theme whose file is gone: startup fell back to Default.
		{"unavailable configured name", "# mine\ntheme = \"My Custom\" # pick\n\n[spotify]\nbitrate = 320\n", theme.DefaultName},
		// --start-theme nord over a configured Dracula.
		{"startup override", "theme = \"dracula\"\n", "Nord"},
		// theme = "$NAME" expanded at load.
		{"environment reference", "theme = \"$DESKTOP_THEME_SYNTHETIC\"\n", "tokyo-night"},
		// No theme line; the player quit on a theme being previewed.
		{"no theme configured", "volume = -3\n", "Dracula"},
		// The current value: nothing to write either.
		{"current value", "theme = \"nord\"\n", "Nord"},
		// theme held as a table: previously a refused save, now untouched.
		{"theme as a table", "volume = -3\n\n[theme]\nvariant = \"custom\"\n", theme.DefaultName},
		{"theme as an inline table", "theme = { variant = \"custom\" } # mine\n", theme.DefaultName},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := quitConfig(t, tc.initial)
			saveOnQuit(quitModel{theme: tc.quitted}, "")
			if got, _ := os.ReadFile(path); string(got) != tc.initial {
				t.Errorf("config changed:\n%s\nwant:\n%s", got, tc.initial)
			}
			if st := resume.Load(); st.Path != "/music/a.flac" || st.PositionSec != 42 {
				t.Errorf("resume = %+v; want the resume point saved", st)
			}
		})
	}
}
