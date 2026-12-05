//go:build memprobe && linux

// Package memprobe reads glibc's malloc accounting for the opt-in Spotify
// memory lifecycle probe (#168, #184; external/spotify/
// amnesia_memprobe_ddsonic_test.go), so native memory held by libvorbis and
// libmpg123 can be read apart from the Go heap and from RSS. Only that test
// imports it, and only under the build tag "memprobe": it is not part of the
// product, and the routine suite never compiles it.
package memprobe

// #include <malloc.h>
import "C"

// Malloc is glibc's mallinfo2, summed by glibc over all arenas.
type Malloc struct {
	Arena    uint64 // non-mmapped space obtained from the system
	Uordblks uint64 // bytes in use in non-mmapped chunks
	Fordblks uint64 // free bytes held in the arenas
	Hblkhd   uint64 // bytes in mmapped chunks
}

// InUse is the bytes malloc has handed out and not had back.
func (m Malloc) InUse() uint64 { return m.Uordblks + m.Hblkhd }

// ReadMalloc reads mallinfo2.
func ReadMalloc() Malloc {
	m := C.mallinfo2()
	return Malloc{Arena: uint64(m.arena), Uordblks: uint64(m.uordblks), Fordblks: uint64(m.fordblks), Hblkhd: uint64(m.hblkhd)}
}
