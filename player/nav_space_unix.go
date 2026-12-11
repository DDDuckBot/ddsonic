//go:build linux || darwin || freebsd

package player

import "golang.org/x/sys/unix"

// tempFilesystemSpace reports the blocks available to unprivileged users,
// which excludes the root-reserved blocks a user process cannot write.
func tempFilesystemSpace(dir string) (avail, size uint64, ok bool) {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return 0, 0, false
	}
	bsize := uint64(st.Bsize)
	return uint64(st.Bavail) * bsize, uint64(st.Blocks) * bsize, true
}
