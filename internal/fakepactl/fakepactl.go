// Package fakepactl is a test fixture: a fake pactl process placed alone on
// PATH, so audio-device code runs its real command path without a sound
// server and without touching any audio or system configuration.
package fakepactl

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/internal/appmeta"
)

// Sinks is a two-sink listing: "speakers" and "headphones".
const Sinks = "Sink #50\n\tName: speakers\n\tDescription: Speakers\n\nSink #51\n\tName: headphones\n\tDescription: Headphones\n"

// Fake records the pactl invocations of one test.
type Fake struct {
	t   testing.TB
	log string
}

// Install makes PATH hold only a fake pactl for the rest of the test. It
// prints sinkInputs for `list sink-inputs` and sinks for `list sinks`,
// accepts move-sink-input, and fails every other subcommand, including
// set-default-sink, after recording it. It uses only shell builtins.
func Install(t testing.TB, sinkInputs, sinks string) *Fake {
	t.Helper()
	dir := t.TempDir()
	f := &Fake{t: t, log: filepath.Join(dir, "calls")}
	for name, body := range map[string]string{"sink-inputs": sinkInputs, "sinks": sinks} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	script := fmt.Sprintf(`#!/bin/sh
echo "$*" >> %q
case "$*" in
"list sink-inputs") while IFS= read -r l; do printf '%%s\n' "$l"; done < %q ;;
"list sinks") while IFS= read -r l; do printf '%%s\n' "$l"; done < %q ;;
"get-default-sink") echo speakers ;;
"move-sink-input "*) exit 0 ;;
*) echo "fake pactl refuses: $*" >&2; exit 3 ;;
esac
`, f.log, filepath.Join(dir, "sink-inputs"), filepath.Join(dir, "sinks"))
	if err := os.WriteFile(filepath.Join(dir, "pactl"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	return f
}

// Calls returns each recorded invocation's arguments, oldest first.
func (f *Fake) Calls() []string {
	f.t.Helper()
	data, err := os.ReadFile(f.log)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		f.t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(data)), "\n")
}

// Moves returns the recorded move-sink-input invocations.
func (f *Fake) Moves() []string {
	f.t.Helper()
	var out []string
	for _, c := range f.Calls() {
		if strings.HasPrefix(c, "move-sink-input") {
			out = append(out, c)
		}
	}
	return out
}

// SystemChanges returns recorded invocations that would change the audio
// server's configuration rather than this player's own stream.
func (f *Fake) SystemChanges() []string {
	f.t.Helper()
	var out []string
	for _, c := range f.Calls() {
		if strings.HasPrefix(c, "set-") || strings.HasPrefix(c, "load-module") || strings.HasPrefix(c, "unload-module") {
			out = append(out, c)
		}
	}
	return out
}

// SinkInput formats one `pactl list sink-inputs` entry with the given
// property key/value pairs.
func SinkInput(idx int, props ...string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Sink Input #%d\n\tDriver: PipeWire\n\tProperties:\n", idx)
	for i := 0; i+1 < len(props); i += 2 {
		fmt.Fprintf(&b, "\t\t%s = \"%s\"\n", props[i], props[i+1])
	}
	return b.String()
}

// OtherApp is a stream of another application.
func OtherApp(idx int) string {
	return SinkInput(idx, "application.name", "Firefox", "application.process.id", "1", "application.process.binary", "firefox")
}

// OwnStream is a stream of the calling test process, named as the player's.
func OwnStream(idx int) string {
	client := appmeta.ClientName()
	return SinkInput(idx, "application.name", "ALSA plug-in ["+client+"]",
		"application.process.id", fmt.Sprint(os.Getpid()), "application.process.binary", client)
}
