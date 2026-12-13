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
//
// TestRealFFmpegGaplessSeam and TestRealFFmpegControlledLateSeam are PCM
// tests: any silence or fade at a seam fails them. The controlled late seam
// does not depend on the host's speed: a wrapper around FFmpeg holds back all
// but the first decoded frames of the next track, and the test pulls the
// speaker by hand once the decoders hold what each pull needs.
// TestRealFFmpegLatePreloadProbe preloads late by the wall clock instead, as
// the UI can, and reports a decoder not ready at its seam apart from a seam
// that altered PCM it had ready; only the latter fails it.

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

// TestRealFFmpegGaplessSeam checks that ready seams, recorded silence and a
// short track play as recorded. Each next track is preloaded as soon as the
// track before it plays. Expected: every subtest passes; each logs its
// start's readiness and preroll and its report, with inserted silence only
// after the last track's end.
func TestRealFFmpegGaplessSeam(t *testing.T) {
	requireRealFFmpeg(t)
	const lenA, lenLong, lenShort = 24000, 72000, 3840
	for _, codec := range []string{"wav", "flac"} {
		t.Run(codec+"/ready", func(t *testing.T) {
			lens := []int{lenA, lenLong, lenShort}
			// Recorded silence just after the first seam and at the end of
			// the second track.
			want := seamSignal(lenA+lenLong+lenShort, [2]int{lenA + 480, lenA + 1440}, [2]int{lenA + lenLong - 960, lenA + lenLong - 480})
			playSeam(t, want, realRecordings(t, codec, want, lens), lens, nil, nil)
		})
	}
}

// useHeldFFmpeg puts a wrapper named ffmpeg ahead of the installed one. For
// an input with a .hold file beside it, the wrapper runs the installed FFmpeg
// to the end, writes the first .hold bytes of its output, holds the rest
// until a .go file appears, then writes it and exits with FFmpeg's status.
// Every other call runs the installed FFmpeg directly.
func useHeldFFmpeg(t *testing.T) {
	t.Helper()
	real, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	writeExecutable(t, filepath.Join(dir, "ffmpeg"), `#!/bin/sh
in=; prev=
for a do
  case $prev in -i) in=$a ;; esac
  prev=$a
done
[ -e "$in.hold" ] || exec "$HELD_FFMPEG_REAL" "$@"
"$HELD_FFMPEG_REAL" "$@" > "$in.decoded" || exit $?
held=$(cat "$in.hold")
head -c "$held" "$in.decoded"
while [ ! -e "$in.go" ]; do sleep 0.002; done
tail -c +$((held + 1)) "$in.decoded"
`)
	t.Setenv("HELD_FFMPEG_REAL", real)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// availableOf is what d's read-ahead holds and has not played.
func availableOf(d *localFFmpegStreamer) (int, bool) {
	d.ahead.mu.Lock()
	defer d.ahead.mu.Unlock()
	return d.ahead.availableToReadLocked(), d.ahead.done
}

// awaitAvailable waits until d holds at least n unplayed frames, or all it
// will have. A decoder that does not get there in 10 s has failed.
func awaitAvailable(t *testing.T, d *localFFmpegStreamer, n int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		if got, done := availableOf(d); got >= n || done {
			return
		}
		if time.Now().After(deadline) {
			got, _ := availableOf(d)
			t.Fatalf("FFmpeg decoded %d of the %d frames needed in 10 s", got, n)
		}
		time.Sleep(100 * time.Microsecond)
	}
}

// TestRealFFmpegControlledLateSeam is the late preload made deterministic.
// The next track's FFmpeg has decoded only its first 512 frames, short of the
// 250 ms resume amount, when the seam is pulled: the speaker must play them
// at once, continuing the recording. The test pulls the speaker by hand and
// each pull waits until the decoders hold what it needs, so neither the
// host's speed nor the scheduler decides the result. Expected: it passes;
// the seam pull is the recording's last 6 frames of A and first 250 of B,
// B's position is 250, and the whole output is the recording with no silence
// or fade after the start.
func TestRealFFmpegControlledLateSeam(t *testing.T) {
	requireRealFFmpeg(t)
	const (
		lenA, lenB = 24000, 72000
		held       = 512 // frames of B decoded before the seam
		tailA      = 6   // frames of A left for the seam pull
		seamB      = 250 // frames of B the seam pull takes
	)
	for _, codec := range []string{"wav", "flac"} {
		t.Run(codec, func(t *testing.T) {
			// Recorded silence before the seam and within the seam pull.
			want := seamSignal(lenA+lenB, [2]int{lenA - 2000, lenA - 1500}, [2]int{lenA + 100, lenA + 180})
			paths := realRecordings(t, codec, want, []int{lenA, lenB})
			useHeldFFmpeg(t)
			if err := os.WriteFile(paths[1]+".hold", fmt.Appendf(nil, "%d", held*8), 0o600); err != nil {
				t.Fatal(err)
			}

			a := openSeamTrack(t, paths[0])
			defer a.Close()
			awaitAvailable(t, a, a.ahead.resumeAt)
			p := seamPlayer(a)
			b := openSeamTrack(t, paths[1])
			defer b.Close()
			if err := p.preloadPipeline(seamPipeline(b)); err != nil {
				t.Fatal(err)
			}
			awaitAvailable(t, b, held)
			if got, done := availableOf(b); got != held || done || held >= b.ahead.resumeAt {
				t.Fatalf("B holds %d frames (done %v) before the seam, want %d, fewer than the resume amount %d", got, done, held, b.ahead.resumeAt)
			}

			var out [][2]float64
			var posAfter, pullEnd []int
			pull := func(n int) {
				buf := make([][2]float64, n)
				speaker.Lock()
				p.ctrl.Stream(buf)
				pos := a.Position() + b.Position()
				speaker.Unlock()
				out = append(out, buf...)
				pullEnd = append(pullEnd, len(out))
				posAfter = append(posAfter, pos)
			}
			for left := lenA - a.Position(); left > tailA; left = lenA - a.Position() {
				n := min(seamPull, left-tailA)
				awaitAvailable(t, a, n)
				pull(n)
			}
			// A clean end needs FFmpeg's exit: wait for it, so the seam is
			// not an outgoing exit still pending.
			awaitAvailable(t, a, lenA+1)
			if _, done := availableOf(a); !done {
				t.Fatal("A's FFmpeg did not end in 10 s")
			}
			seamAt := len(out)
			pull(tailA + seamB)
			if got := out[seamAt:]; !seamFramesEqual(got, want[lenA-tailA:lenA+seamB]) {
				t.Fatalf("the seam pull is not the recording: %v", alignSeam(got, want[lenA-tailA:lenA+seamB]))
			}
			if got := b.Position(); got != seamB {
				t.Fatalf("B's position after the seam = %d, want %d", got, seamB)
			}

			if err := os.WriteFile(paths[1]+".go", nil, 0o600); err != nil {
				t.Fatal(err)
			}
			for b.Position() < lenB {
				n := min(seamPull, lenB-b.Position())
				awaitAvailable(t, b, n)
				pull(n)
			}
			r := alignSeam(out, want)
			if r.lead != 0 || r.unexplained != 0 || r.insertedFrames() != 0 || len(r.altered) != 0 || r.played != len(want) {
				t.Errorf("the output is not the recording: %v", r)
			}
			for k, end := range pullEnd {
				if posAfter[k] != r.consumed[end] {
					t.Fatalf("after pull %d the decoders reported %d frames played, the speaker received %d", k, posAfter[k], r.consumed[end])
				}
			}
			if err := b.Err(); err != nil {
				t.Errorf("B: %v", err)
			}
			t.Logf("B held %d of %d frames (resume amount %d) at the seam; seam pull exact, B position %d; whole output: %v",
				held, lenB, b.ahead.resumeAt, seamB, r)
		})
	}
}

func seamFramesEqual(a, b [][2]float64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestRealFFmpegLatePreloadProbe preloads the next track by the wall clock,
// 100 ms and 50 ms before the seam, as the UI can when it arms a preload late.
// Whether FFmpeg has decoded anything by then depends on the host. Silence in
// the output is classified by what the decoder had decoded before the pull
// that produced it: a decoder not ready, or a preload that was ready only
// after the track ended, is a reported observation; silence or a fade where
// the decoder had the frames is a PCM discontinuity and fails the test.
// Expected: it passes and logs, per trial, the frames ready at the seam and
// any decoder-unready gap.
func TestRealFFmpegLatePreloadProbe(t *testing.T) {
	requireRealFFmpeg(t)
	const lenA, lenLong, lenShort = 24000, 72000, 3840
	unready := 0
	for _, codec := range []string{"wav", "flac"} {
		for _, tc := range []struct {
			name   string
			lens   []int
			lateBy []int
		}{
			{"preloaded 100 ms before the seam", []int{lenA, lenLong}, []int{4800}},
			{"preloaded 50 ms before the seam", []int{lenA, lenLong}, []int{2400}},
			{"short track preloaded 50 ms before its seam", []int{lenA, lenShort, lenA}, []int{0, 2400}},
		} {
			t.Run(codec+"/"+tc.name, func(t *testing.T) {
				total := 0
				for _, n := range tc.lens {
					total += n
				}
				want := seamSignal(total, [2]int{lenA + 480, lenA + 1440})
				unready += probeSeam(t, want, realRecordings(t, codec, want, tc.lens), tc.lens, tc.lateBy)
			})
		}
	}
	t.Logf("decoder-unready observations: %d", unready)
}

// probeSeam plays paths as playSeam does and returns the number of
// decoder-unready observations; it fails only on a PCM discontinuity where
// the decoder had the frames.
func probeSeam(t *testing.T, want [][2]float64, paths []string, lens, lateBy []int) int {
	t.Helper()
	first := openSeamTrack(t, paths[0])
	readiness(t, first, time.Now())
	s := startSeamSpeaker(first)
	starts := []int{0}
	for k := 1; k < len(paths); k++ {
		starts = append(starts, starts[k-1]+lens[k-1])
		late := 0
		if k-1 < len(lateBy) {
			late = lateBy[k-1]
		}
		cur := s.decs[k-1]
		s.waitFor(t, fmt.Sprintf("track %d to play", k-1), func() bool {
			return cur.Position() > 0 && (late == 0 || cur.Position() >= lens[k-1]-late)
		})
		s.preload(t, openSeamTrack(t, paths[k]))
		speaker.Lock()
		drained := s.p.gapless.Drained()
		speaker.Unlock()
		if drained {
			close(s.stop)
			<-s.done
			for _, d := range s.decs {
				_ = d.Close()
			}
			t.Logf("decoder unready: track %d was ready only after track %d had ended; no gapless transition", k, k-1)
			return 1
		}
	}
	s.finish(t)

	s.mu.Lock()
	defer s.mu.Unlock()
	r := alignSeam(s.out, want)
	if r.unexplained > 0 || r.played != len(want) {
		t.Errorf("the output is not the recording: %v", r)
	}
	for k, end := range s.pullEnd {
		if s.posAfter[k] != r.consumed[end] {
			t.Errorf("after pull %d the decoders reported %d frames played, the speaker received %d", k, s.posAfter[k], r.consumed[end])
			break
		}
	}
	// What each next track had decoded before the pull that reached its
	// seam.
	for k := 1; k < len(lens); k++ {
		for j, end := range s.pullEnd {
			if r.consumed[end] >= starts[k] {
				t.Logf("track %d: %d frames decoded before its seam pull (resume amount %d)", k, s.readyBefore[j][k].decoded, first.ahead.resumeAt)
				break
			}
		}
	}
	observed := 0
	unreadyGaps := map[int]bool{}
	for i, f := range r.inserted {
		if i == 0 || i >= len(want) {
			continue
		}
		pull := 0
		for pull < len(s.pullEnd) && s.pullEnd[pull] <= r.gapOut[i] {
			pull++
		}
		k := 0
		for k+1 < len(starts) && starts[k+1] <= i {
			k++
		}
		var ready decoderReady
		if pull < len(s.readyBefore) && k < len(s.readyBefore[pull]) {
			ready = s.readyBefore[pull][k]
		}
		if ready.decoded <= i-starts[k] && !ready.done {
			observed++
			unreadyGaps[i] = true
			t.Logf("decoder unready: %s of silence before recording frame %d (track %d frame %d); it had decoded %d frames",
				seamMs(f), i, k, i-starts[k], ready.decoded)
			continue
		}
		t.Errorf("PCM discontinuity: %s of silence before recording frame %d (track %d frame %d), with %d frames decoded",
			seamMs(f), i, k, i-starts[k], ready.decoded)
	}
next:
	for _, i := range r.altered {
		if i < livePrefetchFadeSamples {
			continue // the start's fade-in
		}
		for g := range unreadyGaps {
			if i >= g-livePrefetchFadeSamples && i < g+livePrefetchFadeSamples {
				continue next
			}
		}
		t.Errorf("PCM discontinuity: recording frame %d faded away from any decoder-unready gap", i)
		break
	}
	t.Logf("%s", r)
	return observed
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
