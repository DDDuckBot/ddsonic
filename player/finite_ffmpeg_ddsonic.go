package player

import (
	"bufio"
	"io"
	"time"

	"github.com/gopxl/beep/v2"
)

// #330 F10: a finite FFmpeg decode (the buffered nav spool and local files)
// reads FFmpeg's PCM away from the speaker. The speaker calls Stream with its
// lock held, so a read waiting on FFmpeg froze Pause, the position tick and
// every other control that takes that lock, for as long as FFmpeg produced
// nothing.
//
// Each FFmpeg process (a generation: the first decode and each seek's
// replacement) owns one prefetch, the live prefetch's own design: a reader
// goroutine fills a bounded buffer, and Stream returns buffered frames, or
// silence while FFmpeg has none yet. A seek swaps the whole generation, so
// the old generation's buffered frames and its end can never play after the
// seek; stop ends the old reader before reaping its process.
//
// The reader also runs the pipe's own end of stream: the drain, the stored
// input failure and the wait for FFmpeg's exit, so none of these run in the
// speaker's call anymore. Its error reaches Err only once the frames read
// before it have played.
const (
	// finitePrefetchBufferDuration bounds each generation's read-ahead: 1 s
	// of stereo float64 frames, 768 kB at 48 kHz.
	finitePrefetchBufferDuration = time.Second
	// finitePrefetchResumeDuration is buffered before audio starts, or
	// resumes after FFmpeg ran dry, so a slow input does not alternate
	// rapidly between audio and silence. A gapless next track starts
	// without it (continueGapless).
	finitePrefetchResumeDuration = 250 * time.Millisecond
)

// readAhead starts this generation's reader. Call it once FFmpeg is
// started, and validated where its caller validates, before the generation is
// handed to the speaker.
func (f *ffmpegPipe) readAhead(sr beep.SampleRate) {
	// The reader owns its own view of the process, with its own error state:
	// a failure is published to f.state only when Stream reaches it.
	src := &ffmpegPipe{
		proc:   f.proc,
		reader: f.reader,
		pipe:   f.pipe,
		input:  f.input,
		state:  newPipeStreamState(0),
		f32:    f.f32,
		eager:  true,
	}
	f.ahead = newPrefetchStreamer(src, sr, finitePrefetchBufferDuration, finitePrefetchResumeDuration)
}

// streamAhead plays this generation's buffered frames. The position counts
// only the frames played, not the read-ahead or the silence.
func (f *ffmpegPipe) streamAhead(samples [][2]float64) (int, bool) {
	before := f.ahead.consumedFrames()
	n, ok := f.ahead.Stream(samples)
	f.state.pos.Add(f.ahead.consumedFrames() - before)
	if !ok {
		f.state.err.publish(f.ahead.Err())
	}
	return n, ok
}

// streamAvailableFromReader waits for one whole frame, then decodes every
// whole frame already read from FFmpeg, up to len(samples). The reader
// passes on what FFmpeg has written before it stalls, rather than holding it
// back until a whole block arrives.
func streamAvailableFromReader(reader *bufio.Reader, samples [][2]float64, bufp *[]byte, f32 bool, state *pipeStreamState) (int, bool) {
	if state.err.load() != nil {
		return 0, false
	}
	if len(samples) == 0 {
		return 0, true
	}
	fs := pcmFrameSize(f32)
	if _, err := reader.Peek(fs); err != nil {
		if err != io.EOF && err != io.ErrUnexpectedEOF {
			state.err.publish(err)
		}
		return 0, false
	}
	return streamFromReader(reader, samples[:min(len(samples), reader.Buffered()/fs)], bufp, f32, state)
}

// #330 F10 Option B: a generation queued as the gapless next track
// continues a recording that is already playing. Waiting there for the
// resume amount turns a seam the source is ready for into silence and a
// fade-in, whenever the preload came late or the next track is shorter than
// that amount and its FFmpeg has not exited yet. Such a generation starts on
// the frames it has read. Only a source with nothing more to give at the seam
// is silent there, and that silence is the prefetch's ordinary underflow:
// faded out and in, then resumed once the resume amount is buffered. A first
// decode or a seek still waits for the resume amount.

// gaplessContinuation is a decoder that can be told it continues the track
// before it. ddsonic (#330 F10)
type gaplessContinuation interface{ continueGapless() }

// continueGapless lets this generation start on what it has read, as long
// as it has not played yet.
func (f *ffmpegPipe) continueGapless() {
	if f.ahead == nil {
		return
	}
	p := f.ahead
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.consumed == 0 && !p.wasSilent {
		p.buffering = false
	}
}

// continueGaplessFrom tells tp's decoder, if it reads ahead, that it is
// queued as the gapless next track.
func continueGaplessFrom(tp *trackPipeline) {
	if d, ok := tp.decoder.(gaplessContinuation); ok {
		d.continueGapless()
	}
}
