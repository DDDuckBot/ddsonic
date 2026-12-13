package player

import (
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/gopxl/beep/v2"
)

// #330 F10 with F14 and F2: a finite FFmpeg decode that reads ahead ends
// with a pull that does not divide its output. The gapless stage ends the
// track on that short read and never pulls it again, so how the track ended
// must be known by then: the transition reports it against the outgoing
// track, once, and the next track starts clean. F14's short-read end
// (ffmpeg.go) is for a pipe read in the speaker's call; here the reader's
// end of output carries it, and the read-ahead returns a short count only
// after a clean end.
func TestFiniteFFmpegGaplessReportsHowTheTrackEndedOnce(t *testing.T) {
	for _, tc := range stalledFiniteDecoders {
		for _, failing := range []bool{false, true} {
			for _, pull := range []int{8, 5} { // 37 frames: neither divides
				t.Run(fmt.Sprintf("%s failing %v pull %d", tc.name, failing, pull), func(t *testing.T) {
					script := framesScript(stalledFrame, 37)
					if failing {
						script += "printf 'decode failed late\\n' >&2\nexit 9\n"
					}
					useScriptedFFmpeg(t, script)
					dec := tc.open(t).(generation)
					waitForReadAheadEnd(t, dec.current())

					p := startedGaplessPlayer()
					p.SetPlaybackGeneration(1)
					format := beep.Format{SampleRate: 100, NumChannels: 2, Precision: 2}
					if err := p.playPipelineForGeneration(&trackPipeline{decoder: dec, stream: dec, format: format, path: "/music/a.m4a"}, 1); err != nil {
						t.Fatal(err)
					}
					next := newFailingDecoder(0.25, 100)
					if err := p.preloadPipeline(failingPipeline("/music/b.flac", next)); err != nil {
						t.Fatal(err)
					}

					var out [][2]float64
					advances := 0
					for range 40 {
						out = append(out, pullGapless(p, pull)...)
						if p.GaplessAdvanced() {
							advances++
						}
					}
					if advances != 1 {
						t.Fatalf("the transition was reported %d times, want once", advances)
					}
					got := p.LastPlayed()
					if got.Path != "/music/a.m4a" || got.Elapsed != 370*time.Millisecond {
						t.Fatalf("LastPlayed() = %+v, want the outgoing track after its 37 frames", got)
					}
					if failing {
						if got.Err == nil || !strings.Contains(got.Err.Error(), "exit status 9") || !strings.Contains(got.Err.Error(), "decode failed late") {
							t.Fatalf("LastPlayed().Err = %v, want FFmpeg's exit and stderr", got.Err)
						}
					} else {
						if got.Err != nil {
							t.Fatalf("LastPlayed().Err = %v after a clean end", got.Err)
						}
						// A clean end is gapless: 37 frames, then the next
						// track with no silence.
						for i, s := range out[:60] {
							want := [2]float64{0.5, 0.5}
							if i >= 37 {
								want = [2]float64{0.25, 0.25}
							}
							if s != want {
								t.Fatalf("frame %d = %v, want %v", i, s, want)
							}
						}
					}
					if err := p.StreamErr(); err != nil {
						t.Fatalf("StreamErr() = %v, want the next track's (nil)", err)
					}
					p.suspended = true
					p.Stop()
				})
			}
		}
	}
}

// F14's short-read end stays on a pipe the speaker reads itself: a piped
// FFmpeg stream whose network prefetch is off plays straight into the
// gapless stage. Its last read is short, the stage never pulls it again,
// and the transition must already carry FFmpeg's failure, or a live
// stream's drop, against the outgoing track, once.
func TestFFmpegPipeStreamGaplessReportsItsEndOnTheShortRead(t *testing.T) {
	for _, tc := range []struct {
		name   string
		live   bool
		script string
		want   string
	}{
		{"failing", false, framesScript(stalledFrame, 7) + "printf 'decode failed late\\n' >&2\nexit 9\n", "exit status 9"},
		{"live drop", true, framesScript(stalledFrame, 7), "unexpected EOF"},
		{"clean", false, framesScript(stalledFrame, 7), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			useScriptedFFmpeg(t, tc.script)
			dec, format, err := decodeFFmpegPipeStream(io.NopCloser(strings.NewReader("")), beep.SampleRate(100), 16, tc.live)
			if err != nil {
				t.Fatal(err)
			}
			if err := dec.waitForAudioBytes(7*pcmFrameSize(false), time.Second); err != nil {
				t.Fatal(err)
			}
			p := startedGaplessPlayer()
			p.SetPlaybackGeneration(1)
			if err := p.playPipelineForGeneration(&trackPipeline{decoder: dec, stream: dec, format: format, path: "/radio/a"}, 1); err != nil {
				t.Fatal(err)
			}
			if err := p.preloadPipeline(failingPipeline("/music/b.flac", newFailingDecoder(0.25, 100))); err != nil {
				t.Fatal(err)
			}

			advances := 0
			for range 6 {
				pullGapless(p, 3) // 7 frames: the third read is short
				if p.GaplessAdvanced() {
					advances++
				}
			}
			if advances != 1 {
				t.Fatalf("the transition was reported %d times, want once", advances)
			}
			got := p.LastPlayed()
			if got.Elapsed != 70*time.Millisecond {
				t.Fatalf("LastPlayed().Elapsed = %v, want 70ms", got.Elapsed)
			}
			switch {
			case tc.want == "" && got.Err != nil:
				t.Fatalf("LastPlayed().Err = %v after a clean end", got.Err)
			case tc.want != "" && (got.Err == nil || !strings.Contains(got.Err.Error(), tc.want)):
				t.Fatalf("LastPlayed().Err = %v, want %q at the short read that ended the track", got.Err, tc.want)
			}
			if err := p.StreamErr(); err != nil {
				t.Fatalf("StreamErr() = %v, want the next track's (nil)", err)
			}
			p.suspended = true
			p.Stop()
		})
	}
}
