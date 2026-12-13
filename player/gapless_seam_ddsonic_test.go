package player

import (
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/gopxl/beep/v2"
)

// #330 F10 Option B: a gapless transition between two finite FFmpeg decodes
// that read ahead must play the recording as it is: no silence and no fade
// the recording does not have, its own recorded silence intact, and a
// position that counts only the frames played.
//
// One continuous synthetic signal is sliced at a nonzero seam into exact-frame
// recordings. POSIX shell stand-ins for FFmpeg write each slice as f32le, all
// at once or on a controlled schedule. A speaker goroutine pulls the real
// Player chain under the speaker's lock, paced in real time, while the test
// preloads the next track through the Player, as the UI does. alignSeam then
// compares what the speaker received with the recording, frame by frame.
//
// gapless_seam_real_ffmpeg_ddsonic_test.go repeats the transition with the
// actual FFmpeg, when it is installed and asked for.

const (
	seamRate = beep.SampleRate(48000)
	seamPull = 512 // frames per speaker pull, 10.7 ms
)

// seamSignal is one continuous recording: every frame nonzero on both
// channels and distinct from its neighbours, except the recorded silence
// spans. Every value is exactly representable as f32.
func seamSignal(frames int, silences ...[2]int) [][2]float64 {
	s := make([][2]float64, frames)
	for i := range s {
		s[i] = [2]float64{
			float64(1+(i*7919)%30011) / 32768,
			-float64(1+(i*104729)%29989) / 32768,
		}
	}
	for _, sp := range silences {
		clear(s[sp[0]:sp[1]])
	}
	return s
}

func f32lePCM(frames [][2]float64) []byte {
	b := make([]byte, len(frames)*8)
	for i, f := range frames {
		binary.LittleEndian.PutUint32(b[i*8:], math.Float32bits(float32(f[0])))
		binary.LittleEndian.PutUint32(b[i*8+4:], math.Float32bits(float32(f[1])))
	}
	return b
}

// Stand-in plans. Each runs in the stand-in with $in the track's path and
// $skip the byte offset of its -ss.
const (
	// planNow writes the track at once, from $skip.
	planNow = `tail -c +$((skip + 1)) "$in.pcm"` + "\n"
)

// planHeld writes the first frames frames, then holds the rest until the
// test releases the track at its seam (playSeam), and writes it after d.
// It is a next track preloaded in time but read only that far by the seam:
// a late preload, or a source slower than its read-ahead.
func planHeld(frames int, d time.Duration) string {
	return fmt.Sprintf("head -c %d \"$in.pcm\"\nwhile [ ! -e \"$in.go\" ]; do sleep 0.002; done\nsleep %.3f\ntail -c +%d \"$in.pcm\"\n",
		frames*8, d.Seconds(), frames*8+1)
}

// planExitHeld writes the whole track and closes its output, but exits
// only once the test releases it at its seam, and after d.
func planExitHeld(d time.Duration) string {
	return fmt.Sprintf("cat \"$in.pcm\"; exec >&-\nwhile [ ! -e \"$in.go\" ]; do sleep 0.002; done\nsleep %.3f\n", d.Seconds())
}

// useSeamFFmpeg puts stand-ins for FFmpeg and ffprobe on PATH that run each
// track's plan and report its exact duration.
func useSeamFFmpeg(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX shell fixtures")
	}
	dir := t.TempDir()
	writeExecutable(t, filepath.Join(dir, "ffmpeg"), `#!/bin/sh
in=; ss=0; prev=
for a do
  case $prev in -i) in=$a ;; -ss) ss=$a ;; esac
  prev=$a
done
skip=$(awk -v s="$ss" 'BEGIN { printf "%d", s * 48000 + 0.5 }')
skip=$((skip * 8))
. "$in.plan"
`)
	writeExecutable(t, filepath.Join(dir, "ffprobe"), "#!/bin/sh\nfor a do in=$a; done\ncat \"$in.dur\"\n")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// writeSeamTrack writes frames as a track the stand-in plays by plan.
func writeSeamTrack(t *testing.T, dir, name string, frames [][2]float64, plan string) string {
	t.Helper()
	path := filepath.Join(dir, name+".m4a")
	for suffix, body := range map[string][]byte{
		"":      nil,
		".pcm":  f32lePCM(frames),
		".plan": []byte(plan),
		".dur":  fmt.Appendf(nil, "%.6f\n", float64(len(frames))/float64(seamRate)),
	} {
		if err := os.WriteFile(path+suffix, body, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func openSeamTrack(t *testing.T, path string) *localFFmpegStreamer {
	t.Helper()
	d, _, err := decodeFFmpegLocal(path, seamRate, 32)
	if err != nil {
		t.Fatalf("decodeFFmpegLocal: %v", err)
	}
	return d
}

func seamPipeline(d beep.StreamSeekCloser) *trackPipeline {
	return &trackPipeline{decoder: d, stream: d, format: beep.Format{SampleRate: seamRate, NumChannels: 2, Precision: 4}, seekable: true}
}

// seamSpeaker is a Player playing its first track, with no device, pulled by
// a goroutine as Beep's speaker pulls, paced in real time. It records each
// pull and, under the speaker's lock right after it, the frames its tracks'
// decoders report played.
type seamSpeaker struct {
	p    *Player
	stop chan struct{}
	done chan struct{}

	mu       sync.Mutex
	decs     []beep.StreamSeekCloser
	out      [][2]float64
	pullEnd  []int // len(out) after each pull
	posAfter []int // the decoders' positions summed after each pull
	// readyBefore is what each decoder had decoded before each pull.
	readyBefore [][]decoderReady
}

// seamPlayer is a Player playing first, as playPipeline leaves it, with no
// device: the chain is the gapless stream alone, so it passes PCM unchanged.
func seamPlayer(first beep.StreamSeekCloser) *Player {
	tp := seamPipeline(first)
	p := &Player{sr: seamRate, gapless: &gaplessStreamer{}, current: tp, started: true, suspended: true}
	p.speed.Store(math.Float64bits(1.0))
	p.ctrl = &beep.Ctrl{Streamer: p.gapless}
	p.gapless.onSwap = p.handleGaplessSwap
	p.gapless.Replace(tp.stream)
	p.playing.Store(true)
	return p
}

func startSeamSpeaker(first beep.StreamSeekCloser) *seamSpeaker {
	s := &seamSpeaker{p: seamPlayer(first), stop: make(chan struct{}), done: make(chan struct{}), decs: []beep.StreamSeekCloser{first}}
	go s.pull()
	return s
}

// decoderReady is what a finite FFmpeg decoder's current generation had
// decoded into its read-ahead, played or not, and whether FFmpeg had ended.
type decoderReady struct {
	decoded int
	done    bool
}

func readyOf(d beep.StreamSeekCloser) decoderReady {
	l, ok := d.(*localFFmpegStreamer)
	if !ok || l.ahead == nil {
		return decoderReady{}
	}
	p := l.ahead
	p.mu.Lock()
	defer p.mu.Unlock()
	return decoderReady{decoded: int(p.consumed) + p.availableToReadLocked(), done: p.done}
}

func (s *seamSpeaker) pull() {
	defer close(s.done)
	buf := make([][2]float64, seamPull)
	start := time.Now()
	pulled := 0
	for {
		select {
		case <-s.stop:
			return
		default:
		}
		time.Sleep(time.Until(start.Add(seamRate.D(pulled))))
		speaker.Lock()
		s.mu.Lock()
		ready := make([]decoderReady, len(s.decs))
		for k, d := range s.decs {
			ready[k] = readyOf(d)
		}
		s.mu.Unlock()
		s.p.ctrl.Stream(buf)
		s.mu.Lock()
		pos := 0
		for _, d := range s.decs {
			pos += d.Position()
		}
		s.out = append(s.out, buf...)
		s.pullEnd = append(s.pullEnd, len(s.out))
		s.posAfter = append(s.posAfter, pos)
		s.readyBefore = append(s.readyBefore, ready)
		s.mu.Unlock()
		speaker.Unlock()
		pulled += len(buf)
	}
}

// preload queues d as the next track, as the UI does through the Player.
func (s *seamSpeaker) preload(t *testing.T, d beep.StreamSeekCloser) {
	t.Helper()
	s.mu.Lock()
	s.decs = append(s.decs, d)
	s.mu.Unlock()
	if err := s.p.preloadPipeline(seamPipeline(d)); err != nil {
		t.Fatalf("preload: %v", err)
	}
}

// waitFor waits up to 10 s for cond, checked between pulls.
func (s *seamSpeaker) waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		speaker.Lock()
		ok := cond()
		speaker.Unlock()
		if ok {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(time.Millisecond)
	}
}

// finish waits for the last track to end and stops the speaker. Each
// decoder is closed.
func (s *seamSpeaker) finish(t *testing.T) {
	t.Helper()
	s.waitFor(t, "the last track to end", s.p.gapless.Drained)
	close(s.stop)
	<-s.done
	for _, d := range s.decs {
		_ = d.Close()
	}
}

// seamReport is what alignSeam found in the speaker's output against the
// recording.
type seamReport struct {
	lead        int         // silent frames before the recording's first frame
	inserted    map[int]int // silence the recording does not have: before recording frame i, frames
	gapOut      map[int]int // the output frame where the silence before recording frame i began
	altered     []int       // recording frames played at another gain
	unexplained int         // output frames that are neither the recording, a gain of it, nor silence
	consumed    []int       // consumed[j]: recording frames played in out[:j]
	played      int         // recording frames played in all
}

func (r seamReport) insertedFrames() int {
	n := 0
	for _, f := range r.inserted {
		n += f
	}
	return n
}

func (r seamReport) String() string {
	spans := ""
	for k, i := range r.altered {
		if k == 0 || i != r.altered[k-1]+1 {
			spans += fmt.Sprintf(" from %d", i)
		}
	}
	return fmt.Sprintf("lead %d, inserted %d %v, altered %d%s, unexplained %d, played %d",
		r.lead, r.insertedFrames(), r.inserted, len(r.altered), spans, r.unexplained, r.played)
}

// seamGainOf reports whether o is w at one gain on both channels, 0 <= g < 1.
func seamGainOf(o, w [2]float64) bool {
	if w[0] == 0 || w[1] == 0 {
		return false
	}
	g0, g1 := o[0]/w[0], o[1]/w[1]
	return g0 >= 0 && g0 < 1 && math.Abs(g0-g1) < 1e-9
}

// alignSeam walks out against want. A frame is the recording's next frame,
// the next frame at a gain (a fade), or silence the recording does not have.
// A fade's zero-gain end frame is told from inserted silence by what follows
// the silence: if the next audio is a later recording frame, the frames
// between were played at zero gain, the first after audio fading out and the
// last before audio fading in.
func alignSeam(out, want [][2]float64) seamReport {
	r := seamReport{inserted: map[int]int{}, gapOut: map[int]int{}, consumed: make([]int, len(out)+1)}
	i := 0
	matches := func(o [2]float64, k int) bool {
		return k < len(want) && (o == want[k] || seamGainOf(o, want[k]))
	}
	for j := 0; j < len(out); {
		o := out[j]
		switch {
		case i < len(want) && o == want[i]:
			i++
			j++
			r.consumed[j] = i
		case o != [2]float64{} && matches(o, i):
			r.altered = append(r.altered, i)
			i++
			j++
			r.consumed[j] = i
		case o == [2]float64{}:
			end := j
			for end < len(out) && out[end] == [2]float64{} {
				end++
			}
			// Recording frames played at zero gain within this silence.
			skipped := 0
			if end < len(out) && !matches(out[end], i) {
				for k := 1; k <= 2; k++ {
					if matches(out[end], i+k) {
						skipped = k
						break
					}
				}
			}
			fadeOut := skipped > 0 && j > 0 && len(r.altered) > 0 && r.altered[len(r.altered)-1] == i-1
			for k := j; k < end; k++ {
				// Every fade ends or starts on a zero-gain frame: two
				// skipped frames are a fade-out's last and a fade-in's
				// first; one is the fade-out's when audio was fading,
				// otherwise the fade-in's.
				var zeroGain bool
				switch skipped {
				case 2:
					zeroGain = k == j || k == end-1
				case 1:
					zeroGain = (fadeOut && k == j) || (!fadeOut && k == end-1)
				}
				switch {
				case zeroGain:
					r.altered = append(r.altered, i)
					i++
				case i == 0:
					r.lead++
				default:
					if r.inserted[i] == 0 {
						r.gapOut[i] = k
					}
					r.inserted[i]++
				}
				r.consumed[k+1] = i
			}
			j = end
		default:
			r.unexplained++
			j++
			r.consumed[j] = i
		}
	}
	r.played = i
	return r
}

// check aligns the speaker's output with want and checks that each pull's
// reported position is the recording frames played so far.
func (s *seamSpeaker) check(t *testing.T, want [][2]float64) seamReport {
	t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	r := alignSeam(s.out, want)
	if r.unexplained > 0 {
		t.Errorf("%d output frames are not the recording: %v", r.unexplained, r)
	}
	if r.played != len(want) {
		t.Errorf("played %d of %d recording frames: %v", r.played, len(want), r)
	}
	for k, end := range s.pullEnd {
		if got, played := s.posAfter[k], r.consumed[end]; got != played {
			t.Errorf("after pull %d the decoders reported %d frames played, the speaker received %d", k, got, played)
			break
		}
	}
	return r
}

// afterStart is the report without the start's own effects, its lead and a
// fade-in over the first frames, and without the silence after the last
// track ended.
func afterStart(r seamReport, want int) (inserted int, altered []int) {
	for i, f := range r.inserted {
		if i > 0 && i < want {
			inserted += f
		}
	}
	for _, i := range r.altered {
		if i >= livePrefetchFadeSamples {
			altered = append(altered, i)
		}
	}
	return inserted, altered
}

// readiness waits for d's read-ahead to buffer its resume amount, or the
// whole track, and returns how long that took from since.
func readiness(t *testing.T, d *localFFmpegStreamer, since time.Time) time.Duration {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		p := d.ahead
		p.mu.Lock()
		ready := p.done || p.availableToReadLocked() >= p.resumeAt
		p.mu.Unlock()
		if ready {
			return time.Since(since)
		}
		if time.Now().After(deadline) {
			t.Fatal("the read-ahead was not ready in 10 s")
		}
		time.Sleep(100 * time.Microsecond)
	}
}

func seamMs(frames int) string {
	return fmt.Sprintf("%d frames (%.1f ms)", frames, float64(frames)*1000/float64(seamRate))
}

// TestGaplessFiniteFFmpegSeam plays two or three slices of one recording
// through the Player and checks that the seams add nothing.
func TestGaplessFiniteFFmpegSeam(t *testing.T) {
	const (
		lenA     = 24000 // 0.5 s
		lenLong  = 72000 // 1.5 s, longer than the read-ahead
		lenShort = 3840  // 80 ms, shorter than the resume amount
	)
	tests := []struct {
		name string
		// lens are the slices' lengths; silences the recorded silence, in
		// recording frames.
		lens     []int
		silences [][2]int
		plans    []string
		// sourceGaps are the recording frames before which a source itself
		// had nothing to give, so silence there, faded into and out of, is
		// the source's, not the transition's.
		sourceGaps []int
	}{
		{
			name:     "ready",
			lens:     []int{lenA, lenLong},
			silences: [][2]int{{20000, 22000}, {lenA + 1000, lenA + 3000}},
			plans:    []string{planNow, planNow},
		},
		{
			name:     "ready, recorded silence across the seam",
			lens:     []int{lenA, lenLong},
			silences: [][2]int{{lenA - 600, lenA + 600}},
			plans:    []string{planNow, planNow},
		},
		{
			name:  "short middle track",
			lens:  []int{lenA, lenShort, lenA},
			plans: []string{planNow, planNow, planNow},
		},
		{
			// The next track has read 4096 frames, short of the resume
			// amount, by the seam, and the rest as soon as it is needed.
			name:  "next track read short of the resume amount",
			lens:  []int{lenA, lenLong},
			plans: []string{planNow, planHeld(4096, 0)},
		},
		{
			// The short next track is read whole, but its FFmpeg exits
			// only at the seam.
			name:  "short next track whose FFmpeg exits at the seam",
			lens:  []int{lenA, lenShort},
			plans: []string{planNow, planExitHeld(0)},
		},
		{
			// The next track has read 1024 frames by the seam, then
			// nothing for 150 ms: the speaker reaches their end.
			name:       "next track whose source starves after the seam",
			lens:       []int{lenA, lenLong},
			plans:      []string{planNow, planHeld(1024, 150*time.Millisecond)},
			sourceGaps: []int{lenA + 1024},
		},
		{
			// The outgoing FFmpeg closes its output at once but exits only
			// 300 ms after its track played: whether it ended cleanly or
			// failed is unknown at the seam.
			name:       "outgoing FFmpeg exits after its track played",
			lens:       []int{lenA, lenLong},
			plans:      []string{planExitHeld(300 * time.Millisecond), planNow},
			sourceGaps: []int{lenA},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			useSeamFFmpeg(t)
			total := 0
			for _, n := range tc.lens {
				total += n
			}
			want := seamSignal(total, tc.silences...)
			dir := t.TempDir()
			paths := make([]string, len(tc.lens))
			at := 0
			for k, n := range tc.lens {
				paths[k] = writeSeamTrack(t, dir, fmt.Sprintf("t%d", k), want[at:at+n], tc.plans[k])
				at += n
			}

			playSeam(t, want, paths, tc.lens, nil, tc.sourceGaps)
		})
	}
}

// playSeam plays the tracks at paths, slices of want of lens frames, through
// the Player, and checks that the transitions added silence and fades only
// at sourceGaps. It preloads track k+1 as soon as track k plays, or, when
// lateBy[k] is not 0, once track k has that many frames left to play, as the
// UI does late. It releases held plans once the first track has played.
func playSeam(t *testing.T, want [][2]float64, paths []string, lens, lateBy, sourceGaps []int) seamReport {
	t.Helper()
	started := time.Now()
	first := openSeamTrack(t, paths[0])
	ready := readiness(t, first, started)
	s := startSeamSpeaker(first)
	for k := 1; k < len(paths); k++ {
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
			t.Fatalf("track %d was ready only after track %d had ended: no gapless transition to measure", k, k-1)
		}
	}
	s.waitFor(t, "the first track to play", func() bool { return first.Position() >= lens[0] })
	for _, path := range paths {
		if err := os.WriteFile(path+".go", nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	s.finish(t)

	r := s.check(t, want)
	inserted, altered := afterStart(r, len(want))
	t.Logf("start ready after %v, lead %s; after the start: inserted %s, altered %d; %s",
		ready.Round(time.Millisecond), seamMs(r.lead), seamMs(inserted), len(altered), r)
	gap := map[int]bool{}
	for _, i := range sourceGaps {
		gap[i] = true
		if r.inserted[i] == 0 {
			t.Errorf("no silence where the source had nothing, before frame %d", i)
		}
	}
	for i, f := range r.inserted {
		if i > 0 && i < len(want) && !gap[i] {
			t.Errorf("%s of silence before recording frame %d, where the source was ready", seamMs(f), i)
		}
	}
next:
	for _, i := range altered {
		for g := range gap {
			if i >= g-livePrefetchFadeSamples && i < g+livePrefetchFadeSamples {
				continue next
			}
		}
		t.Errorf("recording frame %d was faded, away from any source gap", i)
		break
	}
	return r
}

// endingTrack is a playing track with frames frames of 0.25 left.
type endingTrack struct {
	*playbackTestDecoder
	left int
}

func (e *endingTrack) Stream(samples [][2]float64) (int, bool) {
	n := min(e.left, len(samples))
	for i := range n {
		samples[i] = [2]float64{0.25, 0.25}
	}
	e.left -= n
	return n, true
}

// The gapless next track starts on the frames its FFmpeg has written, short
// of the resume amount (25 frames at 100 Hz), with neither silence nor a
// fade. A first decode still waits for the resume amount.
func TestFiniteFFmpegGaplessNextStartsOnWhatItHasRead(t *testing.T) {
	for _, tc := range stalledFiniteDecoders {
		t.Run(tc.name, func(t *testing.T) {
			useStalledFFmpeg(t, 8)
			p := controlPlayer(&endingTrack{playbackTestDecoder: newPlaybackTestDecoder(), left: 4})
			next := tc.open(t).(generation)
			defer next.Close()
			waitForLiveSamples(t, next.current().ahead, 8)
			if err := p.preloadPipeline(&trackPipeline{decoder: next, stream: next, format: beep.Format{SampleRate: 100, NumChannels: 2, Precision: 2}}); err != nil {
				t.Fatal(err)
			}

			buf := make([][2]float64, 8)
			p.gapless.Stream(buf)
			for i, s := range buf {
				want := [2]float64{0.5, 0.5}
				if i < 4 {
					want = [2]float64{0.25, 0.25}
				}
				if s != want {
					t.Fatalf("frame %d at the seam = %v, want %v: %v", i, s, want, buf)
				}
			}
			if got := next.Position(); got != 4 {
				t.Fatalf("Position = %d after 4 of its frames played, want 4", got)
			}
		})
		t.Run(tc.name+" first decode", func(t *testing.T) {
			useStalledFFmpeg(t, 8)
			first := tc.open(t).(generation)
			defer first.Close()
			waitForLiveSamples(t, first.current().ahead, 8)
			buf := make([][2]float64, 4)
			if n, ok := first.Stream(buf); n != 4 || !ok || buf[0] != ([2]float64{}) {
				t.Fatalf("first decode's first read = (%d, %v) %v, want silence until the resume amount", n, ok, buf)
			}
			if got := first.Position(); got != 0 {
				t.Fatalf("Position = %d during the preroll, want 0", got)
			}
			// Told only after it has played, a generation keeps its state.
			first.(gaplessContinuation).continueGapless()
			if n, ok := first.Stream(buf); n != 4 || !ok || buf[0] != ([2]float64{}) {
				t.Fatalf("read after a late continueGapless = (%d, %v) %v, want the preroll to go on", n, ok, buf)
			}
		})
	}
}

// A first decode and a seek may start late, after a fade-in, but they play
// the recording from their position on, and the position counts only the
// frames played. The test reports the start's and the seek's preroll.
func TestFiniteFFmpegStartAndSeekPreroll(t *testing.T) {
	const length, seekTo = 72000, 48000
	useSeamFFmpeg(t)
	want := seamSignal(length, [2]int{seekTo + 2000, seekTo + 2500})
	path := writeSeamTrack(t, t.TempDir(), "t", want, planNow)

	opened := time.Now()
	dec := openSeamTrack(t, path)
	openTook := time.Since(opened)
	s := startSeamSpeaker(dec)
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
	s.finish(t)

	s.mu.Lock()
	defer s.mu.Unlock()
	before := alignSeam(s.out[:seekAt], want)
	after := alignSeam(s.out[seekAt:], want[seekTo:])
	for _, part := range []struct {
		name string
		r    seamReport
		from int
	}{{"start", before, 0}, {"seek", after, seekTo}} {
		inserted, altered := afterStart(part.r, len(want)-part.from)
		if part.r.unexplained > 0 || inserted > 0 || len(altered) > 0 {
			t.Errorf("after the %s: %v", part.name, part.r)
		}
	}
	if after.played != length-seekTo {
		t.Errorf("played %d frames after the seek, want %d", after.played, length-seekTo)
	}
	for k := seekPull; k < len(s.pullEnd); k++ {
		if got, played := s.posAfter[k], seekTo+after.consumed[s.pullEnd[k]-seekAt]; got != played {
			t.Fatalf("after pull %d Position = %d, want %d: the seek target and the frames played since", k, got, played)
		}
	}
	t.Logf("start: open %v, preroll %s, then %d frames faded in; seek: prepare %v, preroll %s, then %d frames faded in",
		openTook.Round(time.Millisecond), seamMs(before.lead), len(before.altered),
		prepareTook.Round(time.Millisecond), seamMs(after.lead), len(after.altered))
}
