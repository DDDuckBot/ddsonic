package player

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"syscall"
	"testing"
)

// Every temporary-storage stop is marked for the UI, which shows its text
// as it is; a write failure's text names no path. ddsonic (#330)
func TestStorageStopsAreMarkedForDisplay(t *testing.T) {
	type marked interface {
		error
		TemporaryStorageStop()
	}
	write := navStorageWriteError(&os.PathError{Op: "write", Path: "/tmp/spool-private/nav-123", Err: syscall.ENOSPC})
	for _, err := range []error{
		write,
		&navStorageError{need: 1 << 30, usable: 1 << 20},
		&navStorageError{reserve: 256 << 20},
	} {
		var stop marked
		if !errors.As(fmt.Errorf("decode: %w", err), &stop) {
			t.Errorf("%v is not marked as a storage stop", err)
			continue
		}
		if !strings.Contains(strings.ToLower(stop.Error()), "temporary storage") || strings.Contains(stop.Error(), "/tmp") {
			t.Errorf("storage stop text = %q", stop.Error())
		}
	}
	var stop marked
	if errors.As(&FFmpegError{Err: errors.New("exit status 1")}, &stop) {
		t.Error("a decoder failure is marked as a storage stop")
	}
}
