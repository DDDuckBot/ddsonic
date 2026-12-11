package player

import (
	"errors"
	"fmt"
	"math"
	"os"
)

// Temporary storage policy for the navBuffer spool.
//
// A finite track is spooled whole, so its size is set by the media: four
// hours at 1.5 Mb/s is 2.7 GB and an hour of 24-bit/192 kHz PCM is 4.1 GB.
// No per-track ceiling is applied, because any fixed figure either refuses
// legitimate long or lossless media or protects nothing. The single bound is
// the temporary filesystem itself: spooling stops before the space left for
// everything else falls below a reserve of a tenth of the filesystem, capped
// at 1 GiB. The check reads the filesystem, so it covers every concurrent
// spool (the current and preloaded tracks) and anything else writing there.
// Content-Length only refuses a track early; the bytes actually written are
// what the reserve is enforced against.

// navSpoolReserveMax caps the reserve on large filesystems.
const navSpoolReserveMax = 1 << 30

// navTempSpace reports the space on the filesystem holding dir: bytes an
// unprivileged writer may still use, and the filesystem's size. ok is false
// when the platform cannot say, and spooling then relies on the write error.
var navTempSpace = tempFilesystemSpace

// navSpaceCheckBytes is how many spooled bytes may be written between two
// free-space checks; it bounds how far a writer can run past the reserve.
var navSpaceCheckBytes int64 = 4 << 20

// navSpoolReserve is the space left free on a temporary filesystem of size.
func navSpoolReserve(size uint64) uint64 {
	return min(navSpoolReserveMax, size/10)
}

// navSpoolUsable reports how many more bytes may be spooled in dir while
// keeping the reserve free. ok is false when the space is unknown.
func navSpoolUsable(dir string) (usable int64, reserve uint64, ok bool) {
	avail, size, ok := navTempSpace(dir)
	if !ok {
		return 0, 0, false
	}
	reserve = navSpoolReserve(size)
	if avail <= reserve {
		return 0, reserve, true
	}
	return int64(min(avail-reserve, math.MaxInt64)), reserve, true
}

// navStorageError reports that a buffered track ran out of temporary storage.
// It is a terminal error for the spool; nothing already written is removed
// until the buffer is closed.
type navStorageError struct {
	need    int64  // advertised track size, when refused up front
	usable  int64  // bytes that could still be spooled, when refused up front
	reserve uint64 // space kept free, when spooling stopped
	cause   error  // write failure, when the filesystem refused a write
}

func (e *navStorageError) Error() string {
	switch {
	case e.cause != nil:
		return "Temporary storage write failed: " + e.cause.Error()
	case e.need > 0:
		return fmt.Sprintf("Not enough temporary storage for this track (needs %s, %s usable)",
			formatStorageBytes(uint64(e.need)), formatStorageBytes(uint64(e.usable)))
	default:
		return fmt.Sprintf("Temporary storage low, buffering stopped to keep %s free",
			formatStorageBytes(e.reserve))
	}
}

func (e *navStorageError) Unwrap() error { return e.cause }

// navStorageWriteError wraps a spool write failure. The file path is dropped:
// it names the user's temporary directory and adds nothing actionable.
func navStorageWriteError(err error) error {
	var pathErr *os.PathError
	if errors.As(err, &pathErr) {
		err = pathErr.Err
	}
	return &navStorageError{cause: err}
}

// reserveSpool accounts n bytes about to be written and, at most every
// navSpaceCheckBytes, checks them against the temporary filesystem. Only the
// download goroutine calls it.
func (b *navBuffer) reserveSpool(n int64) error {
	b.untilSpaceCheck -= n
	if b.untilSpaceCheck > 0 {
		return nil
	}
	b.untilSpaceCheck = navSpaceCheckBytes
	usable, reserve, ok := navSpoolUsable(b.dir)
	if ok && n > usable {
		return &navStorageError{reserve: reserve}
	}
	return nil
}

// formatStorageBytes renders a byte count in decimal units.
func formatStorageBytes(n uint64) string {
	units := []string{"B", "kB", "MB", "GB", "TB"}
	v, i := float64(n), 0
	for v >= 1000 && i < len(units)-1 {
		v /= 1000
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.1f %s", v, units[i])
}
