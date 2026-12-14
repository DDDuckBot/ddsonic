package player

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/applog"
)

// #139: the stderr cap keeps the head of FFmpeg's diagnostics and can cut
// an echoed address anywhere, user name and password included. What the
// cap cut is not a whole address the log can redact, so the cut line is
// dropped whole; the complete lines before it, first error first, stay.
// Synthetic credentials only.
func TestStderrCapCutInsideEchoedAddressLeavesNoCredentialInLog(t *testing.T) {
	const (
		first = "[http @ 0x55d1] HTTP error 404 Not Found\n"
		cause = "[in#0 @ 0x55d2] Error opening input: Server returned 404 Not Found\n"
		echo  = "Error opening input file http://synthuser:synthpass@127.0.0.1:8080/live/index.m3u8?sig=SYNTHSIG.\n"
	)
	for _, c := range []struct{ name, cutAfter string }{
		{"cut inside the user name", "http://synthu"},
		{"cut inside the password", "http://synthuser:synthpa"},
	} {
		for _, chunked := range []bool{false, true} {
			name := c.name
			if chunked {
				name += ", line by line"
			}
			t.Run(name, func(t *testing.T) {
				cut := strings.Index(echo, c.cutAfter) + len(c.cutAfter)
				head := first + cause
				pad := subprocessStderrLimit - len(head) - cut
				// Whole lines of filler, so the cap lands at cut in echo.
				filler := strings.Repeat(strings.Repeat("w", 63)+"\n", pad/64)
				if r := pad % 64; r > 0 {
					filler += strings.Repeat("w", r-1) + "\n"
				}
				lines := []string{first, cause, filler, echo, echo}
				b := &limitedBuffer{}
				if chunked {
					for _, l := range lines {
						_, _ = b.Write([]byte(l))
					}
				} else {
					_, _ = b.Write([]byte(strings.Join(lines, "")))
				}
				// The fixture: without the drop, the cap would keep the cut prefix.
				if kept := strings.Join(lines, "")[:subprocessStderrLimit]; !strings.HasSuffix(kept, c.cutAfter) {
					t.Fatalf("fixture cap lands at %q", kept[len(kept)-20:])
				}
				err := &FFmpegError{Err: errors.New("exit status 1"), Stderr: strings.TrimSpace(b.String())}

				path := filepath.Join(t.TempDir(), "ddsonic.log")
				closeLog, ierr := applog.Init(path, applog.LevelInfo)
				if ierr != nil {
					t.Fatal(ierr)
				}
				applog.Error("%s: %v", "Couldn't open Synth FM: check the connection or address", err)
				if cerr := closeLog(); cerr != nil {
					t.Fatal(cerr)
				}
				data, rerr := os.ReadFile(path)
				if rerr != nil {
					t.Fatal(rerr)
				}
				log := string(data)
				for _, secret := range []string{"synthu", "synthpa", "SYNTHSIG"} {
					if strings.Contains(log, secret) {
						t.Errorf("log keeps %q: …%s", secret, log[max(0, len(log)-200):])
					}
				}
				for _, kept := range []string{"ffmpeg decode: exit status 1", "HTTP error 404 Not Found", "Server returned 404 Not Found", "[stderr truncated]"} {
					if !strings.Contains(log, kept) {
						t.Errorf("log lost %q", kept)
					}
				}
				if got := len(b.String()); got > subprocessStderrLimit+len("\n[stderr truncated]") {
					t.Errorf("captured stderr is %d bytes, want bounded", got)
				}
				st, serr := os.Stat(path)
				if serr != nil || st.Mode().Perm() != 0o600 {
					t.Errorf("log mode = %v, %v; want 0600", st.Mode().Perm(), serr)
				}
			})
		}
	}
}

// The cap drops only the line it cut: a line the cap ends on exactly is
// whole and stays, and nothing written after the cap is kept.
func TestLimitedBufferKeepsWholeLinesUpToTheCap(t *testing.T) {
	line := strings.Repeat("e", 1023) + "\n"
	b := &limitedBuffer{}
	_, _ = b.Write([]byte(strings.Repeat(line, subprocessStderrLimit/len(line))))
	_, _ = b.Write([]byte("late error\n"))
	got := b.String()
	want := strings.Repeat(line, subprocessStderrLimit/len(line)-1) + strings.TrimSuffix(line, "\n") + "\n[stderr truncated]"
	if got != want {
		t.Errorf("String() ends %q, want %q", got[max(0, len(got)-40):], want[len(want)-40:])
	}

	b = &limitedBuffer{}
	_, _ = b.Write([]byte(strings.Repeat("x", subprocessStderrLimit+10)))
	if got := b.String(); got != "[stderr truncated]" {
		t.Errorf("a single cut line: String() = %q, want only the marker", got[:min(len(got), 40)])
	}
}
