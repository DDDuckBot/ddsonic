package model

import (
	"strings"
	"testing"
)

func TestKeymapStartsWithCurrentScreenCommands(t *testing.T) {
	m := Model{fileBrowser: fileBrowserState{visible: true}}
	entries := m.buildKeymapEntries()
	if len(entries) < 2 || !entries[0].divider || entries[0].action != "— current: Files —" {
		t.Fatalf("keymap starts with %+v, want current Files section", entries)
	}
	if !strings.Contains(entries[1].action, "Back") && !strings.Contains(entries[1].action, "Help") {
		t.Fatalf("first current-screen keymap entry = %+v, want browser command", entries[1])
	}
}
