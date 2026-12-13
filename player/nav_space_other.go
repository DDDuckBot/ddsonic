//go:build !linux && !darwin && !freebsd && !windows

package player

// tempFilesystemSpace has no portable answer on this platform, so buffering
// relies on the write error alone.
func tempFilesystemSpace(string) (avail, size uint64, ok bool) { return 0, 0, false }
