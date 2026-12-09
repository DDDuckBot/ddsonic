//go:build !windows

package config

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/internal/fileutil"
	"github.com/bjarneo/cliamp/internal/fileutil/fileutiltest"
)

// configHome isolates config.toml in a temp dir, writing initial, and
// returns the file's path.
func configHome(t *testing.T, initial string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "config")
	t.Setenv("DDSONIC_CONFIG_DIR", dir)
	t.Setenv("HOME", t.TempDir())
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestConcurrentSavesKeepEveryUpdate: two writers of config.toml that
// overlap, as a player saving its theme on quit and a second player saving
// its speed, each keep the other's change.
func TestConcurrentSavesKeepEveryUpdate(t *testing.T) {
	original := "# mine\nvolume = -10\n\n[spotify]\nbitrate = 160 # kept\n"
	tests := []struct {
		name          string
		paused, other func() error
		want          []string
	}{
		{
			"two root settings",
			func() error { return Save("theme", `"nord"`) },
			func() error { return Save("speed", "1.50") },
			[]string{`theme = "nord"`, "speed = 1.50"},
		},
		{
			"a root setting during a section setting",
			func() error { return SaveRadioCountry("NO") },
			func() error { return Save("theme", `"nord"`) },
			[]string{"[radio]\ncountry = \"NO\"", `theme = "nord"`},
		},
		{
			"a section setting during a root setting",
			func() error { return Save("theme", `"nord"`) },
			func() error { return SaveRadioCountry("NO") },
			[]string{"[radio]\ncountry = \"NO\"", `theme = "nord"`},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := configHome(t, original)
			pausedErr, otherErr := fileutiltest.WriteDuringRead(t, path, original, tt.paused, tt.other)
			if pausedErr != nil || otherErr != nil {
				t.Fatalf("errors: paused %v, other %v", pausedErr, otherErr)
			}
			got := readFile(t, path)
			for _, want := range append(tt.want, "# mine\nvolume = -10", "[spotify]\nbitrate = 160 # kept") {
				if !strings.Contains(got, want) {
					t.Errorf("config.toml lost %q:\n%s", want, got)
				}
			}
			if _, err := Load(); err != nil {
				t.Errorf("Load: %v", err)
			}
		})
	}
}

// TestSaveWaitsForAnotherProcess: while another process holds the config
// lock, as a second player saving does, Save waits, then saves on top of
// what that process wrote. The lock outlives the other process's atomic
// replacement of config.toml.
func TestSaveWaitsForAnotherProcess(t *testing.T) {
	path := configHome(t, "# mine\nvolume = -10\n")
	unlock, err := fileutil.LockFile(path + ".lock")
	if err != nil {
		t.Fatal(err)
	}
	locked := true
	defer func() {
		if locked {
			_ = unlock()
		}
	}()

	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	child := exec.Command(exe, "-test.run=^TestSaveHelperProcess$", "-test.count=1")
	// TestMain clears DDSONIC_CONFIG_DIR, so the folder goes on its own.
	child.Env = append(os.Environ(), "DDSONIC_TEST_CONFIG_SAVE="+filepath.Dir(path))
	var out strings.Builder
	child.Stdout, child.Stderr = &out, &out
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- child.Wait() }()
	select {
	case err := <-done:
		t.Fatalf("the other process saved without the lock (%v):\n%s\nconfig.toml:\n%s", err, out.String(), readFile(t, path))
	case <-time.After(time.Second):
	}

	// The lock's holder replaces config.toml, as a save does.
	if err := fileutil.WriteFileAtomic(path, []byte("# mine\nvolume = -10\nspeed = 1.50\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	locked = false
	if err := unlock(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("helper: %v\n%s", err, out.String())
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the other process did not save after the lock was released")
	}
	got := readFile(t, path)
	for _, want := range []string{"# mine\nvolume = -10\nspeed = 1.50\n", `theme = "nord"`} {
		if !strings.Contains(got, want) {
			t.Errorf("config.toml lost %q:\n%s", want, got)
		}
	}
}

// TestSaveHelperProcess is the second process of
// TestSaveWaitsForAnotherProcess; on its own it does nothing.
func TestSaveHelperProcess(t *testing.T) {
	dir := os.Getenv("DDSONIC_TEST_CONFIG_SAVE")
	if dir == "" {
		t.Skip("helper process")
	}
	t.Setenv("DDSONIC_CONFIG_DIR", dir)
	if err := Save("theme", `"nord"`); err != nil {
		t.Fatal(err)
	}
}

// TestManySavesAtOnceKeepEveryUpdate: saves of different settings that run
// at the same time, as the player's commands do, all land.
func TestManySavesAtOnceKeepEveryUpdate(t *testing.T) {
	path := configHome(t, "# mine\nvolume = -10\n")
	keys := []string{"speed", "eq_preset", "visualizer", "repeat", "shuffle", "eq", "theme", "mono"}
	var wg sync.WaitGroup
	errs := make(chan error, len(keys)+1)
	for i, key := range keys {
		wg.Go(func() { errs <- Save(key, strconv.Quote(fmt.Sprint("v", i))) })
	}
	wg.Go(func() { errs <- SaveRadioCountry("NO") })
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
	got := readFile(t, path)
	for i, key := range keys {
		if want := fmt.Sprintf("%s = \"v%d\"", key, i); !strings.Contains(got, want) {
			t.Errorf("config.toml lost %q:\n%s", want, got)
		}
	}
	if !strings.Contains(got, "# mine\nvolume = -10") || !strings.Contains(got, "[radio]\ncountry = \"NO\"") {
		t.Errorf("config.toml =\n%s", got)
	}
}

// TestSaveWithoutTheLockChangesNothing: when the lock can't be taken, a save
// fails and config.toml is left as it was.
func TestSaveWithoutTheLockChangesNothing(t *testing.T) {
	original := "# mine\nvolume = -10\n"
	path := configHome(t, original)
	if err := os.Mkdir(path+".lock", 0o700); err != nil { // can't be opened as a file
		t.Fatal(err)
	}
	if err := Save("theme", `"nord"`); err == nil || !strings.Contains(err.Error(), "lock config") {
		t.Errorf("Save: %v, want a lock error", err)
	}
	if err := SaveRadioCountry("NO"); err == nil || !strings.Contains(err.Error(), "lock config") {
		t.Errorf("SaveRadioCountry: %v, want a lock error", err)
	}
	if got := readFile(t, path); got != original {
		t.Errorf("config.toml =\n%s", got)
	}
}

// TestRefusedSaveReleasesTheLock: a save that is refused, or that would
// make the file invalid, lets the next save through.
func TestRefusedSaveReleasesTheLock(t *testing.T) {
	path := configHome(t, "[artwork]\nx = 1\n")
	if err := Save("artwork", "false"); err == nil {
		t.Fatal("Save over a table: no error")
	}
	if err := Save("theme", `"unterminated`); err == nil {
		t.Fatal("Save of invalid TOML: no error")
	}
	done := make(chan error, 1)
	go func() { done <- Save("theme", `"nord"`) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("a refused save kept the lock")
	}
	if got := readFile(t, path); !strings.HasPrefix(got, "theme = \"nord\"\n[artwork]\nx = 1\n") {
		t.Errorf("config.toml =\n%s", got)
	}
}

// TestConfigLockIsPrivateAndEmpty: the lock beside config.toml is created
// private and holds nothing, and a save keeps config.toml private, whatever
// the umask.
func TestConfigLockIsPrivateAndEmpty(t *testing.T) {
	old := syscall.Umask(0)
	defer syscall.Umask(old)
	path := configHome(t, "volume = -10\n")
	if err := Save("theme", `"nord"`); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]os.FileMode{path: 0o600, path + ".lock": 0o600} {
		info, err := os.Lstat(name)
		if err != nil {
			t.Fatal(err)
		}
		if !info.Mode().IsRegular() || info.Mode().Perm() != want {
			t.Errorf("%s: mode %v, want a file with %v", filepath.Base(name), info.Mode(), want)
		}
	}
	if got := readFile(t, path+".lock"); got != "" {
		t.Errorf("config.toml.lock holds %q", got)
	}
}

// TestSymlinkedConfigIsLockedBesideTheLink: a config.toml linked from
// elsewhere (dotfiles) is locked in the config folder, where every writer
// finds it, and nothing is added beside the link's target.
func TestSymlinkedConfigIsLockedBesideTheLink(t *testing.T) {
	path := configHome(t, "")
	target := filepath.Join(t.TempDir(), "dotfiles", "config.toml")
	if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, []byte("volume = -10\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if err := Save("theme", `"nord"`); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(path); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Error("config.toml is no longer a link")
	}
	if got := readFile(t, target); !strings.HasPrefix(got, "volume = -10\n") || !strings.Contains(got, `theme = "nord"`) {
		t.Errorf("target =\n%s", got)
	}
	if _, err := os.Stat(path + ".lock"); err != nil {
		t.Errorf("no lock beside the link: %v", err)
	}
	entries, err := os.ReadDir(filepath.Dir(target))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("beside the target: %v", entries)
	}
}
