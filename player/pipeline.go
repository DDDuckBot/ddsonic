package player

import (
	"errors"
	"fmt"
	"io"
	"sync/atomic"
	"time"

	"github.com/gopxl/beep/v2"

	"github.com/bjarneo/cliamp/internal/pageretired"
	"github.com/bjarneo/cliamp/internal/ytretired"
)

// trackPipeline bundles a decoded track's resources.
type trackPipeline struct {
	decoder         beep.StreamSeekCloser // raw decoder (for Position/Duration/Seek)
	stream          beep.Streamer         // decoder + optional resample (fed to gapless)
	format          beep.Format
	seekable        bool
	knownDuration   time.Duration // metadata duration hint (0 = unknown); used when decoder.Len()==0
	decodedDuration time.Duration // decoder length captured before background prefetch starts

	contentLength int64  // Content-Length from the initial HTTP response
	path          string // original local path or URL

	// Network byte counter — incremented by countingReader for HTTP streams.
	// nil for local files.
	bytesRead *atomic.Int64

	// gaplessToken identifies this pipeline while it is registered as the
	// pending gapless stream. Delayed transition callbacks use it to avoid
	// clobbering a newer manual selection.
	gaplessToken uint64

	live bool

	// source is what the decoder read of the source's own format; nil
	// when it read nothing of it (every FFmpeg path but Ogg FLAC's pages,
	// ogg_flac_ddsonic.go). ddsonic (#297)
	source func() SourceFormat

	// livePrefetch is set when stream is wrapped in a livePrefetchStreamer
	// (live/non-seekable HTTP sources). close() stops its fill goroutine.
	livePrefetch *livePrefetchStreamer

	// ddsonic: the load a LoadingStreamerFactory pipeline came from
	// (loading_factory_ddsonic.go); nil for every other source.
	load *trackLoad

	// ddsonic: the slot this pipeline's stream titles go to
	// (stream_title_ddsonic.go); nil only for a pipeline not built here.
	title *streamTitleSlot
}

// countingReader wraps an io.ReadCloser and atomically counts bytes read.
type countingReader struct {
	inner io.ReadCloser
	count *atomic.Int64
}

func (cr *countingReader) Read(p []byte) (int, error) {
	n, err := cr.inner.Read(p)
	cr.count.Add(int64(n))
	return n, err
}

func (cr *countingReader) Close() error {
	return cr.inner.Close()
}

// close releases the pipeline's resources.
func (tp *trackPipeline) close() {
	if tp.livePrefetch != nil {
		tp.livePrefetch.Close()
	}
	if tp.decoder != nil {
		tp.decoder.Close()
	}
	if tp.livePrefetch != nil {
		tp.livePrefetch.Wait()
	}
	if tp.load != nil {
		tp.load.end() // ddsonic: ends the load's context
	}
}

// interrupt unblocks a pipe decoder without waiting for its process. It is
// safe to call before speaker.Lock; close reaps the interrupted process later.
func (tp *trackPipeline) interrupt() {
	if decoder, ok := tp.decoder.(interface{ interrupt() }); ok {
		decoder.interrupt()
	}
}

// setKnownDuration stores the metadata duration hint and fills missing frame
// counts on streaming ffmpeg decoders so Len() and seeking keep working.
func (tp *trackPipeline) setKnownDuration(d time.Duration) {
	tp.knownDuration = d
	if d <= 0 {
		return
	}
	switch s := tp.decoder.(type) {
	case *ffmpegPipeStreamer:
		// A duration identifies a finite HTTP source even when the server also
		// sends ICY headers. Its clean EOF must remain an ordinary track end.
		s.live = false
	case *navFFmpegStreamer:
		if s.total == 0 {
			s.total = int(s.sr.N(d))
		}
	case *localFFmpegStreamer:
		if s.total == 0 {
			s.total = int(s.sr.N(d))
		}
	}
}

// closePipelines closes one or more pipelines that are no longer in use.
func closePipelines(ps ...*trackPipeline) {
	for _, tp := range ps {
		if tp != nil {
			tp.close()
		}
	}
}

func (p *Player) prefetchNetworkPipeline(tp *trackPipeline, enabled bool) *trackPipeline {
	if !enabled {
		return tp
	}
	if n := tp.decoder.Len(); n > 0 {
		tp.decodedDuration = tp.format.SampleRate.D(n)
	}
	prefetch := newLivePrefetchStreamer(tp.stream, p.sr)
	tp.stream = prefetch
	tp.livePrefetch = prefetch
	return tp
}

func (p *Player) decodeFFmpegURLStream(path string) (*ffmpegPipeStreamer, beep.Format, error) {
	decoder, format, err := decodeFFmpegStream(path, p.sr, p.bitDepth)
	if err != nil {
		return nil, beep.Format{}, err
	}
	if err := decoder.waitForInitialAudio(ffmpegPipeTimeout); err != nil {
		// ddsonic (#330): FFmpeg opened the URL itself, so this may be the
		// origin, not the audio (ffmpeg_error_ddsonic.go).
		return nil, beep.Format{}, &FFmpegURLError{Err: err}
	}
	return decoder, format, nil
}

// customPipeline is the pipeline of a decoder a StreamerFactory opened.
func (p *Player) customPipeline(decoder beep.StreamSeekCloser, format beep.Format, dur time.Duration) *trackPipeline {
	s := resampleSource(p.resampleQuality, format.SampleRate, p.sr, decoder)
	return &trackPipeline{
		decoder:       decoder,
		stream:        s,
		format:        format,
		seekable:      true, // StreamerFactory returns beep.StreamSeekCloser — Seek() is supported
		knownDuration: dur,
	}
}

// buildPipeline opens and decodes a track, returning a ready-to-play pipeline.
func (p *Player) buildPipeline(path string) (tp *trackPipeline, err error) {
	// ddsonic: the pipeline's titles go to its own slot, shown once it plays
	// (stream_title_ddsonic.go). A build no longer clears the shown title: a
	// preload does not end the playing stream's, and playAt clears it for a play.
	title := p.newStreamTitleSlotFor(path)
	local := p.isLocalFile(path) // ddsonic: before a resolver replaces path
	defer func() {
		if tp != nil {
			tp.title = title
			if local { // ddsonic: Volume Normalization (replaygain_ddsonic.go)
				tp.stream = p.withReplayGain(path, tp.stream)
			}
		}
	}()

	// ddsonic: YouTube was retired. Its address, from a playlist file, the
	// resume state or an old catalog row, is refused here, before anything
	// opens it as a stream: it is a web page, not audio.
	if ytretired.Is(path) {
		return nil, ytretired.Refuse(path)
	}
	if pageretired.Is(path) { // and so were the other pages yt-dlp played
		return nil, pageretired.Refuse(path)
	}

	// Custom URI schemes (e.g., spotify:track:xxx) are handled by a
	// registered StreamerFactory, bypassing normal file/HTTP decoding.
	if factory := p.matchCustomURI(path); factory != nil {
		decoder, format, dur, err := factory(path)
		if err != nil {
			return nil, fmt.Errorf("custom streamer: %w", err)
		}
		return p.customPipeline(decoder, format, dur), nil
	}

	// Custom URIs with a registered SourceResolver (e.g. tidal://track/123)
	// resolve to their actual bytes at play time, so short-lived signed URLs
	// are always fresh. Segment lists get a concatenating navBuffer; direct
	// URLs fall through to the normal HTTP handling below.
	if resolver := p.matchSourceResolver(path); resolver != nil {
		src, err := resolver(path)
		if err != nil {
			return nil, fmt.Errorf("resolve source: %w", err)
		}
		if len(src.Segments) > 0 {
			nb, contentLen, err := newNavBufferSegments(src.Segments)
			if err != nil {
				return nil, fmt.Errorf("segment buffer: %w", err)
			}
			decoder, format, err := decodeNavFFmpeg(nb, p.sr, p.bitDepth, 0)
			if err != nil {
				nb.Close()
				return nil, fmt.Errorf("decode segments: %w", err)
			}
			return &trackPipeline{
				decoder:       decoder,
				stream:        decoder,
				format:        format,
				seekable:      true, // navFFmpegStreamer.Seek() handles seeking without reconnect
				path:          path,
				bytesRead:     &nb.bytesIn,
				contentLength: contentLen,
			}, nil
		}
		if src.URL == "" {
			return nil, fmt.Errorf("resolve source: empty result for %s", path)
		}
		path = src.URL
	}

	// For HTTP URLs, pass the ICY metadata callback; for local files, nil.
	var onMeta func(streamReport) // ddsonic: a whole report, not just its title
	if isURL(path) {
		onMeta = title.setReport
	}

	// Buffered HTTP tracks (e.g. Subsonic streams): buffer-while-playing via
	// navBuffer + ffmpeg pipe. The navBuffer downloads in the background; ffmpeg
	// reads from it via stdin and starts producing PCM as soon as the first
	// frames arrive — no waiting for the full download. seekable=true routes
	// Seek() through navFFmpegStreamer, which restarts FFmpeg from the buffered
	// header with a time offset and no HTTP reconnect.
	if isURL(path) && p.isBufferedURL(path) {
		nb, contentLen, err := newNavBuffer(path)
		if err != nil {
			return nil, fmt.Errorf("navidrome buffer: %w", err)
		}

		decoder, format, err := decodeNavFFmpeg(nb, p.sr, p.bitDepth, 0)
		if err != nil {
			nb.Close()
			return nil, fmt.Errorf("decode navidrome: %w", err)
		}
		return &trackPipeline{
			decoder:       decoder,
			stream:        decoder,
			format:        format,
			seekable:      true, // navFFmpegStreamer.Seek() handles seeking without reconnect
			path:          path,
			bytesRead:     &nb.bytesIn,
			contentLength: contentLen,
		}, nil
	}

	ext := formatExt(path)

	// HLS playlists must be opened by ffmpeg directly from the URL so it can
	// resolve relative chunklist/segment URIs and follow the live segment
	// window. Feeding the playlist bytes via stdin (the needsFFmpeg path below)
	// would strip the base URL and break relative segment resolution.
	if isURL(path) && isHLS(ext) {
		decoder, format, err := p.decodeFFmpegURLStream(path)
		if err != nil {
			return nil, fmt.Errorf("open hls: %w", err)
		}
		return p.prefetchNetworkPipeline(&trackPipeline{
			decoder: decoder,
			stream:  decoder,
			format:  format,
			path:    path,
		}, true), nil
	}

	src, err := openSource(path, onMeta)
	if err != nil {
		return nil, fmt.Errorf("open source: %w", err)
	}

	// A finite HTTP source is a file, not a broadcast, so it belongs on the
	// buffered pipeline where it can be seeked. The response itself is the only
	// reliable signal: podcast CDNs rewrite enclosure URLs per request, with
	// tracking prefixes and signed parameters, so a URL cannot be recognized
	// from one play to the next.
	//
	// The headers have arrived but no audio has been read, so closing here
	// costs a connection setup and nothing more.
	if isURL(path) && !src.live && src.contentLength > 0 && ffmpegAvailable() {
		_ = src.body.Close()
		nb, contentLen, err := newNavBuffer(path)
		if err != nil {
			return nil, fmt.Errorf("buffer source: %w", err)
		}
		decoder, format, err := decodeNavFFmpeg(nb, p.sr, p.bitDepth, 0)
		if err != nil {
			nb.Close()
			return nil, fmt.Errorf("decode source: %w", err)
		}
		return &trackPipeline{
			decoder:       decoder,
			stream:        decoder,
			format:        format,
			seekable:      true,
			path:          path,
			bytesRead:     &nb.bytesIn,
			contentLength: contentLen,
		}, nil
	}

	rc := src.body

	// Wrap HTTP streams with a counting reader for network stats.
	var byteCounter *atomic.Int64
	if isURL(path) {
		byteCounter = new(atomic.Int64)
		rc = &countingReader{inner: rc, count: byteCounter}
	}

	// Determine format: prefer URL extension, fall back to Content-Type.
	if isURL(path) && ext == ".mp3" && src.contentType != "" {
		if ctExt := extFromContentType(src.contentType); ctExt != "" {
			ext = ctExt
		}
	}

	// For OGG HTTP streams, use the chained decoder so Icecast radio
	// continues across song boundaries instead of stopping at EOS.
	// If Vorbis init fails (e.g. OggOpus), fall back to ffmpeg.
	if isURL(path) && ext == ".ogg" {
		// ddsonic: an Ogg FLAC head goes to ffmpeg with this same body
		// (ogg_flac_ddsonic.go); anything else is read back unchanged.
		ogg := newOggFLACReader(rc)
		if ogg.prime() {
			tp, err := p.buildOggFLACPipeline(ogg, path, src)
			if err != nil {
				return nil, fmt.Errorf("decode: %w", err)
			}
			tp.bytesRead = byteCounter
			return tp, nil
		}
		ogg.stopWatching()
		rc = ogg
		tp, err := p.buildChainedOggPipeline(rc, onMeta)
		if errors.Is(err, errUnknownLayout) { // ddsonic: not for FFmpeg to guess (#330)
			return nil, fmt.Errorf("decode: %w", err)
		}
		if err != nil {
			rc.Close()
			decoder, fmt2, err2 := p.decodeFFmpegURLStream(path)
			if err2 != nil {
				return nil, fallbackError(err, err2)
			}
			return p.prefetchNetworkPipeline(&trackPipeline{
				decoder: decoder,
				stream:  decoder,
				format:  fmt2,
				path:    path,
				live:    src.live,
			}, src.prefetch), nil
		}
		tp.bytesRead = byteCounter
		tp.contentLength = src.contentLength
		tp.path = path
		tp.live = src.live
		return p.prefetchNetworkPipeline(tp, src.prefetch), nil
	}

	// For HTTP streams that need ffmpeg (e.g. AAC+), use the streaming
	// pipe decoder so playback starts immediately instead of buffering
	// the entire (potentially infinite) stream. Feed ffmpeg from the existing
	// reader chain via stdin rather than handing it the URL: this keeps the
	// ICY metadata reader attached so live radio StreamTitle parsing works for
	// ffmpeg-only codecs (AAC, AAC+, Opus, ...).
	if isURL(path) && needsFFmpeg(ext) {
		decoder, format, err := decodeFFmpegPipeStream(rc, p.sr, p.bitDepth, src.live)
		if err != nil {
			rc.Close()
			return nil, fmt.Errorf("decode: %w", err)
		}
		if err := decoder.waitForInitialAudio(ffmpegPipeTimeout); err != nil {
			return nil, fmt.Errorf("decode: %w", err)
		}
		return p.prefetchNetworkPipeline(&trackPipeline{
			decoder:       decoder,
			stream:        decoder,
			format:        format,
			path:          path,
			bytesRead:     byteCounter,
			contentLength: src.contentLength,
			live:          src.live,
		}, src.prefetch), nil
	}

	// SSH streams with ffmpeg-required formats cannot be decoded: ffmpeg
	// expects a local file path or HTTP URL, not ssh:// pipes.
	if isSSH(path) && needsFFmpeg(ext) {
		rc.Close()
		return nil, fmt.Errorf("SSH streaming does not support %s format (requires ffmpeg)", ext)
	}

	// For local files that need ffmpeg (e.g. webm, m4a, opus), stream from
	// a pipe so playback starts instantly instead of buffering the entire
	// file to memory. Seeking is supported via ffmpeg -ss restart.
	if !isURL(path) && needsFFmpeg(ext) {
		rc.Close()
		decoder, format, err := decodeFFmpegLocal(path, p.sr, p.bitDepth)
		if err != nil {
			return nil, fmt.Errorf("decode: %w", err)
		}
		return &trackPipeline{
			decoder:  decoder,
			stream:   decoder, // outputs at target sample rate
			format:   format,
			seekable: true,
			path:     path,
		}, nil
	}

	decoder, format, err := decodeWithExt(rc, ext, path, p.sr, p.bitDepth)
	if err != nil {
		rc.Close()
		// If the format already required ffmpeg (e.g., .m4a), decodeWithExt already
		// tried it — don't invoke ffmpeg a second time. ddsonic: nor for a
		// source whose channel layout is unknown, which FFmpeg would have
		// to guess (multichannel_ddsonic.go, #330).
		if needsFFmpeg(ext) || errors.Is(err, errUnknownLayout) {
			return nil, fmt.Errorf("decode: %w", err)
		}
		nativeErr := err
		if isURL(path) {
			decoder, format, err := p.decodeFFmpegURLStream(path)
			if err != nil {
				return nil, fallbackError(nativeErr, err)
			}
			return p.prefetchNetworkPipeline(&trackPipeline{
				decoder: decoder,
				stream:  decoder,
				format:  format,
				path:    path,
				live:    src.live,
			}, src.prefetch), nil
		}
		// Native local decoder failed (e.g., IEEE float WAV). Fall back to a
		// streaming ffmpeg process, which handles more formats without buffering
		// the whole decoded track in memory.
		decoder, format, err = decodeFFmpegLocal(path, p.sr, p.bitDepth)
		if err != nil {
			return nil, fallbackError(nativeErr, err)
		}
		return &trackPipeline{
			decoder:  decoder,
			stream:   decoder, // decodeFFmpegLocal outputs at target sample rate
			format:   format,
			seekable: true,
			path:     path,
		}, nil
	}

	// HTTP streams decoded natively read from a non-seekable http.Response.Body.
	seekable := !isURL(path)

	s := resampleSource(p.resampleQuality, format.SampleRate, p.sr, decoder)

	tp = &trackPipeline{
		decoder:       decoder,
		stream:        s,
		format:        format,
		seekable:      seekable,
		path:          path,
		bytesRead:     byteCounter,
		contentLength: src.contentLength,
		live:          src.live,
	}
	if isURL(path) { // ddsonic: a station's own format, as its decoder read it (#297)
		tp.source = nativeHTTPSource(ext, int(format.SampleRate), format.NumChannels)
	}

	return p.prefetchNetworkPipeline(tp, src.prefetch), nil
}

// buildChainedOggPipeline creates a pipeline with a chainedOggStreamer for
// Icecast OGG/Vorbis radio streams that re-initializes the decoder at each
// logical bitstream boundary.
func (p *Player) buildChainedOggPipeline(rc io.ReadCloser, onMeta func(streamReport)) (*trackPipeline, error) {
	cs, format, err := newChainedOggStreamer(rc, p.sr, p.resampleQuality, onMeta)
	if err != nil {
		rc.Close()
		return nil, fmt.Errorf("decode chained ogg: %w", err)
	}

	return &trackPipeline{
		decoder:  cs,
		stream:   cs, // already resampled internally if needed
		format:   format,
		seekable: false,
		source:   cs.detected, // ddsonic (#297)
	}, nil
}
