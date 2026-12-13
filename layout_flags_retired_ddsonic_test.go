package main

// ddsonic (#302): --expanded and --simplified went with the retired layout
// keys. Like --daemon and -d (#56), they are refused as flags the player does
// not define, exit 1, before any config, socket or log is made, and neither
// ddsonicApp nor buildApp defines them.

import (
	"os"
	"slices"
	"strings"
	"testing"
)

func TestBinaryRefusesLayoutFlags(t *testing.T) {
	bin := builtDdsonic(t)
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"--expanded"}, "flag provided but not defined: -expanded"},
		{[]string{"--no-expanded"}, "flag provided but not defined: -no-expanded"},
		{[]string{"--simplified"}, "flag provided but not defined: -simplified"},
		{[]string{"--no-simplified"}, "flag provided but not defined: -no-simplified"},
		{[]string{"--simplified=true", "x.mp3"}, "flag provided but not defined: -simplified"},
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

func TestDdsonicDefinesNoLayoutFlags(t *testing.T) {
	for name, flags := range map[string][]string{
		"ddsonic":           cliFlagNames(ddsonicApp().Flags),
		"upstream buildApp": cliFlagNames(buildApp().Flags),
	} {
		for _, retired := range []string{"expanded", "no-expanded", "simplified", "no-simplified"} {
			if slices.Contains(flags, retired) {
				t.Errorf("%s defines --%s", name, retired)
			}
		}
	}
}
