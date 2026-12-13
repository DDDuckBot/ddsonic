package player

import (
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// #330 F10 Option B: the seam checks of gapless_seam_ddsonic_test.go with
// the actual FFmpeg and ffprobe on PATH, for qualification on a host that
// has them. It is skipped unless DDSONIC_REAL_FFMPEG=1:
//
//	DDSONIC_REAL_FFMPEG=1 go test -count=3 -run 'TestRealFFmpeg' -v ./player/
//
// One continuous 48 kHz s16 signal is sliced at nonzero seams into
// exact-frame WAV recordings and, encoded by FFmpeg, FLAC recordings. FFmpeg
// decodes them to f32le at 48 kHz, which carries every s16 value exactly, so
// the speaker must receive the recording bit for bit apart from the start's
// own preroll and fade-in. It measures PCM, not what a device or a listener
// would hear.

func requireRealFFmpeg(t *testing.T) {
	t.Helper()
	if os.Getenv("DDSONIC_REAL_FFMPEG") != "1" {
		t.Skip("set DDSONIC_REAL_FFMPEG=1 to qualify with the installed FFmpeg")
	}
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Fatalf("DDSONIC_REAL_FFMPEG=1 but %s is not on PATH", tool)
		}
	}
}

// writeSeamWAV writes frames as a 48 kHz stereo s16 WAV recording.
func writeSeamWAV(t *testing.T, path string, frames [][2]float64) {
	t.Helper()
	data := make([]byte, len(frames)*4)
	for i, f := range frames {
		binary.LittleEndian.PutUint16(data[i*4:], uint16(int16(f[0]*32768)))
		binary.LittleEndian.PutUint16(data[i*4+2:], uint16(int16(f[1]*32768)))
	}
	h := make([]byte, 44)
	copy(h, "RIFF")
	binary.LittleEndian.PutUint32(h[4:], uint32(36+len(data)))
	copy(h[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(h[16:], 16)
	binary.LittleEndian.PutUint16(h[20:], 1) // PCM
	binary.LittleEndian.PutUint16(h[22:], 2)
	binary.LittleEndian.PutUint32(h[24:], uint32(seamRate))
	binary.LittleEndian.PutUint32(h[28:], uint32(seamRate)*4)
	binary.LittleEndian.PutUint16(h[32:], 4)
	binary.LittleEndian.PutUint16(h[34:], 16)
	copy(h[36:], "data")
	binary.LittleEndian.PutUint32(h[40:], uint32(len(data)))
	if err := os.WriteFile(path, append(h, data...), 0o600); err != nil {
		t.Fatal(err)
	}
}

// realRecordings slices want into recordings of lens frames in codec.
func realRecordings(t *testing.T, codec string, want [][2]float64, lens []int) []string {
	t.Helper()
	dir := t.TempDir()
	paths := make([]string, len(lens))
	at := 0
	for k, n := range lens {
		wav := filepath.Join(dir, fmt.Sprintf("t%d.wav", k))
		writeSeamWAV(t, wav, want[at:at+n])
		at += n
		paths[k] = wav
		if codec == "flac" {
			paths[k] = filepath.Join(dir, fmt.Sprintf("t%d.flac", k))
			if out, err := exec.Command("ffmpeg", "-v", "error", "-y", "-i", wav, "-c:a", "flac", paths[k]).CombinedOutput(); err != nil {
				t.Fatalf("encode FLAC: %v: %s", err, out)
			}
		}
	}
	return paths
}

// TestRealFFmpegGaplessSeam checks that ready and late-preloaded seams,
// recorded silence and a short track play as recorded. Expected: every
// subtest passes; each logs its start's readiness and preroll and its
// report, with inserted silence only after the last track's end.
func TestRealFFmpegGaplessSeam(t *testing.T) {
	requireRealFFmpeg(t)
	const lenA, lenLong, lenShort = 24000, 72000, 3840
	for _, codec := range []string{"wav", "flac"} {
		for _, tc := range []struct {
			name   string
			lens   []int
			lateBy []int
		}{
			{"ready", []int{lenA, lenLong, lenShort}, nil},
			{"preloaded 100 ms before the seam", []int{lenA, lenLong}, []int{4800}},
			{"preloaded 50 ms before the seam", []int{lenA, lenLong}, []int{2400}},
			{"short track preloaded 50 ms before its seam", []int{lenA, lenShort, lenA}, []int{0, 2400}},
		} {
			t.Run(codec+"/"+tc.name, func(t *testing.T) {
				total := 0
				for _, n := range tc.lens {
					total += n
				}
				// Recorded silence just after the first seam and at the end
				// of the second track.
				want := seamSignal(total, [2]int{lenA + 480, lenA + 1440}, [2]int{lenA + tc.lens[1] - 960, lenA + tc.lens[1] - 480})
				playSeam(t, want, realRecordings(t, codec, want, tc.lens), tc.lens, tc.lateBy, nil)
			})
		}
	}
}

// TestRealFFmpegStartSeekAndExit reports how long FFmpeg takes to start, to
// be ready, to seek and to exit after its last frame, and checks that a seek
// plays the recording from its target with the position counting only the
// frames played. Expected: it passes and logs the times; an exit time near
// the remaining read-ahead (up to 1 s) would put a silent seam at the end of
// a track (see the outgoing case in gapless_seam_ddsonic_test.go).
func TestRealFFmpegStartSeekAndExit(t *testing.T) {
	requireRealFFmpeg(t)
	const length, seekTo = 96000, 48000
	for _, codec := range []string{"wav", "flac"} {
		t.Run(codec, func(t *testing.T) {
			want := seamSignal(length, [2]int{seekTo + 2000, seekTo + 2500})
			path := realRecordings(t, codec, want, []int{length})[0]

			opened := time.Now()
			dec := openSeamTrack(t, path)
			defer dec.Close()
			openTook := time.Since(opened)
			// The speaker pulls from the moment the decode opens, as a start
			// does: the preroll is the silence it receives first.
			s := startSeamSpeaker(dec)
			readyTook := readiness(t, dec, opened)
			if got := dec.Len(); got != length {
				t.Errorf("Len = %d, want %d", got, length)
			}

			// Seek, prepared off the speaker's lock as Player.Seek does,
			// then play to the end.
			s.waitFor(t, "the track to play", func() bool { return dec.Position() >= 12000 })
			prepareStarted := time.Now()
			prepared, err := dec.prepareSeek(seekTo)
			if err != nil {
				t.Fatalf("prepareSeek: %v", err)
			}
			prepareTook := time.Since(prepareStarted)
			speaker.Lock()
			dec.applyPreparedSeek(prepared)
			s.mu.Lock()
			seekAt, seekPull := len(s.out), len(s.pullEnd)
			s.mu.Unlock()
			speaker.Unlock()

			// The new generation holds the rest of the track (1 s): time
			// its exit after its last frame.
			p := dec.ahead
			var lastFrame, ended time.Time
			exitNote := "not seen"
			deadline := time.Now().Add(10 * time.Second)
			for ended.IsZero() && time.Now().Before(deadline) {
				p.mu.Lock()
				all := int(p.consumed)+p.availableToReadLocked() == length-seekTo
				done := p.done
				p.mu.Unlock()
				if all && lastFrame.IsZero() {
					lastFrame = time.Now()
				}
				if done {
					ended = time.Now()
				}
				time.Sleep(50 * time.Microsecond)
			}
			if !lastFrame.IsZero() && !ended.IsZero() {
				exitNote = ended.Sub(lastFrame).String()
			}
			s.finish(t)

			s.mu.Lock()
			defer s.mu.Unlock()
			before := alignSeam(s.out[:seekAt], want)
			if inserted, altered := afterStart(before, length); before.unexplained > 0 || inserted > 0 || len(altered) > 0 {
				t.Errorf("after the start: %v", before)
			}
			after := alignSeam(s.out[seekAt:], want[seekTo:])
			inserted, altered := afterStart(after, length-seekTo)
			if after.unexplained > 0 || inserted > 0 || len(altered) > 0 || after.played != length-seekTo {
				t.Errorf("after the seek: %v", after)
			}
			for k := seekPull; k < len(s.pullEnd); k++ {
				if got, played := s.posAfter[k], seekTo+after.consumed[s.pullEnd[k]-seekAt]; got != played {
					t.Fatalf("after pull %d Position = %d, want %d", k, got, played)
				}
			}
			t.Logf("start: open %v, ready %v, preroll %s, %d frames faded in; seek: prepare %v, preroll %s, %d frames faded in; exit after the last frame %s",
				openTook.Round(time.Millisecond), readyTook.Round(time.Millisecond), seamMs(before.lead), len(before.altered),
				prepareTook.Round(time.Millisecond),
				seamMs(after.lead), len(after.altered), exitNote)
		})
	}
}
