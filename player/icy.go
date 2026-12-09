package player

import (
	"io"
	"strings"
)

// Compile-time interface check.
var _ io.ReadCloser = (*icyReader)(nil)

// icyReader strips interleaved ICY metadata from a SHOUTcast/Icecast stream.
//
// The server sends icy-metaint bytes of audio, then a 1-byte length prefix
// (multiply by 16 = metadata size), then the metadata block, then repeats.
// This reader transparently removes the metadata so decoders only see audio.
type icyReader struct {
	r         io.ReadCloser
	metaInt   int                // audio bytes between metadata blocks
	remaining int                // audio bytes left before next metadata block
	onMeta    func(streamReport) // ddsonic: called with the parsed block
}

func newIcyReader(r io.ReadCloser, metaInt int, onMeta func(streamReport)) *icyReader {
	return &icyReader{
		r:         r,
		metaInt:   metaInt,
		remaining: metaInt,
		onMeta:    onMeta,
	}
}

func (ir *icyReader) Read(p []byte) (int, error) {
	if ir.remaining == 0 {
		// Read and discard the metadata block.
		if err := ir.consumeMeta(); err != nil {
			return 0, err
		}
		ir.remaining = ir.metaInt
	}

	// Clamp the read so we never cross into a metadata block.
	p = p[:min(len(p), ir.remaining)]
	n, err := ir.r.Read(p)
	ir.remaining -= n
	return n, err
}

func (ir *icyReader) Close() error {
	return ir.r.Close()
}

// consumeMeta reads the 1-byte length prefix, then the metadata block,
// and parses StreamTitle from it.
func (ir *icyReader) consumeMeta() error {
	// Length prefix: 1 byte, multiply by 16 for actual size.
	var lenBuf [1]byte
	if _, err := io.ReadFull(ir.r, lenBuf[:]); err != nil {
		return err
	}
	metaLen := int(lenBuf[0]) * 16
	if metaLen == 0 {
		return nil
	}

	buf := make([]byte, metaLen)
	if _, err := io.ReadFull(ir.r, buf); err != nil {
		return err
	}

	// Metadata is null-padded; trim before parsing.
	meta := strings.TrimRight(string(buf), "\x00")
	if m := parseICYMetadata(meta); m.Title != "" && ir.onMeta != nil {
		ir.onMeta(m)
	}
	return nil
}

// parseStreamTitle extracts the StreamTitle value from ICY metadata.
// Format: "StreamTitle='Artist - Title';StreamUrl='...';..."
func parseStreamTitle(meta string) string {
	raw, ok := rawStreamTitle(meta)
	if !ok {
		return ""
	}
	return unwrapKeyValueTitle(raw)
}

// rawStreamTitle is the StreamTitle value as sent, before any unwrapping.
func rawStreamTitle(meta string) (string, bool) {
	const prefix = "StreamTitle='"
	_, after, ok := strings.Cut(meta, prefix)
	if !ok {
		return "", false
	}
	j := strings.Index(after, "';")
	if j < 0 {
		// Tolerate missing semicolon at end of block.
		j = strings.LastIndex(after, "'")
		if j < 0 {
			return "", false
		}
	}
	return after[:j], true
}

// unwrapKeyValueTitle returns the title carried by a key=value StreamTitle
// envelope, as some stations send: `[Artist - ]text="Title" song_spot="M"
// cartcutId="..." amgArtworkURL="..."`. The text value replaces the envelope
// and any leading text is kept. A title without both text="..." and one of the
// companion keys is returned unchanged.
func unwrapKeyValueTitle(title string) string {
	if !strings.Contains(title, ` song_spot="`) &&
		!strings.Contains(title, ` cartcutId="`) &&
		!strings.Contains(title, ` amgArtworkURL="`) {
		return title
	}
	const key = `text="`
	i := strings.Index(title, key)
	if i < 0 || (i > 0 && title[i-1] != ' ') {
		return title
	}
	value, _, ok := strings.Cut(title[i+len(key):], `"`)
	if !ok {
		return title
	}
	return strings.TrimSpace(title[:i] + value)
}
