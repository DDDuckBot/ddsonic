package model

// ddsonic (Omakase V owner assembly): a seam between two independently
// reviewed changes that both retired a main-screen provider key: keyboard
// consistency (§7: J jumps to a time, u undoes in the Queue; Ctrl+J and
// Ctrl+Z retired) and mute (§12: M mutes).

import (
	"slices"
	"testing"
)

func TestAssembledKeysAreBoundOnce(t *testing.T) {
	bound := map[commandMode]map[string][]string{}
	for _, spec := range commandRegistry {
		if bound[spec.Mode] == nil {
			bound[spec.Mode] = map[string][]string{}
		}
		for _, k := range spec.Keys {
			bound[spec.Mode][k] = append(bound[spec.Mode][k], spec.Label)
		}
	}
	for _, c := range []struct {
		mode  commandMode
		key   string
		label string
	}{
		{commandModeMain, "M", "Mute"},
		{commandModeMain, "J", "Jump to time"},
		{commandModeQueue, "u", "Undo latest queue change"},
	} {
		if got := bound[c.mode][c.key]; !slices.Equal(got, []string{c.label}) {
			t.Errorf("%q in mode %v is bound to %q, want only %q", c.key, c.mode, got, c.label)
		}
	}
	for mode, keys := range bound {
		for _, k := range []string{"ctrl+j", "ctrl+z"} {
			if got := keys[k]; len(got) > 0 {
				t.Errorf("retired %q is still bound in mode %v to %q", k, mode, got)
			}
		}
	}
}
