package player

// ddsonic: what playback's own decoder found in the stream it plays (#297).
//
// Only the built-in decoders read the source's own format: MP3 (its rate;
// the decoder always gives two channels, so not its channels), FLAC and WAV
// (rate and channels) over HTTP, and chained Ogg Vorbis (rate and channels of
// each logical stream). An HTTP Ogg FLAC stream is decoded by ffmpeg, but
// the pages of the body ffmpeg is fed declare its rate, channels and bit
// depth in each logical stream's STREAMINFO (ogg_flac_ddsonic.go). On every
// other FFmpeg path the pipeline knows only the output format, the device
// rate in stereo, so nothing is reported there. No bitrate is read on any
// path. Nothing here opens a connection: it is what was read of the
// playing stream's own body.

// SourceFormat is what playback's decoder read from the source itself. A
// zero field was not observed.
type SourceFormat struct {
	Codec      string // what read the source: MP3, FLAC, WAV, Vorbis decoders; Ogg FLAC pages
	SampleRate int    // Hz
	Channels   int
	BitDepth   int // bits per sample, where the source declares it
}

// DetectedSource returns the source format of the current track and the
// address its pipeline was opened from. ok is false when nothing is loaded
// (stopped) or its decoder observed nothing of the source.
func (p *Player) DetectedSource() (path string, f SourceFormat, ok bool) {
	p.mu.Lock()
	cur := p.current
	p.mu.Unlock()
	if cur == nil || cur.source == nil {
		return "", SourceFormat{}, false
	}
	f = cur.source()
	if f.Codec == "" {
		return "", SourceFormat{}, false
	}
	return cur.path, f, true
}

// nativeHTTPSource is the source format of an HTTP stream the built-in
// decoder for ext accepted (decodeWithExt), or nil for one it did not read.
func nativeHTTPSource(ext string, sampleRate, channels int) func() SourceFormat {
	var f SourceFormat
	switch ext {
	case ".wav":
		f = SourceFormat{Codec: "WAV", SampleRate: sampleRate, Channels: channels}
	case ".flac":
		f = SourceFormat{Codec: "FLAC", SampleRate: sampleRate, Channels: channels}
	case ".ogg":
		return nil // HTTP Ogg is the chained decoder's (noteSource)
	default:
		if needsFFmpeg(ext) {
			return nil
		}
		f = SourceFormat{Codec: "MP3", SampleRate: sampleRate} // always two channels out
	}
	return func() SourceFormat { return f }
}

// noteSource records the logical Vorbis stream the chained decoder starts.
func (cs *chainedOggStreamer) noteSource(sampleRate, channels int) {
	cs.source.Store(&SourceFormat{Codec: "Vorbis", SampleRate: sampleRate, Channels: channels})
}

// detected is the logical stream playing now, as noteSource last recorded.
func (cs *chainedOggStreamer) detected() SourceFormat {
	if f := cs.source.Load(); f != nil {
		return *f
	}
	return SourceFormat{}
}
