package cmd

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/config"
)

// setupHome isolates config.toml in a temp dir, writing initial when it
// isn't empty, and returns the file's path.
func setupHome(t *testing.T, initial string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "config")
	t.Setenv("DDSONIC_CONFIG_DIR", dir)
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_MUSIC_DIR", "")
	path := filepath.Join(dir, "config.toml")
	if initial != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(initial), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

// fillSetup runs one entry of ddsonic's wizard as a user would: choose it,
// pick an option (when it has a picker), type the values, submit.
func fillSetup(t *testing.T, key, pick string, values map[string]string) *setupModel {
	t.Helper()
	m := newDdsonicSetupModel()
	idx := slices.IndexFunc(m.provs, func(p providerSpec) bool { return p.key == key })
	if idx < 0 {
		t.Fatalf("no %q in setup", key)
	}
	m.menuCursor = idx
	m.handleKey(keyPress(tea.KeyEnter, ""))
	if p := m.provs[idx].picker; p != nil {
		m.pickerCursor = slices.IndexFunc(p.options, func(o pickerOption) bool { return o.value == pick })
		if m.pickerCursor < 0 {
			t.Fatalf("no option %q", pick)
		}
		m.handleKey(keyPress(tea.KeyEnter, ""))
	}
	if m.stage == stageForm {
		for k, v := range values {
			m.values[k] = v
		}
		m.submitForm()
	}
	if m.stage == stageValidating { // the check runs as a command; deliver it
		m.Update(runValidateCmd(m.provs[m.pidx], m.values)())
	}
	return m
}

func readConfig(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestDdsonicSetupOffersOnlyDdsonicSources(t *testing.T) {
	setupHome(t, "")
	var keys []string
	for _, p := range newDdsonicSetupModel().provs {
		keys = append(keys, p.key)
	}
	if want := []string{"spotify", "local"}; !slices.Equal(keys, want) {
		t.Errorf("setup offers %v, want %v", keys, want)
	}
}

// Every entry saves its own way, under the config.toml lock: setup has no
// other writer (#302).
func TestDdsonicSetupEntriesSaveTheirOwnWay(t *testing.T) {
	setupHome(t, "")
	for _, p := range newDdsonicSetupModel().provs {
		if p.save == nil {
			t.Errorf("%s has no save of its own", p.key)
		}
	}
	m := newSetupModel() // upstream's list: its Spotify entry has none
	if _, err := m.persist(m.provs[0]); err == nil {
		t.Error("an entry without a save was written")
	}
}

func TestDdsonicSetupFresh(t *testing.T) {
	path := setupHome(t, "")
	m := fillSetup(t, "spotify", "default", nil)
	if m.saveFailed != nil || m.resultErr != nil {
		t.Fatalf("save failed: %v %v", m.saveFailed, m.resultErr)
	}
	if got := readConfig(t, path); got != "[spotify]\nbitrate   = 320\n" {
		t.Errorf("config =\n%s", got)
	}
	if runtime.GOOS != "windows" {
		if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
			t.Errorf("mode = %v, want 0600", info.Mode().Perm())
		}
	}
}

// TestDdsonicSetupRerunKeepsOtherKeys: an existing config and a rerun. The
// wizard's own keys change (client_id goes with the switch to the shared
// client); everything else stays where it was. A managed value over
// several lines goes whole; an unknown one stays whole (#75). [spotify]
// refresh is kept, and so is the retired [ddsonic] table, unread (#318).
func TestDdsonicSetupRerunKeepsOtherKeys(t *testing.T) {
	initial := `theme = "nord"

[spotify] # mine
# my app
client_id = """
abc"""
bitrate   = 160
extra = [
  "x", # note
]
device_name = "desk"
refresh = "3h"

[ddsonic]
spotify_refresh = "1h"
`
	path := setupHome(t, initial)
	fillSetup(t, "spotify", "default", map[string]string{"bitrate": "96"})
	want := `theme = "nord"

[spotify] # mine
# my app
extra = [
  "x", # note
]
device_name = "desk"
refresh = "3h"
bitrate   = 96

[ddsonic]
spotify_refresh = "1h"
`
	if got := readConfig(t, path); got != want {
		t.Errorf("config =\n%s\nwant\n%s", got, want)
	}

	// Again, the other way round: the custom client_id comes back.
	fillSetup(t, "spotify", "custom", map[string]string{"client_id": "xyz", "bitrate": "320"})
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Spotify.ClientID != "xyz" || cfg.Spotify.Bitrate != 320 || cfg.Ddsonic.SpotifyRefresh.String() != "3h0m0s" || cfg.Theme != "nord" {
		t.Errorf("after the rerun: spotify %+v, theme %q, refresh %v", cfg.Spotify, cfg.Theme, cfg.Ddsonic.SpotifyRefresh)
	}
}

// TestDdsonicSetupKeepsRetiredYouTubeSection: YouTube was retired, and the
// wizard leaves the sections it no longer manages, [ytmusic] and its aliases
// included, exactly as they were.
func TestDdsonicSetupKeepsRetiredYouTubeSection(t *testing.T) {
	const youtube = "[ytmusic]\nenabled = true\ncookies_from = \"firefox\"\n\n[yt]\nexpand_playlist = false\n"
	path := setupHome(t, youtube)
	if m := fillSetup(t, "spotify", "default", nil); m.saveFailed != nil || m.resultErr != nil {
		t.Fatalf("save failed: %v %v", m.saveFailed, m.resultErr)
	}
	if got := readConfig(t, path); !strings.HasPrefix(got, youtube) {
		t.Errorf("config =\n%s\nwant it to begin with the YouTube sections unchanged", got)
	}
}

func TestDdsonicSetupMissingCredentials(t *testing.T) {
	path := setupHome(t, "")
	m := fillSetup(t, "spotify", "custom", map[string]string{"bitrate": "320"})
	if m.resultErr == nil || !strings.Contains(m.resultErr.Error(), "Client ID is required") {
		t.Errorf("resultErr = %v", m.resultErr)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("config.toml written despite the missing client ID")
	}
}

func TestDdsonicSetupLocalOnly(t *testing.T) {
	path := setupHome(t, "[spotify]\nbitrate = 320\n")
	music := t.TempDir()
	m := fillSetup(t, "local", "", map[string]string{"initial_directory": music})
	if m.resultErr != nil || m.saveFailed != nil {
		t.Fatalf("save failed: %v %v", m.resultErr, m.saveFailed)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.InitialDirectory != music || !cfg.Spotify.IsSet() {
		t.Errorf("initial_directory %q (want %q), spotify kept %v\n%s", cfg.InitialDirectory, music, cfg.Spotify.IsSet(), readConfig(t, path))
	}
}

func TestDdsonicSetupLocalDefaultsToCurrentFolder(t *testing.T) {
	setupHome(t, "")
	home := os.Getenv("HOME")
	music := filepath.Join(home, "Music")
	if err := os.Mkdir(music, 0o700); err != nil {
		t.Fatal(err)
	}
	fillSetup(t, "local", "", nil)
	cfg, _ := config.Load()
	if cfg.InitialDirectory != music {
		t.Errorf("initial_directory = %q, want %q", cfg.InitialDirectory, music)
	}

	// ~ expands, and the result is absolute.
	fillSetup(t, "local", "", map[string]string{"initial_directory": "~/Music"})
	if cfg, _ = config.Load(); cfg.InitialDirectory != music {
		t.Errorf("~/Music saved as %q", cfg.InitialDirectory)
	}
}

func TestDdsonicSetupInvalidInput(t *testing.T) {
	file := filepath.Join(t.TempDir(), "song.mp3")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, key, pick string
		values          map[string]string
		want            string
	}{
		{"missing folder", "local", "", map[string]string{"initial_directory": "/no/such/folder"}, "does not exist"},
		{"a file, not a folder", "local", "", map[string]string{"initial_directory": file}, "is not a folder"},
		{"bitrate not a number", "spotify", "default", map[string]string{"bitrate": "loud"}, "bitrate must be a number"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := setupHome(t, "")
			m := fillSetup(t, tt.key, tt.pick, tt.values)
			if m.resultErr == nil || !strings.Contains(m.resultErr.Error(), tt.want) {
				t.Errorf("resultErr = %v, want %q", m.resultErr, tt.want)
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Error("config.toml written despite invalid input")
			}
		})
	}
}

// TestDdsonicSetupMalformedConfig: setup edits text, so lines config.Load
// can't make sense of survive untouched.
func TestDdsonicSetupMalformedConfig(t *testing.T) {
	initial := "volume = = 3\n[[[ broken\n\n[spotify]\nbitrate = \"oops\n"
	path := setupHome(t, initial)
	m := fillSetup(t, "spotify", "default", nil)
	if m.saveFailed != nil {
		t.Fatal(m.saveFailed)
	}
	got := readConfig(t, path)
	if !strings.HasPrefix(got, "volume = = 3\n[[[ broken\n\n[spotify]\n") || !strings.Contains(got, "bitrate   = 320") || strings.Contains(got, "oops") {
		t.Errorf("config =\n%s", got)
	}
}

// TestDdsonicSetupUnwritableConfig: the config folder can't be created (its
// parent is read-only). The wizard shows the error instead of quitting.
func TestDdsonicSetupUnwritableConfig(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a non-root Unix user")
	}
	setupHome(t, "")
	parent := t.TempDir()
	if err := os.Chmod(parent, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(parent, 0o700) })
	t.Setenv("DDSONIC_CONFIG_DIR", filepath.Join(parent, "config"))
	for _, key := range []string{"spotify", "local"} {
		m := fillSetup(t, key, "default", map[string]string{"initial_directory": t.TempDir()})
		if m.saveFailed == nil || m.stage != stageResult {
			t.Errorf("%s: saveFailed = %v, stage %v; want the error shown", key, m.saveFailed, m.stage)
		}
	}
}

func TestDdsonicSetupCtrlCWritesNothing(t *testing.T) {
	path := setupHome(t, "")
	m := newDdsonicSetupModel()
	m.handleKey(keyPress(tea.KeyEnter, "")) // Spotify
	m.handleKey(keyPress(tea.KeyEnter, "")) // own app
	m.values["client_id"] = "abc"
	_, cmd := m.handleKey(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if cmd == nil {
		t.Fatal("Ctrl+C returned no command")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Error("Ctrl+C didn't quit")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("config.toml written on Ctrl+C")
	}
}

func TestDdsonicSetupKeepsSymlinkedConfig(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks")
	}
	path := setupHome(t, "")
	real := filepath.Join(t.TempDir(), "dotfiles-config.toml")
	if err := os.WriteFile(real, []byte("theme = \"nord\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, path); err != nil {
		t.Fatal(err)
	}
	fillSetup(t, "spotify", "default", nil)
	if info, err := os.Lstat(path); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Error("config.toml is no longer a symlink")
	}
	if got := readConfig(t, real); !strings.Contains(got, "[spotify]") || !strings.Contains(got, `theme = "nord"`) {
		t.Errorf("link target =\n%s", got)
	}
}

func TestSetTopLevelKey(t *testing.T) {
	tests := []struct{ name, initial, want string }{
		{"empty file", "", "k = 1\n"},
		{"after top-level keys, before a section", "a = 1\n\n[yt]\nx = 2\n", "a = 1\nk = 1\n\n[yt]\nx = 2\n"},
		{"only sections", "[yt]\nx = 2\n", "k = 1\n\n[yt]\nx = 2\n"},
		{"replaced in place", "a = 1\nk = 9\n\n[s]\nk = 3\n", "a = 1\nk = 1\n\n[s]\nk = 3\n"},
		{"a section's key isn't top-level", "[s]\nk = 3\n", "k = 1\n\n[s]\nk = 3\n"},
		{"comments stay above", "# mine\n\n[s]\n", "# mine\nk = 1\n\n[s]\n"},
		// #75: statements, not lines.
		{"a value over several lines is replaced whole", "k = [\n  2, # two\n]\n[s]\n", "k = 1\n[s]\n"},
		{"a comment after the value stays", "k = 9 # mine\n", "k = 1 # mine\n"},
		{"a string over several lines is no header", "a = \"\"\"\n[x]\n\"\"\"\n[s]\n", "a = \"\"\"\n[x]\n\"\"\"\nk = 1\n\n[s]\n"},
		{"a header with a comment", "[s] # mine\nk = 3\n", "k = 1\n\n[s] # mine\nk = 3\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := setupHome(t, tt.initial)
			if err := setTopLevelKey("k", "1"); err != nil {
				t.Fatal(err)
			}
			if got := readConfig(t, path); got != tt.want {
				t.Errorf("got\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}

// TestDdsonicSetupLocalRoundTrips: the saved folder, a quoted TOML string,
// must read back unchanged.
func TestDdsonicSetupLocalRoundTrips(t *testing.T) {
	for _, name := range []string{`music\archive`, `a "quoted" name`, "with # hash", "space and ümlaut", `it's`} {
		t.Run(name, func(t *testing.T) {
			setupHome(t, "")
			dir := filepath.Join(t.TempDir(), name)
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			m := fillSetup(t, "local", "", map[string]string{"initial_directory": dir})
			if m.resultErr != nil || m.saveFailed != nil {
				t.Fatalf("save failed: %v %v", m.resultErr, m.saveFailed)
			}
			if cfg, _ := config.Load(); cfg.InitialDirectory != dir {
				t.Errorf("read back %q, want %q", cfg.InitialDirectory, dir)
			}
		})
	}
	for _, bad := range []string{"line\nbreak", `ends with "`, "ends with '", "music'/", `music"//`} {
		setupHome(t, "")
		dir := t.TempDir() + "/" + bad // not filepath.Join, which drops the trailing slash
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if m := fillSetup(t, "local", "", map[string]string{"initial_directory": dir}); m.resultErr == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

// TestDdsonicSetupChecksFolderInBackground: Enter doesn't touch the disk on
// the UI goroutine (a stalled mount would freeze the wizard, Ctrl+C too).
func TestDdsonicSetupChecksFolderInBackground(t *testing.T) {
	setupHome(t, "")
	m := newDdsonicSetupModel()
	m.menuCursor = slices.IndexFunc(m.provs, func(p providerSpec) bool { return p.key == "local" })
	m.handleKey(keyPress(tea.KeyEnter, ""))
	m.values["initial_directory"] = "/no/such/folder"
	_, cmd := m.submitForm()
	if m.stage != stageValidating || m.resultErr != nil || cmd == nil {
		t.Errorf("stage %v, resultErr %v: the folder was checked on the UI goroutine", m.stage, m.resultErr)
	}
}

// TestDdsonicSetupLocalFailureIsFinal: a failed folder check offers no "save
// anyway"; y writes nothing.
func TestDdsonicSetupLocalFailureIsFinal(t *testing.T) {
	file := filepath.Join(t.TempDir(), "song.mp3")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, input := range []string{file, "/no/such/folder"} {
		path := setupHome(t, "")
		m := fillSetup(t, "local", "", map[string]string{"initial_directory": input})
		if m.awaitingSave {
			t.Errorf("%s: offered to save anyway", input)
		}
		m.handleKey(keyPress('y', "y"))
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("%s: saved after a failed check", input)
		}
	}
}

// TestDdsonicSetupRefusesInlineTable: a provider's section written as a
// top-level inline table, under any name Load reads as it, is not saved
// into: the wizard shows how to move the entries and the file keeps every
// byte (#210). Another name's inline table is left alone.
func TestDdsonicSetupRefusesInlineTable(t *testing.T) {
	for _, tt := range []struct{ name, initial, key, pick, table string }{
		{"spotify", "theme = \"nord\"\nspotify = { bitrate = 160 } # mine\n", "spotify", "default", "spotify"},
		{"spotify in another case", "Spotify = { bitrate = 160 }\n", "spotify", "default", "Spotify"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := setupHome(t, tt.initial)
			m := fillSetup(t, tt.key, tt.pick, nil)
			line := strings.Count(tt.initial[:strings.Index(tt.initial, tt.table+" =")], "\n") + 1
			var refused *config.InlineTableError
			if m.stage != stageResult || !errors.As(m.saveFailed, &refused) ||
				refused.Path != path || refused.Line != line || refused.Key != tt.table ||
				!strings.Contains(m.saveFailed.Error(), fmt.Sprintf("[%s] section", tt.table)) {
				t.Errorf("stage %v, saveFailed = %v; want guidance to move entries into [%s]",
					m.stage, m.saveFailed, tt.table)
			}
			if got := readConfig(t, path); got != tt.initial {
				t.Errorf("config changed:\n%s", got)
			}
		})
	}
	t.Run("another name's inline table", func(t *testing.T) {
		path := setupHome(t, "radio = { country = \"US\" }\n")
		if m := fillSetup(t, "spotify", "default", nil); m.saveFailed != nil {
			t.Fatal(m.saveFailed)
		}
		if got := readConfig(t, path); got != "radio = { country = \"US\" }\n\n[spotify]\nbitrate   = 320\n" {
			t.Errorf("config =\n%s", got)
		}
	})
}

func TestDdsonicSetupRefusesInvalidSectionUpdate(t *testing.T) {
	const initial = "spotify.bitrate = 160 # home\n"
	path := setupHome(t, initial)
	m := fillSetup(t, "spotify", "default", nil)
	if m.stage != stageResult || m.saveFailed == nil || !strings.Contains(m.saveFailed.Error(), "unchanged") {
		t.Errorf("stage %v, saveFailed = %v; want a refused save", m.stage, m.saveFailed)
	}
	if got := readConfig(t, path); got != initial {
		t.Errorf("config changed:\n%s", got)
	}
}

// TestDdsonicSetupLocalRefusesTableShapedFolder: when config.toml holds
// initial_directory as a table, the Local save is refused and the wizard
// shows why; the file keeps every byte and still reads. A malformed file
// is still written, as before, so that setup can repair it.
func TestDdsonicSetupLocalRefusesTableShapedFolder(t *testing.T) {
	for _, initial := range []string{
		"theme = \"nord\"\n\n[initial_directory] # note\npath = \"/music\"\n",
		"initial_directory = { path = \"/music\" }\n",
	} {
		path := setupHome(t, initial)
		m := fillSetup(t, "local", "", map[string]string{"initial_directory": t.TempDir()})
		var refused *config.TableSettingError
		if m.stage != stageResult || !errors.As(m.saveFailed, &refused) || refused.Key != "initial_directory" {
			t.Errorf("%q: stage %v, saveFailed = %v; want a refusal naming initial_directory", initial, m.stage, m.saveFailed)
		}
		if !strings.Contains(m.View().Content, "unchanged") {
			t.Errorf("%q: the wizard does not show the refusal:\n%s", initial, m.View().Content)
		}
		if got := readConfig(t, path); got != initial {
			t.Errorf("config changed:\n%s", got)
		}
		if err := config.CheckSyntax(); err != nil {
			t.Errorf("CheckSyntax = %v", err)
		}
	}
	t.Run("a malformed file is still repaired", func(t *testing.T) {
		path := setupHome(t, "volume = \n")
		dir := t.TempDir()
		if m := fillSetup(t, "local", "", map[string]string{"initial_directory": dir}); m.saveFailed != nil {
			t.Fatal(m.saveFailed)
		}
		if got := readConfig(t, path); got != "volume = \ninitial_directory = "+config.QuoteString(dir)+"\n" {
			t.Errorf("config =\n%s", got)
		}
	})
}

// TestSetTopLevelKeyRefusesTableShapedKey: a scalar is not written over the
// key's table, however it is spelled, and the file keeps every byte.
func TestSetTopLevelKeyRefusesTableShapedKey(t *testing.T) {
	for _, initial := range []string{"k.x = 1\n", "[[k]]\nx = 1\n"} {
		path := setupHome(t, initial)
		var refused *config.TableSettingError
		if err := setTopLevelKey("k", "1"); !errors.As(err, &refused) {
			t.Errorf("%q: err = %v; want a refusal", initial, err)
		}
		if got := readConfig(t, path); got != initial {
			t.Errorf("config changed:\n%s", got)
		}
	}
}
