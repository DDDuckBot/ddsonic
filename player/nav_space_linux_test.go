package player

import (
	"testing"

	"golang.org/x/sys/unix"
)

func TestStatfsBlockSizeUsesFragmentSize(t *testing.T) {
	// Linux counts f_blocks and f_bavail in f_frsize units, as df does; some
	// FUSE and network mounts report a larger f_bsize.
	if got := statfsBlockSize(&unix.Statfs_t{Bsize: 131072, Frsize: 4096}); got != 4096 {
		t.Fatalf("block size = %d, want the 4096 byte fragment size", got)
	}
	if got := statfsBlockSize(&unix.Statfs_t{Bsize: 4096}); got != 4096 {
		t.Fatalf("block size = %d, want Bsize when Frsize is unset", got)
	}
}
