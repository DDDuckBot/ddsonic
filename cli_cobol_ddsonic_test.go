package main

// ddsonic (#327): the hidden --cobol-generator option, run through the
// executable as a shell runs it, offline, with a config directory that does
// not exist and an empty HOME, so that any config, IPC or player start would
// leave a trace.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// wantCOBOL is the program the option prints, in the owner's final wording.
const wantCOBOL = `       IDENTIFICATION DIVISION.
       PROGRAM-ID. DUCKSONIC.
       PROCEDURE DIVISION.
           DISPLAY "Hi friends,"
           DISPLAY " "
           DISPLAY "Thank you so much for taking a look at ddsonic."
           DISPLAY "This is truly a passion project for me--"
           DISPLAY "I am building my dream music player,"
           DISPLAY "and I hope you will find it pretty awesome, too."
           DISPLAY " "
           DISPLAY "From one music nerd to another..."
           DISPLAY "Best wishes,"
           DISPLAY "DaphnisDuck"
           DISPLAY " "
           DISPLAY "P.S. I tried to build in a COBOL compiler"
           DISPLAY "but they just wouldn't let me!"
           DISPLAY "This is the compromise ;-)"
           STOP RUN.
`

func TestBinaryCOBOLGenerator(t *testing.T) {
	bin := builtDdsonic(t)
	home := t.TempDir()
	configDir := filepath.Join(t.TempDir(), "absent")

	run := func(args ...string) (string, string, int) {
		t.Helper()
		cmd := exec.Command(bin, args...)
		cmd.Env = []string{"HOME=" + home, "DDSONIC_CONFIG_DIR=" + configDir, "PATH=/nonexistent"}
		var out, errOut strings.Builder
		cmd.Stdout, cmd.Stderr = &out, &errOut
		err := cmd.Run()
		exit := 0
		if ee, ok := err.(*exec.ExitError); ok {
			exit = ee.ExitCode()
		} else if err != nil {
			t.Fatal(err)
		}
		return out.String(), errOut.String(), exit
	}

	t.Run("prints the program and exits 0 without touching anything", func(t *testing.T) {
		stdout, stderr, exit := run("--cobol-generator")
		if exit != 0 || stderr != "" {
			t.Fatalf("exit %d, stderr %q; want exit 0 and no stderr", exit, stderr)
		}
		if stdout != wantCOBOL {
			t.Errorf("stdout:\n%s\nwant:\n%s", stdout, wantCOBOL)
		}
		if _, err := os.Stat(configDir); !os.IsNotExist(err) {
			t.Errorf("the config directory was created (stat: %v)", err)
		}
		if entries, _ := os.ReadDir(home); len(entries) != 0 {
			t.Errorf("HOME gained %d entries", len(entries))
		}
	})

	t.Run("only as the sole argument", func(t *testing.T) {
		for _, args := range [][]string{
			{"--cobol-generator", "status"},
			{"status", "--cobol-generator"},
			{"--", "--cobol-generator"},
		} {
			stdout, _, exit := run(args...)
			if exit == 0 || strings.Contains(stdout, "DIVISION") {
				t.Errorf("%v: exit %d, stdout %q; want the ordinary refusal", args, exit, stdout)
			}
		}
	})

	t.Run("not in help or completion", func(t *testing.T) {
		for _, args := range [][]string{{"--help"}, {"--generate-shell-completion"}} {
			stdout, stderr, _ := run(args...)
			if strings.Contains(strings.ToLower(stdout+stderr), "cobol") {
				t.Errorf("%v mentions the option:\n%s%s", args, stdout, stderr)
			}
		}
	})
}

// The program is fixed-form COBOL: indicator area blank, divisions and
// paragraph headers from column 8 (area A), statements from column 12
// (area B), and nothing past column 72. Checked here because no COBOL
// compiler is a project dependency.
func TestCOBOLSourceIsFixedForm(t *testing.T) {
	lines := strings.Split(strings.TrimSuffix(cobolSource, "\n"), "\n")
	for i, line := range lines {
		if len(line) > 72 {
			t.Errorf("line %d is %d columns, past 72: %q", i+1, len(line), line)
		}
		areaA := strings.HasPrefix(line, strings.Repeat(" ", 7)) && line[7] != ' '
		areaB := strings.HasPrefix(line, strings.Repeat(" ", 11)) && line[11] != ' '
		if !areaA && !areaB {
			t.Errorf("line %d starts in neither area A nor B: %q", i+1, line)
		}
		if strings.Count(line, `"`)%2 != 0 {
			t.Errorf("line %d has an unclosed literal: %q", i+1, line)
		}
	}
	if !strings.HasSuffix(cobolSource, "STOP RUN.\n") {
		t.Error("the program does not end with STOP RUN.")
	}
}
