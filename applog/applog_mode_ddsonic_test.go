//go:build !windows

package applog

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestInitCreatesOwnerOnlyLogAndKeepsWriting(t *testing.T) {
	reset(t)
	old := syscall.Umask(0)
	defer syscall.Umask(old)

	path := filepath.Join(t.TempDir(), "custom", "ddsonic.log")
	closeFn, err := Init(path, LevelInfo)
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	Info("first")
	if err := closeFn(); err != nil {
		t.Fatalf("close: %v", err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := fi.Mode().Perm(); got != 0o600 {
		t.Fatalf("new log mode = %o, want 600", got)
	}

	closeFn, err = Init(path, LevelInfo)
	if err != nil {
		t.Fatalf("re-Init: %v", err)
	}
	Info("second")
	if err := closeFn(); err != nil {
		t.Fatalf("close: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "msg=first") || !strings.Contains(string(data), "msg=second") {
		t.Fatalf("log lost writes: %q", data)
	}
	fi, _ = os.Stat(path)
	if got := fi.Mode().Perm(); got != 0o600 {
		t.Fatalf("log mode after reopen = %o, want 600", got)
	}
}

func TestInitLeavesExistingLogModeAndContents(t *testing.T) {
	reset(t)
	path := filepath.Join(t.TempDir(), "ddsonic.log")
	if err := os.WriteFile(path, []byte("prior\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatal(err)
	}
	closeFn, err := Init(path, LevelInfo)
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	Info("appended")
	if err := closeFn(); err != nil {
		t.Fatalf("close: %v", err)
	}
	data, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(data), "prior\n") || !strings.Contains(string(data), "msg=appended") {
		t.Fatalf("existing contents not preserved: %q", data)
	}
	fi, _ := os.Stat(path)
	if got := fi.Mode().Perm(); got != 0o640 {
		t.Fatalf("existing log mode = %o, want unchanged 640", got)
	}
}
