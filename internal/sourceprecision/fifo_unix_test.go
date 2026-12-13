//go:build unix

package sourceprecision

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A FIFO named like a WAV file is never opened for reading, so it cannot
// block Track Info's probe.
func TestFIFODoesNotBlock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pipe.wav")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Skip("no FIFO:", err)
	}
	done := make(chan bool, 1)
	go func() { _, ok := File(path); done <- ok }()
	select {
	case ok := <-done:
		if ok {
			t.Fatal("FIFO declared a precision")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("File blocked on a FIFO")
	}
}
