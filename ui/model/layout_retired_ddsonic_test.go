package model

// ddsonic (#302, owner comment 7676562171): the legacy layout keys are
// retired from config.toml. cliamp's Ctrl+B and Ctrl+I toggles still save
// hide_settings_pane and show_metadata, but the library, which the player
// always starts with, keeps those keys and Ctrl+X from them: on the supported
// screens nothing writes a retired key or changes the layout it chose.

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestLibraryKeepsRetiredLayoutTogglesInert(t *testing.T) {
	keys := []tea.KeyPressMsg{
		{Code: 'b', Mod: tea.ModCtrl},
		{Code: 'i', Mod: tea.ModCtrl},
		{Code: 'x', Mod: tea.ModCtrl},
	}
	for _, view := range []string{"library", "queue"} {
		t.Run(view, func(t *testing.T) {
			saver := &recordingConfigSaver{}
			var m Model
			if view == "queue" {
				m, _ = newQueueModel(t)
			} else {
				m = newLibraryModel(testLibraryRoot())
			}
			m.configSaver = saver
			hide, meta, tall := m.hideSettings, m.showMetadata, m.heightExpanded
			for _, key := range keys {
				updated, _ := m.Update(key)
				m = updated.(Model)
				if m.hideSettings != hide || m.showMetadata != meta || m.heightExpanded != tall {
					t.Errorf("%s changed the layout: settings hidden %v, metadata %v, expanded %v", key, m.hideSettings, m.showMetadata, m.heightExpanded)
				}
			}
			for _, key := range []string{"simplified", "expanded", "hide_settings_pane", "show_metadata", "padding_horizontal", "padding_vertical"} {
				if v, ok := saver.values[key]; ok {
					t.Errorf("saved the retired %s = %s", key, v)
				}
			}
		})
	}
}
