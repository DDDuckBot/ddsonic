//go:build darwin || freebsd

package player

import "golang.org/x/sys/unix"

// statfsBlockSize is the unit of f_blocks and f_bavail, the fundamental
// block size.
func statfsBlockSize(st *unix.Statfs_t) uint64 { return uint64(st.Bsize) }
