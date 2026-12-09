package main

// ddsonic (Homeward §12, #318): the theme reset the owner can reach without
// editing config.toml. Default - Terminal colors is the ANSI palette, so the
// colors follow the terminal's own theme. Choosing it through the CLI, the t
// picker or Settings → Appearance → Theme writes theme = "" through the
// same config writer. theme list names it first, as the picker and
// Settings already do.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/config"
	"github.com/bjarneo/cliamp/theme"
)

// theme list names Default first, without a running player, then every
// theme on disk.
func TestBinaryThemeListNamesDefaultFirst(t *testing.T) {
	bin := builtDdsonic(t)
	dir := t.TempDir()
	stdout, stderr, exit := runDdsonic(t, bin, dir, "theme", "list")
	if exit != 0 || stderr != "" {
		t.Fatalf("theme list = exit %d, stderr %q", exit, stderr)
	}
	lines := strings.Split(strings.TrimSuffix(stdout, "\n"), "\n")
	if len(lines) != len(theme.LoadAll())+1 {
		t.Errorf("theme list printed %d lines, want Default and %d themes:\n%s", len(lines), len(theme.LoadAll()), stdout)
	}
	if lines[0] != "  "+theme.DefaultName {
		t.Errorf("theme list starts %q, want %q", lines[0], "  "+theme.DefaultName)
	}
	if n := strings.Count(stdout, theme.DefaultName); n != 1 {
		t.Errorf("theme list names Default %d times, want once:\n%s", n, stdout)
	}
}

// theme default replaces a saved theme, or a theme = "$NAME" line, with
// theme = "" in config.toml, keeps the other settings, and shows the
// terminal colors at once; the next start loads Default.
func TestBinaryThemeDefaultResetsConfigToTerminalColors(t *testing.T) {
	bin := builtDdsonic(t)
	for _, saved := range []string{`"nord"`, `"$DDSONIC_SYNTHETIC_THEME"`} {
		t.Run(saved, func(t *testing.T) {
			p := startThemePlayerSaving(t, &themePlayer{}, config.SaveFunc{})
			path := filepath.Join(p.dir, "config.toml")
			before := "volume = -6\ntheme = " + saved + "\nvisualizer = \"Bars\"\n"
			if err := os.WriteFile(path, []byte(before), 0o600); err != nil {
				t.Fatal(err)
			}

			stdout, stderr, exit := runDdsonic(t, bin, p.dir, "theme", "default")
			if want := "Theme: " + theme.DefaultName + "\n"; exit != 0 || stdout != want || stderr != "" {
				t.Errorf("theme default = exit %d, stdout %q, stderr %q; want exit 0 and %q", exit, stdout, stderr, want)
			}
			if got := p.showing(); got != theme.DefaultName {
				t.Errorf("the player shows %q, want %q", got, theme.DefaultName)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if want := "volume = -6\ntheme = \"\"\nvisualizer = \"Bars\"\n"; string(data) != want {
				t.Errorf("config.toml =\n%s\nwant\n%s", data, want)
			}
			cfg, err := config.Load()
			if err != nil {
				t.Fatal(err)
			}
			if !theme.IsDefaultName(cfg.Theme) {
				t.Errorf("the next start loads theme %q, want Default", cfg.Theme)
			}
		})
	}
}
