//go:build !windows

package cmd

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/config"
	"github.com/bjarneo/cliamp/internal/fileutil"
	"github.com/bjarneo/cliamp/internal/fileutil/fileutiltest"
)

// setupSave is the save of ddsonic's setup entry key, as the wizard calls
// it once the entry's values are checked.
func setupSave(t *testing.T, key string, values map[string]string) func() error {
	t.Helper()
	provs := ddsonicSetupProviders()
	idx := slices.IndexFunc(provs, func(p providerSpec) bool { return p.key == key })
	if idx < 0 {
		t.Fatalf("no %q in setup", key)
	}
	save := provs[idx].save
	return func() error {
		_, err := save(values)
		return err
	}
}

// TestSetupAndPlayerSavesKeepEveryUpdate: `ddsonic setup` and a running
// player that write config.toml at the same time each keep the other's
// change, and the rest of the file stays.
func TestSetupAndPlayerSavesKeepEveryUpdate(t *testing.T) {
	original := "# mine\nvolume = -10\n\n[spotify] # mine\nrefresh = \"3h\" # kept\nbitrate = 160\n"
	music := t.TempDir()
	tests := []struct {
		name   string
		paused func(t *testing.T) func() error
		other  func(t *testing.T) func() error
		want   []string
	}{
		{
			"the player saves during Spotify's setup",
			func(t *testing.T) func() error {
				return setupSave(t, "spotify", map[string]string{keySpotifyMode: "default", "bitrate": "96"})
			},
			func(*testing.T) func() error { return func() error { return config.Save("theme", `"nord"`) } },
			[]string{"bitrate   = 96", `theme = "nord"`},
		},
		{
			"Local's setup saves during the player's save",
			func(*testing.T) func() error { return func() error { return config.Save("theme", `"nord"`) } },
			func(t *testing.T) func() error {
				return setupSave(t, "local", map[string]string{"initial_directory": music})
			},
			[]string{"initial_directory = " + config.QuoteString(music), `theme = "nord"`},
		},
		{
			"Local's setup saves during Spotify's setup",
			func(t *testing.T) func() error {
				return setupSave(t, "spotify", map[string]string{keySpotifyMode: "default", "bitrate": "96"})
			},
			func(t *testing.T) func() error {
				return setupSave(t, "local", map[string]string{"initial_directory": music})
			},
			[]string{"bitrate   = 96", "initial_directory = " + config.QuoteString(music)},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := setupHome(t, original)
			// Built before config.toml becomes a FIFO: Local's entry reads
			// the config to show the current folder.
			paused, other := tt.paused(t), tt.other(t)
			pausedErr, otherErr := fileutiltest.WriteDuringRead(t, path, original, paused, other)
			if pausedErr != nil || otherErr != nil {
				t.Fatalf("errors: paused %v, other %v", pausedErr, otherErr)
			}
			got := readConfig(t, path)
			for _, want := range append(tt.want, "# mine\nvolume = -10", "[spotify] # mine\nrefresh = \"3h\" # kept") {
				if !strings.Contains(got, want) {
					t.Errorf("config.toml lost %q:\n%s", want, got)
				}
			}
			if slices.Contains(tt.want, "bitrate   = 96") && strings.Contains(got, "bitrate = 160") {
				t.Errorf("Spotify's old bitrate is still there:\n%s", got)
			}
			if _, err := config.Load(); err != nil {
				t.Errorf("Load: %v", err)
			}
		})
	}
}

// TestDdsonicSetupWithoutTheLockChangesNothing: when config.toml's lock
// can't be taken, the wizard shows the error and the file is left as it
// was.
func TestDdsonicSetupWithoutTheLockChangesNothing(t *testing.T) {
	original := "# mine\nvolume = -10\n\n[spotify]\nbitrate = 160\n"
	path := setupHome(t, original)
	if err := os.Mkdir(path+".lock", 0o700); err != nil { // can't be opened as a file
		t.Fatal(err)
	}
	for _, key := range []string{"spotify", "local"} {
		m := fillSetup(t, key, "default", map[string]string{"initial_directory": t.TempDir(), "bitrate": "96"})
		if m.saveFailed == nil || !strings.Contains(m.saveFailed.Error(), "lock config") || m.stage != stageResult {
			t.Errorf("%s: saveFailed = %v, stage %v; want the lock error shown", key, m.saveFailed, m.stage)
		}
	}
	if got := readConfig(t, path); got != original {
		t.Errorf("config.toml =\n%s", got)
	}
}

// TestDdsonicSetupLocksOnlyItsSave: the lock is held for the save alone.
// Opening the wizard and checking the folder don't wait for a player that
// is saving, and leaving with Ctrl+C creates nothing.
func TestDdsonicSetupLocksOnlyItsSave(t *testing.T) {
	path := setupHome(t, "volume = -10\n")
	unlock, err := fileutil.LockFile(path + ".lock")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = unlock() }()
	music := t.TempDir()
	done := make(chan error, 1)
	go func() {
		m := newDdsonicSetupModel()
		idx := slices.IndexFunc(m.provs, func(p providerSpec) bool { return p.key == "local" })
		done <- runValidateCmd(m.provs[idx], map[string]string{"initial_directory": music})().(validateDoneMsg).err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("folder check: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the wizard waited for the config lock before saving")
	}
	_ = unlock()

	path = setupHome(t, "")
	m := newDdsonicSetupModel()
	m.handleKey(keyPress(tea.KeyEnter, ""))
	m.handleKey(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	entries, err := os.ReadDir(filepath.Dir(path))
	if err == nil && len(entries) > 0 {
		t.Errorf("Ctrl+C left %v", entries)
	}
}
