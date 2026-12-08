//go:build !windows

// Package fileutiltest holds test helpers for files that several writers
// share.
package fileutiltest

import (
	"os"
	"syscall"
	"testing"
	"time"
)

// WriteDuringRead runs paused, a writer of path, and holds it inside its
// read of the original: path is a FIFO, so the read waits until the test
// has sent original and closed it. Before that, path is a regular file
// holding original again, and other, a second writer, runs. Without a lock
// shared by both, other finishes first and paused then writes the original
// with only its own change: other's update is lost. With the lock, other
// waits for paused and reads what paused wrote. Both errors are returned.
func WriteDuringRead(t testing.TB, path, original string, paused, other func() error) (pausedErr, otherErr error) {
	t.Helper()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	pausedDone := make(chan error, 1)
	go func() { pausedDone <- paused() }()

	// Opening the FIFO to write returns once paused has opened it to read.
	opened := make(chan *os.File, 1)
	go func() {
		w, err := os.OpenFile(path, os.O_WRONLY, 0)
		if err != nil {
			t.Error(err)
			w = nil
		}
		opened <- w
	}()
	var w *os.File
	select {
	case w = <-opened:
		if w == nil {
			t.FailNow()
		}
	case err := <-pausedDone:
		t.Fatalf("the paused writer returned before reading the config: %v", err)
	case <-time.After(10 * time.Second):
		t.Fatal("the paused writer never read the config")
	}
	if _, err := w.WriteString(original); err != nil {
		t.Fatal(err)
	}

	regular := path + ".original"
	if err := os.WriteFile(regular, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(regular, path); err != nil {
		t.Fatal(err)
	}
	otherDone := make(chan error, 1)
	go func() { otherDone <- other() }()
	otherFinished := false
	select {
	case otherErr = <-otherDone: // no lock: other is not held up
		otherFinished = true
	case <-time.After(500 * time.Millisecond): // held by paused's lock
	}

	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case pausedErr = <-pausedDone:
	case <-time.After(10 * time.Second):
		t.Fatal("the paused writer did not finish")
	}
	if !otherFinished {
		select {
		case otherErr = <-otherDone:
		case <-time.After(10 * time.Second):
			t.Fatal("the second writer did not finish")
		}
	}
	return pausedErr, otherErr
}
