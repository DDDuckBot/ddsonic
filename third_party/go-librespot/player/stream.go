// Modified by ddsonic on 2026-12-02: a Stream carries its raw input, which
// its caller closes (patches/go-librespot/0007-player-stream-owns-raw-input.patch).

package player

import (
	"bytes"
	"io"

	librespot "github.com/devgianlu/go-librespot"
	metadatapb "github.com/devgianlu/go-librespot/proto/spotify/metadata"
)

type Stream struct {
	PlaybackId []byte

	// RequestedId is the id this stream was created for, before any relinking
	// to an alternative track. Callers keep referring to the stream by the id
	// they requested, which may differ from the media's own id.
	RequestedId librespot.SpotifyId

	Source librespot.AudioSource
	Media  *librespot.Media
	File   *metadatapb.AudioFile

	// SampleRate of the decoded audio, in Hz.
	SampleRate int32

	// BitDepth of the source audio, in bits per sample. Only lossless formats
	// have one: the lossy codecs decode to floats with no meaningful source
	// depth, and report zero.
	BitDepth int32

	// Input is the encrypted input Source decodes, when it can be closed: the
	// chunked HTTP reader or the cached file. NewStream hands it to its caller
	// with the Stream and no longer closes it. Its owner closes it once, after
	// Source is no longer read; for the HTTP reader that cancels its downloads
	// and waits for its prefetch workers. Nil when there is nothing to close.
	// (ddsonic)
	Input io.Closer
}

func (s *Stream) Is(id librespot.SpotifyId) bool {
	// A restricted track may have been relinked to an alternative with a
	// different gid (see getUnrestrictedTrack); without this check a
	// prefetched stream for such a track is never recognized and gets loaded
	// again from scratch, discarding the already-playing prefetched audio.
	if id.Type() == s.RequestedId.Type() && bytes.Equal(id.Id(), s.RequestedId.Id()) {
		return true
	}

	if id.Type() == librespot.SpotifyIdTypeTrack && s.Media.IsTrack() {
		return bytes.Equal(id.Id(), s.Media.Track().Gid)
	} else if id.Type() == librespot.SpotifyIdTypeEpisode && s.Media.IsEpisode() {
		return bytes.Equal(id.Id(), s.Media.Episode().Gid)
	} else {
		return false
	}
}
