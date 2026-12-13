package player

import "golang.org/x/sys/unix"

// statfsBlockSize is the unit of f_blocks and f_bavail: the fragment size,
// as df uses it, or the block size where a filesystem leaves it unset.
func statfsBlockSize(st *unix.Statfs_t) uint64 {
	if st.Frsize > 0 {
		return uint64(st.Frsize)
	}
	if st.Bsize > 0 {
		return uint64(st.Bsize)
	}
	return 0
}
