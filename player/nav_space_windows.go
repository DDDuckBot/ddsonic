//go:build windows

package player

import "golang.org/x/sys/windows"

// tempFilesystemSpace reports the bytes available to this user, which honours
// disk quotas, and the volume size.
func tempFilesystemSpace(dir string) (avail, size uint64, ok bool) {
	p, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return 0, 0, false
	}
	var free, total, totalFree uint64
	if err := windows.GetDiskFreeSpaceEx(p, &free, &total, &totalFree); err != nil {
		return 0, 0, false
	}
	return free, total, true
}
