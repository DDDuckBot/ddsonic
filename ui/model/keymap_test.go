package model

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// TestReservedKeysCoversHandleKey is a drift guard: every `case "..."` clause in
// the main handleKey switch (keys.go) must be represented in commandRegistry.
func TestReservedKeysCoversHandleKey(t *testing.T) {
	path := filepath.Join("keys.go")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	// Find every `case "X", "Y", ...:` clause in keys.go. We intentionally
	// over-collect (subhandler switches too) and then filter to the main
	// handler's section between "func (m *Model) handleKey" and its close.
	src := string(data)
	// The main dispatch switch is anchored by its comment header; overlays
	// and subhandlers have their own switches with different anchors.
	start := strings.Index(src, "// Vim-style count prefix")
	if start < 0 {
		t.Fatal("could not locate main dispatch anchor in keys.go")
	}
	// Bound at the next top-level function declaration to avoid scanning
	// into helper functions below handleKey.
	body := src[start:]
	if end := strings.Index(body, "\nfunc "); end > 0 {
		body = body[:end]
	}

	caseRe := regexp.MustCompile(`case ("[^"]+"(?:, "[^"]+")*):`)
	tokenRe := regexp.MustCompile(`"([^"]+)"`)
	reserved := ReservedKeys()

	var missing []string
	for _, m := range caseRe.FindAllStringSubmatch(body, -1) {
		for _, tok := range tokenRe.FindAllStringSubmatch(m[1], -1) {
			key := tok[1]
			if !reserved[key] {
				missing = append(missing, key)
			}
		}
	}

	if len(missing) > 0 {
		t.Fatalf("handleKey has case clauses not covered by coreReservedKeys: %v\nAdd these to keymap.go so plugin binds can't shadow them.", missing)
	}
}

// The main keymap advertises e (Cycle EQ preset) exactly where pressing it
// cycles the preset: not in the simplified or the minimal layout.
func TestKeymapAdvertisesEQOnlyWhereItCycles(t *testing.T) {
	tests := []struct {
		name       string
		w, h       int
		simplified bool
		want       bool
	}{
		{"full", 120, 40, false, true},
		{"simplified", 120, 40, true, false},
		{"minimal", 40, 10, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := newLayoutTestModel(tt.w, tt.h)
			m.SetSimplified(tt.simplified)
			listed := false
			for _, e := range m.buildKeymapEntries() {
				if e.key == "e" && e.action == "Cycle EQ preset" {
					listed = true
				}
			}
			before := m.eqPresetIdx
			m.handleKey(tea.KeyPressMsg{Text: "e"})
			cycled := m.eqPresetIdx != before
			if listed != tt.want || cycled != tt.want {
				t.Errorf("e listed %v, cycles %v; want both %v", listed, cycled, tt.want)
			}
		})
	}
}
