package player

import (
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gopxl/beep/v2"
)

// #330 F10: a finite FFmpeg decoder (the buffered nav spool and local files)
// reads FFmpeg's PCM away from the speaker, so a decoder that stops producing
// output cannot hold the speaker's lock and freeze the controls.
//
// The fixtures are POSIX shell stand-ins for FFmpeg that write a few s16le
// frames and then stall with their output still open, as an FFmpeg waiting
// on slow input does. Killing the stand-in ends the stall.

// controlDeadline bounds how long a control may take with the decoder
// stalled; a regression fails here instead of waiting out the stall.
const controlDeadline = time.Second

// stalledFrame is one s16le stereo frame of 0.5, 0.5.
const stalledFrame = `\000\100\000\100`

// useStalledFFmpeg puts a stand-in FFmpeg on PATH that writes frames frames
// and then stalls for 30 s with its output open. ffprobe reports 10 s.
func useStalledFFmpeg(t *testing.T, frames int) {
	t.Helper()
	useScriptedFFmpeg(t, framesScript(stalledFrame, frames)+"exec sleep 30\n")
}

// stalledFiniteDecoders opens each finite FFmpeg decoder over the stalled
// stand-in.
var stalledFiniteDecoders = []struct {
	name string
	open func(t *testing.T) beep.StreamSeekCloser
}{
	{"nav", func(t *testing.T) beep.StreamSeekCloser {
		nb := newCompletedTestNavBuffer(t, []byte("HEADpayload"))
		d, _, err := decodeNavFFmpeg(nb, beep.SampleRate(100), 16, 1000)
		if err != nil {
			t.Fatalf("decodeNavFFmpeg: %v", err)
		}
		return d
	}},
	{"local", func(t *testing.T) beep.StreamSeekCloser {
		d, _, err := decodeFFmpegLocal(filepath.Join(t.TempDir(), "track.m4a"), beep.SampleRate(100), 16)
		if err != nil {
			t.Fatalf("decodeFFmpegLocal: %v", err)
		}
		return d
	}},
}

// pullStalled plays dec through a control player until the speaker has had
// time to reach the stall. The returned stop ends the pulls; it interrupts
// the decoder first, so a speaker still held by the stall is released.
func pullStalled(t *testing.T, dec beep.StreamSeekCloser) (*Player, func()) {
	t.Helper()
	p := controlPlayer(dec)
	stop := make(chan struct{})
	pulling := speakerPulls(p, stop)
	time.Sleep(150 * time.Millisecond) // 8 frames at 100 Hz, then the stall
	var done bool
	return p, func() {
		if done {
			return
		}
		done = true
		if in, ok := dec.(interface{ interrupt() }); ok {
			in.interrupt()
		}
		close(stop)
		<-pulling
		_ = dec.Close()
	}
}

func TestFiniteFFmpegControlsAnswerWhileTheDecoderStalls(t *testing.T) {
	for _, tc := range stalledFiniteDecoders {
		t.Run(tc.name, func(t *testing.T) {
			useStalledFFmpeg(t, 8)
			p, stop := pullStalled(t, tc.open(t))
			defer stop()

			if !answersWithin(controlDeadline, p.TogglePause) {
				t.Fatal("Pause did not answer while FFmpeg stalled")
			}
			if !p.IsPaused() {
				t.Fatal("Pause did not pause")
			}
			if !answersWithin(controlDeadline, func() { _, _ = p.PositionAndDuration() }) {
				t.Fatal("the position tick did not answer while FFmpeg stalled")
			}
		})
	}

	// The negative control reproduces the old stall: the same stand-in read
	// in the speaker's call, as every FFmpeg pipe was read before, holds the
	// speaker's lock, and Pause waits for it.
	t.Run("pipe read in the speaker's call", func(t *testing.T) {
		useStalledFFmpeg(t, 8)
		dec, _, err := decodeFFmpegPipeStream(io.NopCloser(strings.NewReader("")), beep.SampleRate(100), 16, false)
		if err != nil {
			t.Fatal(err)
		}
		p, stop := pullStalled(t, dec)
		defer stop()
		if answersWithin(300*time.Millisecond, p.TogglePause) {
			t.Fatal("Pause answered over a stalled direct read: the check does not discriminate")
		}
	})
}

// seekFrame is one s16le stereo frame of 0.5, -0.5: the stand-in writes it
// after a seek, and stalledFrame (0.5, 0.5) before one. A fade from silence
// scales both channels alike, so the sign of the right channel tells them
// apart.
const seekFrame = `\000\100\000\300`

// useSeekingFFmpeg puts a stand-in FFmpeg on PATH that writes frames frames,
// of seekFrame when asked to seek (-ss) and of stalledFrame otherwise, and
// then stalls with its output open.
func useSeekingFFmpeg(t *testing.T, frames int) {
	t.Helper()
	useScriptedFFmpeg(t, `case " $* " in
*" -ss "*) `+framesScript(seekFrame, frames)+` exec sleep 30 ;;
esac
`+framesScript(stalledFrame, frames)+"exec sleep 30\n")
}

// playFrames streams dec as the speaker does until want frames of audio have
// played, failing on any frame that is neither silence nor of the wanted
// kind (the sign of its right channel), or after 2 s.
func playFrames(t *testing.T, dec beep.Streamer, want int, rightSign float64) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	buf := make([][2]float64, 4)
	played := 0
	for played < want {
		if time.Now().After(deadline) {
			t.Fatalf("played %d of %d frames in 2 s", played, want)
		}
		n, ok := dec.Stream(buf[:min(len(buf), want-played)])
		if !ok {
			t.Fatalf("stream ended after %d of %d frames", played, want)
		}
		for _, s := range buf[:n] {
			switch {
			case s == [2]float64{}:
			case s[1]*rightSign > 0:
				played++
			default:
				t.Fatalf("frame %v after %d played: not the expected generation", s, played)
			}
		}
	}
}

// generation exposes the read-ahead of a finite FFmpeg decoder.
type generation interface {
	beep.StreamSeekCloser
	current() *ffmpegPipe
}

func (s *navFFmpegStreamer) current() *ffmpegPipe   { return &s.ffmpegPipe }
func (s *localFFmpegStreamer) current() *ffmpegPipe { return &s.ffmpegPipe }

func TestFiniteFFmpegSeekRetiresTheOldGeneration(t *testing.T) {
	for _, tc := range stalledFiniteDecoders {
		t.Run(tc.name, func(t *testing.T) {
			useSeekingFFmpeg(t, 50)
			dec := tc.open(t).(generation)
			defer dec.Close()

			// The old generation has read all 50 frames ahead; 10 have played.
			waitForLiveSamples(t, dec.current().ahead, 50)
			playFrames(t, dec, 10, 1)
			if got := dec.Position(); got != 10 {
				t.Fatalf("Position = %d after 10 frames played, want 10 (not the read-ahead)", got)
			}
			old := dec.current().ahead
			oldProc := dec.current().proc
			if old == nil {
				t.Fatal("the decoder does not read ahead")
			}

			if err := dec.Seek(500); err != nil {
				t.Fatalf("Seek: %v", err)
			}
			select {
			case <-old.fillDone:
			default:
				t.Fatal("the old generation's reader still runs after the seek returned")
			}
			if oldProc.cmd.ProcessState == nil {
				t.Fatal("the old generation's FFmpeg was not reaped by the seek")
			}
			// Only the new generation's frames play: none of the old
			// generation's 40 buffered frames.
			waitForLiveSamples(t, dec.current().ahead, 50)
			playFrames(t, dec, 20, -1)
			if got := dec.Position(); got != 520 {
				t.Fatalf("Position = %d after the seek to 500 and 20 frames, want 520", got)
			}
			if err := dec.Err(); err != nil {
				t.Fatalf("Err = %v", err)
			}
		})
	}
}

// useScriptedFFmpeg puts a stand-in FFmpeg on PATH that runs body. ffprobe
// reports 10 s.
func useScriptedFFmpeg(t *testing.T, body string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX shell fixtures")
	}
	dir := t.TempDir()
	writeExecutable(t, filepath.Join(dir, "ffmpeg"), "#!/bin/sh\n"+body)
	writeExecutable(t, filepath.Join(dir, "ffprobe"), "#!/bin/sh\nprintf '10\\n'\n")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// framesScript writes n frames of frame.
func framesScript(frame string, n int) string {
	return "i=0; while [ $i -lt " + strconv.Itoa(n) + " ]; do printf '" + frame + "'; i=$((i + 1)); done\n"
}

// nextTrack is a preloaded next track of frames of 0.25.
type nextTrack struct{ started bool }

func (n *nextTrack) Stream(samples [][2]float64) (int, bool) {
	n.started = true
	for i := range samples {
		samples[i] = [2]float64{0.25, 0.25}
	}
	return len(samples), true
}
func (*nextTrack) Err() error { return nil }

func TestFiniteFFmpegUnderflowIsSilenceNotTheEnd(t *testing.T) {
	for _, tc := range stalledFiniteDecoders {
		t.Run(tc.name, func(t *testing.T) {
			// 30 frames, FFmpeg dry for 0.4 s, 30 more, then a clean end.
			useScriptedFFmpeg(t, framesScript(stalledFrame, 30)+"sleep 0.4\n"+framesScript(stalledFrame, 30))
			dec := tc.open(t)
			defer dec.Close()
			g := &gaplessStreamer{}
			g.Replace(dec)
			next := &nextTrack{}
			g.SetNext(next)

			buf := make([][2]float64, 8)
			deadline := time.Now().Add(3 * time.Second)
			var played, silentAfterAudio int
			for !next.started {
				if time.Now().After(deadline) {
					t.Fatalf("the track did not end in 3 s: %d frames played", played)
				}
				before := dec.Position()
				g.Stream(buf)
				if g.Drained() {
					t.Fatal("the gapless stream drained during the track")
				}
				played += dec.Position() - before
				for _, s := range buf {
					if s == [2]float64{} && played > 0 && played < 60 {
						silentAfterAudio++
					}
				}
				if next.started && played != 60 {
					t.Fatalf("the next track started after %d of 60 frames: a false end", played)
				}
				time.Sleep(time.Millisecond)
			}
			if silentAfterAudio == 0 {
				t.Error("no silence played while FFmpeg was dry")
			}
			if err := dec.Err(); err != nil {
				t.Errorf("Err = %v after a clean end", err)
			}
			// The end is gapless: the last read of the track was short, and
			// the next track filled the rest of it.
			if buf[len(buf)-1] != [2]float64{0.25, 0.25} {
				t.Errorf("last sample %v, want the next track's", buf[len(buf)-1])
			}
		})
	}
}

func TestFiniteFFmpegErrorFollowsItsAudioAndASeekRestarts(t *testing.T) {
	for _, tc := range stalledFiniteDecoders {
		t.Run(tc.name, func(t *testing.T) {
			// The first decode writes 40 frames and fails; the seek's
			// replacement writes good frames and stalls.
			useScriptedFFmpeg(t, `case " $* " in
*" -ss "*) `+framesScript(seekFrame, 40)+` exec sleep 30 ;;
esac
`+framesScript(stalledFrame, 40)+`printf 'decode failed late\n' >&2
exit 9
`)
			dec := tc.open(t).(generation)
			defer dec.Close()
			first := dec.current().ahead
			waitForReadAheadEnd(t, dec.current())
			if err := dec.Err(); err != nil {
				t.Fatalf("Err = %v before the frames decoded ahead of it played", err)
			}
			playFrames(t, dec, 20, 1)
			if err := dec.Err(); err != nil {
				t.Fatalf("Err = %v with 20 frames still to play", err)
			}
			playFrames(t, dec, 20, 1)
			if n, ok := dec.Stream(make([][2]float64, 4)); n != 0 || ok {
				t.Fatalf("Stream after the failure = (%d, %v), want (0, false)", n, ok)
			}
			if err := dec.Err(); err == nil || !strings.Contains(err.Error(), "exit status 9") || !strings.Contains(err.Error(), "decode failed late") {
				t.Fatalf("Err = %v, want FFmpeg's exit and stderr", err)
			}

			// A seek restarts the failed track: a new generation, clear of
			// the old error, at the new position.
			if err := dec.Seek(300); err != nil {
				t.Fatalf("Seek after the failure: %v", err)
			}
			if err := dec.Err(); err != nil {
				t.Fatalf("Err = %v after the restart", err)
			}
			waitForLiveSamples(t, dec.current().ahead, 40)
			playFrames(t, dec, 10, -1)
			if got := dec.Position(); got != 310 {
				t.Fatalf("Position = %d, want 310", got)
			}
			select {
			case <-first.fillDone:
			default:
				t.Fatal("the failed generation's reader still runs")
			}
		})
	}
}

func TestFiniteFFmpegStopAndSkipAnswerWhileTheDecoderStalls(t *testing.T) {
	for _, tc := range stalledFiniteDecoders {
		for _, action := range []string{"Stop", "skip"} {
			t.Run(tc.name+"/"+action, func(t *testing.T) {
				useSeekDevice(t)
				useStalledFFmpeg(t, 8)
				dec := tc.open(t).(generation)
				ahead, proc := dec.current().ahead, dec.current().proc
				p, stop := pullStalled(t, dec)
				defer stop()

				act := p.Stop
				if action == "skip" {
					act = func() {
						next := &trackPipeline{decoder: newPlaybackTestDecoder(), format: beep.Format{SampleRate: 100, NumChannels: 2, Precision: 2}}
						next.stream = next.decoder
						if err := p.playPipeline(next); err != nil {
							t.Errorf("playPipeline: %v", err)
						}
					}
				}
				if !answersWithin(controlDeadline, act) {
					t.Fatalf("%s did not answer while FFmpeg stalled", action)
				}
				// The stalled track is closed: its reader has exited and
				// FFmpeg is reaped, by Stop before it returns, and by a skip
				// in the background.
				if action == "Stop" {
					select {
					case <-ahead.fillDone:
					default:
						t.Fatal("the stalled track's reader still runs after Stop returned")
					}
				}
				select {
				case <-ahead.fillDone:
				case <-time.After(controlDeadline):
					t.Fatal("the stalled track's reader still runs")
				}
				if !answersWithin(controlDeadline, func() { _ = proc.wait() }) {
					t.Fatal("the stalled track's FFmpeg was not reaped")
				}
			})
		}
	}
}

func TestFiniteFFmpegPlayerSeeksAccumulateWhileTheDecoderStalls(t *testing.T) {
	for _, tc := range stalledFiniteDecoders {
		t.Run(tc.name, func(t *testing.T) {
			argsPath := filepath.Join(t.TempDir(), "args")
			t.Setenv("FFMPEG_ARGS", argsPath)
			useScriptedFFmpeg(t, `case " $* " in
*" -ss "*) printf '%s\n' "$*" >> "$FFMPEG_ARGS" ;;
esac
`+framesScript(stalledFrame, 8)+"exec sleep 30\n")
			dec := tc.open(t).(generation)
			p, stop := pullStalled(t, dec)
			defer stop()
			if !answersWithin(controlDeadline, p.TogglePause) {
				t.Fatal("Pause did not answer while FFmpeg stalled")
			}
			// The control player's device is already suspended, and the
			// speaker pulls on: silence the chain, as a pause does when the
			// device cannot suspend, so nothing plays between the seeks.
			speaker.Lock()
			p.ctrl.Paused = true
			speaker.Unlock()
			played := dec.Position()

			for _, d := range []time.Duration{2 * time.Second, time.Second} {
				ahead := dec.current().ahead
				var err error
				if !answersWithin(controlDeadline, func() { err = p.Seek(d) }) {
					t.Fatalf("Seek(%v) did not answer while FFmpeg stalled", d)
				}
				if err != nil {
					t.Fatalf("Seek(%v): %v", d, err)
				}
				select {
				case <-ahead.fillDone:
				default:
					t.Fatalf("the generation before Seek(%v) still reads after it returned", d)
				}
			}
			// Paused, nothing plays between the seeks: each starts from the
			// frames played, not from what was read ahead.
			args, err := os.ReadFile(argsPath)
			if err != nil {
				t.Fatal(err)
			}
			want := []string{
				"-ss " + strconv.FormatFloat(float64(played+200)/100, 'f', 3, 64),
				"-ss " + strconv.FormatFloat(float64(played+300)/100, 'f', 3, 64),
			}
			lines := strings.Split(strings.TrimSpace(string(args)), "\n")
			if len(lines) != 2 || !strings.Contains(lines[0], want[0]+" ") || !strings.Contains(lines[1], want[1]+" ") {
				t.Fatalf("seek invocations %q, want %q", lines, want)
			}
			if got := dec.Position(); got != played+300 {
				t.Fatalf("Position = %d, want %d", got, played+300)
			}
		})
	}
}

// endedSource ends at once.
type endedSource struct{}

func (endedSource) Stream([][2]float64) (int, bool) { return 0, false }
func (endedSource) Err() error                      { return nil }

// BenchmarkFinitePrefetchMemory measures what one finite generation's
// read-ahead allocates: its buffer and its reader's working block. A seek
// holds two generations briefly, and a preloaded next track one more.
func BenchmarkFinitePrefetchMemory(b *testing.B) {
	for _, sr := range []beep.SampleRate{44100, 48000, 96000, 192000} {
		b.Run(strconv.Itoa(int(sr)), func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				p := newPrefetchStreamer(endedSource{}, sr, finitePrefetchBufferDuration, finitePrefetchResumeDuration)
				p.Wait()
			}
		})
	}
}

// The player interrupts the playing decoder before it takes the speaker's
// lock for a seek, a skip or Stop, to release a speaker waiting on FFmpeg.
// The speaker never waits on a generation read ahead, and it may read once
// more before the lock is taken: that read must find the track still playing,
// not ended by the interruption.
func TestFiniteFFmpegInterruptDoesNotEndTheTrack(t *testing.T) {
	for _, tc := range stalledFiniteDecoders {
		t.Run(tc.name, func(t *testing.T) {
			useStalledFFmpeg(t, 8)
			dec := tc.open(t).(generation)
			defer dec.Close()
			waitForLiveSamples(t, dec.current().ahead, 8)
			buf := make([][2]float64, 16)

			dec.(interface{ interrupt() }).interrupt()
			time.Sleep(100 * time.Millisecond)
			for range 3 {
				if n, ok := dec.Stream(buf); n != len(buf) || !ok {
					t.Fatalf("Stream after the interruption = (%d, %v), want the track still playing", n, ok)
				}
			}
			if err := dec.Err(); err != nil {
				t.Fatalf("Err = %v after the interruption", err)
			}
		})
	}
}
