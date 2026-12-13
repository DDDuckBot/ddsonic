package main

// ddsonic (#56): the headless daemon is not part of ddsonic. --daemon and
// -d are refused as flags the player does not define, exit 1, before any
// config, socket or log is made. Its retired source stays in Git history
// (docs/ddsonic/upstream.md).

import (
	"os"
	"strings"
	"testing"
)

func TestBinaryRefusesDaemonFlags(t *testing.T) {
	bin := builtDdsonic(t)
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"--daemon"}, "flag provided but not defined: -daemon"},
		{[]string{"-d"}, "flag provided but not defined: -d"},
		{[]string{"--daemon=true"}, "flag provided but not defined: -daemon"},
		{[]string{"-d", "x.mp3"}, "flag provided but not defined: -d"},
	} {
		t.Run(strings.Join(tt.args, " "), func(t *testing.T) {
			dir := shortConfigDir(t)
			_, stderr, exit := runDdsonic(t, bin, dir, tt.args...)
			if exit != 1 {
				t.Errorf("exit = %d, want 1", exit)
			}
			if !strings.Contains(stderr, tt.want) {
				t.Errorf("stderr = %q, want %q", stderr, tt.want)
			}
			entries, err := os.ReadDir(dir)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 0 {
				t.Errorf("the refused start left %v in the config directory", entries)
			}
		})
	}
}
