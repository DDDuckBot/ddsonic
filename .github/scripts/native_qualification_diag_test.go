package player

// #330 native qualification diagnostics. This file is not part of the player
// package's source: .github/scripts/native-qualification.sh adds it to an
// exact source checkout's player package with go test -overlay, for that run
// only, so the source and its assertions stay as they are. Go ignores the
// .github directory, so nothing else builds it.
//
// Each probe replays one focused test's synthetic fixture with the source's
// own helpers and prints what it observed as "NQDIAG" lines of numbers and
// code symbols, which the script allowlists. The probes observe; they assert
// nothing about the outcome, so an observation never fails the run. A setup
// error (a fixture that cannot be written or opened) still fails the test.

import (
	"fmt"
	"math"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func nqMs(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }

func nqBool(b bool) int {
	if b {
		return 1
	}
	return 0
}

// nqWait polls cond under the speaker's lock until it holds or d passes.
func nqWait(d time.Duration, cond func() bool) bool {
	deadline := time.Now().Add(d)
	for {
		speaker.Lock()
		ok := cond()
		speaker.Unlock()
		if ok {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(time.Millisecond)
	}
}

// nqReady reports whether d's read-ahead has its resume amount, or the whole
// track.
func nqReady(d *localFFmpegStreamer) bool {
	p := d.ahead
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.done || p.availableToReadLocked() >= p.resumeAt
}

// TestNativeQualificationSeamDiag replays TestGaplessFiniteFFmpegSeam's
// "short middle track" and records, for each transition, how long opening the
// next track took, how much of the outgoing track was left when it was
// preloaded, what the next track had decoded by then and by the outgoing
// track's end, and then what the seam did to the PCM. It tells a next track
// that had no data ready in time (class no_ready_data) from a change to PCM
// that was ready (pcm_changed).
func TestNativeQualificationSeamDiag(t *testing.T) {
	const (
		lenA     = 24000
		lenShort = 3840
	)
	useSeamFFmpeg(t)
	lens := []int{lenA, lenShort, lenA}
	total := 0
	for _, n := range lens {
		total += n
	}
	want := seamSignal(total)
	dir := t.TempDir()
	paths := make([]string, len(lens))
	at := 0
	for k, n := range lens {
		paths[k] = writeSeamTrack(t, dir, fmt.Sprintf("t%d", k), want[at:at+n], planNow)
		at += n
	}

	opened := time.Now()
	first := openSeamTrack(t, paths[0])
	openMs := nqMs(time.Since(opened))
	deadline := time.Now().Add(10 * time.Second)
	for !nqReady(first) && time.Now().Before(deadline) {
		time.Sleep(100 * time.Microsecond)
	}
	fmt.Printf("NQDIAG seam_start open_ms=%.1f ready=%d ready_ms=%.1f\n", openMs, nqBool(nqReady(first)), nqMs(time.Since(opened)))
	s := startSeamSpeaker(first)

	noReady := false
	for k := 1; k < len(paths); k++ {
		cur := s.decs[k-1]
		if !nqWait(10*time.Second, func() bool { return cur.Position() > 0 }) {
			fmt.Printf("NQDIAG seam_preload transition=%d outgoing_started=0\n", k)
			noReady = true
			break
		}
		speaker.Lock()
		leftAtWait := lens[k-1] - cur.Position()
		speaker.Unlock()
		t0 := time.Now()
		next := openSeamTrack(t, paths[k])
		openMs := nqMs(time.Since(t0))
		rd := readyOf(next)
		speaker.Lock()
		leftAtPreload := lens[k-1] - cur.Position()
		drainedBefore := s.p.gapless.Drained()
		speaker.Unlock()
		s.preload(t, next)
		speaker.Lock()
		drainedAfter := s.p.gapless.Drained()
		speaker.Unlock()
		readyDeadline := time.Now().Add(2 * time.Second)
		for !nqReady(next) && time.Now().Before(readyDeadline) {
			time.Sleep(100 * time.Microsecond)
		}
		fmt.Printf("NQDIAG seam_preload transition=%d outgoing_started=1 open_ms=%.1f outgoing_left_frames_at_wait=%d outgoing_left_frames_at_preload=%d drained_before_preload=%d drained_after_preload=%d incoming_decoded_at_preload=%d incoming_done_at_preload=%d incoming_ready=%d incoming_ready_ms=%.1f\n",
			k, openMs, leftAtWait, leftAtPreload, nqBool(drainedBefore), nqBool(drainedAfter), rd.decoded, nqBool(rd.done), nqBool(nqReady(next)), nqMs(time.Since(t0)))
		if drainedAfter {
			noReady = true
		}
	}

	drained := nqWait(10*time.Second, s.p.gapless.Drained)
	close(s.stop)
	<-s.done
	for _, d := range s.decs {
		_ = d.Close()
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	pullMs := 1000 * float64(seamPull) / float64(seamRate)
	cum := 0
	for k := 1; k < len(lens); k++ {
		cum += lens[k-1]
		end := slices.IndexFunc(s.posAfter, func(p int) bool { return p >= cum })
		queued, decoded := 0, -1
		if end >= 0 && k < len(s.readyBefore[end]) {
			queued, decoded = 1, s.readyBefore[end][k].decoded
		}
		if queued == 0 || decoded <= 0 {
			noReady = true
		}
		fmt.Printf("NQDIAG seam_end transition=%d outgoing_end_pull=%d outgoing_end_ms=%.1f incoming_queued_at_end=%d incoming_decoded_before_end_pull=%d\n",
			k, end, float64(end)*pullMs, queued, decoded)
	}
	r := alignSeam(s.out, want)
	inserted, altered := afterStart(r, len(want))
	class := "pcm_clean"
	switch {
	case noReady:
		class = "no_ready_data"
	case inserted > 0 || len(altered) > 0 || r.unexplained > 0 || r.played != len(want):
		class = "pcm_changed"
	}
	fmt.Printf("NQDIAG seam_result class=%s drained=%d want_frames=%d played_frames=%d lead_frames=%d inserted_frames=%d altered_frames=%d unexplained_frames=%d\n",
		class, nqBool(drained), len(want), r.played, r.lead, inserted, len(altered), r.unexplained)
}

// TestNativeQualificationAllocDiag repeats TestSearchBestOffsetNoAllocations'
// measurement and attributes any allocation under searchBestOffset to its
// allocating function, from a memory profile that records every allocation
// for the probe's duration.
func TestNativeQualificationAllocDiag(t *testing.T) {
	expected := tsSearch + 300
	ss := searchFixture(2*tsSearch+tsWin+600, expected+137)
	allocs := testing.AllocsPerRun(100, func() { _ = ss.searchBestOffset(expected) })

	old := runtime.MemProfileRate
	runtime.MemProfileRate = 1
	defer func() { runtime.MemProfileRate = old }()
	runtime.GC()
	runtime.GC()
	before := nqSearchAllocs()
	for range 100 {
		_ = ss.searchBestOffset(expected)
	}
	runtime.GC()
	runtime.GC()
	after := nqSearchAllocs()

	type site struct {
		name    string
		objects int64
	}
	var sites []site
	var attributed int64
	for name, n := range after {
		if d := n - before[name]; d > 0 {
			sites = append(sites, site{name, d})
			attributed += d
		}
	}
	slices.SortFunc(sites, func(a, b site) int {
		if a.objects != b.objects {
			return int(b.objects - a.objects)
		}
		return strings.Compare(a.name, b.name)
	})
	fmt.Printf("NQDIAG alloc allocs_per_run=%g profiled_calls=100 attributed_objects=%d sites=%d inconclusive=%d\n",
		allocs, attributed, len(sites), nqBool(allocs > 0 && attributed == 0))
	for i, s := range sites[:min(len(sites), 5)] {
		fmt.Printf("NQDIAG alloc_site rank=%d objects=%d site=%s\n", i+1, s.objects, nqSymbol(s.name))
	}
}

// nqSearchAllocs is the memory profile's allocation count for each first
// non-runtime function on a stack through searchBestOffset.
func nqSearchAllocs() map[string]int64 {
	var recs []runtime.MemProfileRecord
	n, _ := runtime.MemProfile(nil, true)
	for {
		recs = make([]runtime.MemProfileRecord, n+64)
		var ok bool
		n, ok = runtime.MemProfile(recs, true)
		if ok {
			recs = recs[:n]
			break
		}
	}
	got := map[string]int64{}
	for _, r := range recs {
		frames := runtime.CallersFrames(r.Stack())
		site, through := "", false
		for {
			f, more := frames.Next()
			if site == "" && !strings.HasPrefix(f.Function, "runtime.") {
				site = f.Function
			}
			if strings.HasSuffix(f.Function, ".searchBestOffset") {
				through = true
			}
			if !more {
				break
			}
		}
		if through {
			got[site] += r.AllocObjects
		}
	}
	return got
}

// nqSymbol keeps a function name to the characters of Go symbols.
func nqSymbol(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x80 && (r == '_' || r == '.' || r == '/' || r == '(' || r == ')' || r == '*' || r == '[' || r == ']' || r == ',' || r == '-' ||
			'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || '0' <= r && r <= '9') {
			return r
		}
		return '?'
	}, s)
	if s == "" {
		return "?"
	}
	return s[:min(len(s), 160)]
}

// TestNativeQualificationVisDiag replays
// TestVisTapKeepsTheLastFramesWhenPlaybackEnds' "natural completion" on the
// same chain and pacing, records when the decoder ended, when Drained was
// first seen, the stop and the read, with the device pulls made by each, and
// reads the band, waveform and stereo taps at both the test's windows (2048
// and 1024), so equal windows can be compared.
func TestNativeQualificationVisDiag(t *testing.T) {
	p := visTapPlayer(t)
	dec := &toneDecoder{frames: visTapRate / 4}
	if err := p.playPipelineForGeneration(&trackPipeline{decoder: dec, stream: dec}, 0); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	var pulls atomic.Int64
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		r := &mixerReader{out: speaker}
		buf := make([]byte, visTapPull*outputBytesPerFrame)
		pulled := 0
		for {
			select {
			case <-stop:
				return
			default:
			}
			_, _ = r.Read(buf)
			pulls.Add(1)
			pulled += visTapPull
			time.Sleep(time.Until(start.Add(time.Duration(pulled) * time.Second / visTapRate)))
		}
	}()
	defer func() { close(stop); <-done }()

	endMs, drainedMs := -1.0, -1.0
	var endPulls, drainedPulls int64 = -1, -1
	tick := 0
	deadline := start.Add(5 * time.Second)
	for {
		speaker.Lock()
		ended := dec.pos >= dec.frames
		speaker.Unlock()
		if ended && endMs < 0 {
			endMs, endPulls = nqMs(time.Since(start)), pulls.Load()
		}
		// As the original: Drained is acted on at a 50 ms tick.
		if time.Since(start) >= time.Duration(tick)*50*time.Millisecond {
			tick++
			if p.Drained() {
				drainedMs, drainedPulls = nqMs(time.Since(start)), pulls.Load()
				break
			}
		}
		if time.Now().After(deadline) {
			break
		}
		time.Sleep(time.Millisecond)
	}
	errAtDrain := p.StreamErr() != nil
	p.Stop()
	stopMs, stopPulls := nqMs(time.Since(start)), pulls.Load()
	time.Sleep(150 * time.Millisecond)
	readMs, readPulls := nqMs(time.Since(start)), pulls.Load()

	band := map[int]int{}
	bandPeak := map[int]float64{}
	raw := map[int]int{}
	rawPeak := map[int]float64{}
	st := map[int]int{}
	stPeak := map[int]float64{}
	for _, w := range []int{2048, 1024} {
		b := make([]float64, w)
		band[w] = p.SamplesInto(b)
		bandPeak[w] = visPeak(b[:band[w]])
		wb := make([]float64, w)
		raw[w] = p.WaveformSamplesInto(wb)
		rawPeak[w] = visPeak(wb[:raw[w]])
		sb := make([][2]float64, w)
		st[w] = p.StereoSamplesInto(sb)
		for _, f := range sb[:st[w]] {
			stPeak[w] = math.Max(stPeak[w], math.Max(math.Abs(f[0]), math.Abs(f[1])))
		}
	}
	fmt.Printf("NQDIAG vis pull_frames=%d decoder_frames=%d decoder_end_ms=%.1f drained_ms=%.1f stop_ms=%.1f read_ms=%.1f pulls_at_decoder_end=%d pulls_at_drained=%d pulls_at_stop=%d pulls_at_read=%d err_at_drain=%d playing_at_read=%d\n",
		visTapPull, dec.frames, endMs, drainedMs, stopMs, readMs, endPulls, drainedPulls, stopPulls, readPulls, nqBool(errAtDrain), nqBool(p.IsPlaying()))
	for _, w := range []int{2048, 1024} {
		fmt.Printf("NQDIAG vis_window window=%d band_frames=%d band_peak=%.4f raw_frames=%d raw_peak=%.4f stereo_frames=%d stereo_peak=%.4f\n",
			w, band[w], bandPeak[w], raw[w], rawPeak[w], st[w], stPeak[w])
	}
}
