package main

// ddsonic: quitting saves the theme as a top-level setting. When config.toml
// holds theme as a table, the save is refused: the refusal is reported, the
// file keeps every byte, and the rest of quitting (the resume point) goes on.

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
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

func TestQuitReportsRefusedThemeSave(t *testing.T) {
	for _, initial := range []string{
		"volume = -3\n\n[theme]\nvariant = \"custom\"\n",
		"theme = { variant = \"custom\" } # mine\n",
	} {
		path := quitConfig(t, initial)
		var stderr bytes.Buffer
		saveOnQuit(quitModel{theme: theme.DefaultName}, "", &stderr)
		if out := stderr.String(); !strings.Contains(out, "theme") || !strings.Contains(out, "unchanged") {
			t.Errorf("%q: stderr = %q; want the refusal reported", initial, out)
		}
		if got, _ := os.ReadFile(path); string(got) != initial {
			t.Errorf("config changed:\n%s", got)
		}
		if st := resume.Load(); st.Path != "/music/a.flac" || st.PositionSec != 42 {
			t.Errorf("resume = %+v; want the resume point saved", st)
		}
	}
}

func TestQuitSavesThemeQuietly(t *testing.T) {
	path := quitConfig(t, "# mine\ntheme = \"nord\" # pick\n\n[spotify]\nbitrate = 320\n")
	var stderr bytes.Buffer
	saveOnQuit(quitModel{theme: theme.DefaultName}, "", &stderr)
	if stderr.Len() != 0 {
		t.Errorf("stderr = %q", stderr.String())
	}
	if got, _ := os.ReadFile(path); string(got) != "# mine\ntheme = \"\" # pick\n\n[spotify]\nbitrate = 320\n" {
		t.Errorf("config =\n%s", got)
	}
}
