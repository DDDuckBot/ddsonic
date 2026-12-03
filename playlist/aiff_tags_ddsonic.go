package playlist

import (
	"encoding/binary"
	"errors"
	"io"
	"path/filepath"
	"strings"

	"github.com/dhowden/tag"
)

// aiffMaxChunks bounds the chunk walk; real files have a handful of chunks.
const aiffMaxChunks = 64

var errNoAIFFID3 = errors.New("aiff: no ID3 chunk")

// isAIFFPath reports whether path has an AIFF or AIFF-C extension (#58).
func isAIFFPath(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".aif", ".aiff", ".aifc":
		return true
	}
	return false
}

// readAIFFTags reads the ID3v2 tag stored in the "ID3 " (or "id3 ") chunk of
// an AIFF or AIFF-C file of the given size. dhowden/tag does not recognise
// the FORM container, so this finds the chunk and hands only that chunk to
// its ID3v2 reader. The walk is bounded by the FORM size, the file size and
// aiffMaxChunks; any malformed or missing chunk is an error.
func readAIFFTags(r io.ReaderAt, size int64) (tag.Metadata, error) {
	var hdr [12]byte
	if _, err := r.ReadAt(hdr[:], 0); err != nil {
		return nil, err
	}
	if string(hdr[0:4]) != "FORM" || (string(hdr[8:12]) != "AIFF" && string(hdr[8:12]) != "AIFC") {
		return nil, errors.New("aiff: not an AIFF or AIFF-C file")
	}
	limit := min(8+int64(binary.BigEndian.Uint32(hdr[4:8])), size)

	off := int64(12)
	for range aiffMaxChunks {
		if off+8 > limit {
			break
		}
		var ch [8]byte
		if _, err := r.ReadAt(ch[:], off); err != nil {
			return nil, err
		}
		n := int64(binary.BigEndian.Uint32(ch[4:8]))
		body := off + 8
		if body+n > limit {
			return nil, errors.New("aiff: chunk overruns file")
		}
		if id := string(ch[0:4]); id == "ID3 " || id == "id3 " {
			return tag.ReadID3v2Tags(io.NewSectionReader(r, body, n))
		}
		off = body + n + n%2 // chunks are padded to an even length
	}
	return nil, errNoAIFFID3
}
