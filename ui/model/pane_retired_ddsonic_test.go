package model

// ddsonic (#302): the inherited provider pane, its focus, its source pill and
// its provider switching are retired. The Library owns the main screen on
// every interactive start; these pin what it does with the keys the pane used.

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/playlist"
)

// paneRetiredModel is built the way main builds the interactive model: New
// with the start provider among the enabled ones, then the Library.
func paneRetiredModel(t *testing.T) Model {
	t.Helper()
	providers := []ProviderEntry{
		{Key: "radio", Name: "Radio", Provider: commandsTestProvider{name: "Radio"}},
		{Key: "spotify", Name: "Spotify", Provider: commandsTestProvider{name: "Spotify"}},
		{Key: "local", Name: "Local", Provider: commandsTestProvider{name: "Local"}},
	}
	pl := playlist.New()
	pl.Add(tracksOf("I", "II", "III")...)
	m := New(&playbackFakeEngine{}, pl, providers, "spotify", nil, nil, nil)
	m.SetLibrary(testLibraryRoot())
	return m
}

// The pane's switch, browse, subscription and manager keys stay inert in the
// Library and in its queue: the provider, focus and screen are unchanged and
// nothing opens.
func TestRetiredPaneKeysStayInertInLibraryAndQueue(t *testing.T) {
	retired := []string{"B", "C", "Q", "T", "L", "R", "O", "N", "F", "ctrl+r"}
	for _, view := range []string{"library", "queue"} {
		for _, key := range retired {
			t.Run(view+"/"+key, func(t *testing.T) {
				m := paneRetiredModel(t)
				if view == "queue" {
					m = libPress(t, m, "tab")
				}
				wantScreen := m.activeScreen()
				wantProvider := m.provider.Name()
				msg := tea.KeyPressMsg{Text: key}
				if key == "ctrl+r" {
					msg = tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl}
				}
				updated, cmd := m.Update(msg)
				m = updated.(Model)
				if cmd != nil {
					t.Fatalf("%s returned a command", key)
				}
				if m.activeScreen() != wantScreen || m.focus != focusPlaylist || m.provider.Name() != wantProvider {
					t.Fatalf("%s moved the screen to %v, focus to %v or the provider to %v", key, m.activeScreen(), m.focus, m.provider.Name())
				}
				if m.plManager.visible || m.spotSearch.visible {
					t.Fatalf("%s opened an overlay", key)
				}
			})
		}
	}
}

// The Library and its queue keep their own Tab, Esc and b: Tab hands the
// screen to the queue and back, Esc and b return to the Library, and none of
// them reaches the retired provider focus.
func TestLibraryQueueReturnKeepsPlaylistFocus(t *testing.T) {
	for _, back := range []string{"tab", "esc", "b"} {
		t.Run(back, func(t *testing.T) {
			m := paneRetiredModel(t)
			m = libPress(t, m, "tab")
			if m.activeScreen() != screenMain || m.lib.visible {
				t.Fatalf("Tab did not show the queue: screen %v", m.activeScreen())
			}
			m = libPress(t, m, back)
			if m.activeScreen() != screenLibrary || m.focus != focusPlaylist {
				t.Fatalf("%s: screen %v focus %v, want the Library", back, m.activeScreen(), m.focus)
			}
		})
	}
}

// Without the Library, Esc on the playlist stays on the playlist: there is
// no provider pane to step back to.
func TestEscOnPlaylistNoLongerOpensProviderPane(t *testing.T) {
	m := newColumnTestModel(100, 30)
	for _, key := range []tea.KeyPressMsg{{Code: tea.KeyEscape}, {Code: tea.KeyBackspace}, {Text: "b"}} {
		m.focus = focusPlaylist
		m.handleKey(key)
		if m.focus != focusPlaylist {
			t.Fatalf("%s moved focus to %v", key.String(), m.focus)
		}
	}
}

// Help opened from a screen the Library reaches, such as Folders' file
// browser, lists no provider switch, provider pane or provider refresh.
func TestKeymapFromLibraryScreensOmitsRetiredPaneCommands(t *testing.T) {
	m := paneRetiredModel(t)
	m.openFileBrowser()
	if m.activeScreen() != screenFileBrowser {
		t.Fatalf("screen = %v, want the file browser", m.activeScreen())
	}
	for _, entry := range m.buildKeymapEntries() {
		if strings.HasPrefix(entry.action, "Open ") && strings.HasSuffix(entry.action, " provider") ||
			entry.action == "Back to provider" || entry.action == "Browse local playlists" || entry.action == "Refresh provider" {
			t.Errorf("keymap lists the retired %q (%s)", entry.action, entry.key)
		}
	}
}

// The source row keeps naming the source and is no longer a Tab stop.
func TestSourceRowIsNotAFocusStop(t *testing.T) {
	m := newColumnTestModel(100, 30)
	if !strings.Contains(m.renderSettingsPane(m.effectivePlaylistVisible()), "SRC") {
		t.Fatal("the settings pane lost its source row")
	}
	for _, area := range m.mainFocusAreas() {
		if area.label() == "Source" || area.label() == "Provider" {
			t.Fatalf("focus areas %v still include the source", m.mainFocusAreas())
		}
	}
}

// The provider pane's implicit catalog paging is gone, not just gated: a
// Radio start pages nothing from the directory even without the Library, and
// its list refresh still records the local rows.
func TestRadioListRefreshPagesNothingWithoutTheLibrary(t *testing.T) {
	rec := recordStartRequests(t)
	entry, _ := radioStartEntry(t)
	m := New(&playbackFakeEngine{}, playlist.New(), []ProviderEntry{entry}, entry.Key, nil, nil, nil)
	m, seen := runProviderWork(t, m, m.Init())
	if len(seen) == 0 {
		t.Fatal("start did not refresh the Radio rows")
	}
	if got := rec.matching("radio-browser"); len(got) != 0 {
		t.Fatalf("directory requests = %q, want none", got)
	}
	if got := listIDs(m.providerLists); strings.Join(got, " ") != "l:0" {
		t.Fatalf("Radio rows = %v, want l:0", got)
	}
}
