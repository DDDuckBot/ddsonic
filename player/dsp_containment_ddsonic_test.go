package player

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gopxl/beep/v2"
)

// #330 (F3): a non-finite sample must not live on in the chain's state. The
// seams are the samples before and after the DSP stages; expected values come
// from the same stage fed the clean signal, never from its own arithmetic.

// framesStreamer plays the given frames, then ends.
type framesStreamer struct {
	frames [][2]float64
	pos    int
}

func (s *framesStreamer) Stream(samples [][2]float64) (int, bool) {
	if s.pos >= len(s.frames) {
		return 0, false
	}
	n := copy(samples, s.frames[s.pos:])
	s.pos += n
	return n, true
}

func (s *framesStreamer) Err() error { return nil }

// tone is n frames of a 1 kHz sine at 44.1 kHz, the left and right channels
// in different phases so that a mix-up between them shows.
func tone(n int) [][2]float64 {
	f := make([][2]float64, n)
	for i := range f {
		w := 2 * math.Pi * 1000 * float64(i) / 44100
		f[i] = [2]float64{0.5 * math.Sin(w), 0.5 * math.Cos(w)}
	}
	return f
}

// band runs frames through one EQ band as the player builds it (Q 1.4) at
// dB, in chunks of chunk frames, and returns what comes out.
func band(frames [][2]float64, freq, dB, sr float64, chunk int) [][2]float64 {
	var gain atomic.Uint64
	gain.Store(math.Float64bits(dB))
	b := newBiquad(&framesStreamer{frames: frames}, freq, 1.4, &gain, sr)
	out := make([][2]float64, 0, len(frames))
	buf := make([][2]float64, chunk)
	for {
		n, ok := b.Stream(buf)
		out = append(out, buf[:n]...)
		if !ok {
			return out
		}
	}
}

func finite(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) }

// One bad value on one channel: that sample comes out silent, the channel
// goes on as the band at rest would from the next sample, and the other
// channel is exactly what the clean signal gives.
func TestEQBandContainsOneNonFiniteSample(t *testing.T) {
	const n, chunk = 600, 128
	for _, tc := range []struct {
		name string
		bad  float64
		at   int
		ch   int
	}{
		{"NaN mid-chunk left", math.NaN(), 200, 0},
		{"+Inf mid-chunk right", math.Inf(1), 200, 1},
		{"-Inf mid-chunk left", math.Inf(-1), 200, 0},
		{"+Inf last of a chunk", math.Inf(1), chunk - 1, 0},
		{"-Inf first of a chunk", math.Inf(-1), chunk, 1},
		{"NaN first frame", math.NaN(), 0, 1},
		{"too large to filter", math.MaxFloat64, 300, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clean := tone(n)
			dirty := tone(n)
			dirty[tc.at][tc.ch] = tc.bad
			got := band(dirty, 1000, 12, 44100, chunk)
			want := band(clean, 1000, 12, 44100, chunk)
			rest := band(clean[tc.at+1:], 1000, 12, 44100, chunk)
			if len(got) != n {
				t.Fatalf("got %d frames, want %d", len(got), n)
			}
			other := 1 - tc.ch
			for i, f := range got {
				if f[other] != want[i][other] {
					t.Fatalf("other channel frame %d = %v, want %v (clean)", i, f[other], want[i][other])
				}
				switch {
				case i < tc.at:
					if f[tc.ch] != want[i][tc.ch] {
						t.Fatalf("frame %d before the bad sample = %v, want %v", i, f[tc.ch], want[i][tc.ch])
					}
				case i == tc.at:
					if f[tc.ch] != 0 {
						t.Fatalf("bad sample came out as %v, want 0", f[tc.ch])
					}
				default:
					if r := rest[i-tc.at-1][tc.ch]; f[tc.ch] != r {
						t.Fatalf("frame %d after the bad sample = %v, want %v (band at rest)", i, f[tc.ch], r)
					}
				}
			}
		})
	}
}

// stepBand runs one EQ band over blocks, setting its gain before each block
// as a listener would between pulls, and returns each block's output.
func stepBand(blocks [][][2]float64, gains []float64) [][][2]float64 {
	var all [][2]float64
	for _, b := range blocks {
		all = append(all, b...)
	}
	var gain atomic.Uint64
	b := newBiquad(&framesStreamer{frames: all}, 1000, 1.4, &gain, 44100)
	out := make([][][2]float64, len(blocks))
	for i, blk := range blocks {
		gain.Store(math.Float64bits(gains[i]))
		buf := make([][2]float64, len(blk))
		n, _ := b.Stream(buf)
		out[i] = buf[:n]
	}
	return out
}

// Leaving bypass is not a gain change: the band's history is from before
// it was bypassed, not the audio that passed it by, so it starts at rest.
// A continuous change between two active gains keeps its history; smoothing
// that change is F11's, not this. F11: a band set flat settles first, then
// is bypassed (eq_transition_ddsonic_test.go); the 4096 frames are the
// settling.
func TestEQBandLeavingBypassStartsAtRest(t *testing.T) {
	silence := make([][2]float64, 256)
	out := stepBand([][][2]float64{tone(256), tone(4096), tone(256), silence}, []float64{12, 0, 0, 12})[1:]
	for i, f := range out[1] {
		if f != tone(256)[i] {
			t.Fatalf("bypassed block frame %d = %v, want the input unchanged", i, f)
		}
	}
	for i, f := range out[2] {
		if f != [2]float64{} {
			t.Fatalf("frame %d after leaving bypass = %v, want silence from a band at rest", i, f)
		}
	}
}

func TestEQBandContinuousGainChangeKeepsHistory(t *testing.T) {
	silence := make([][2]float64, 256)
	out := stepBand([][][2]float64{tone(256), silence}, []float64{12, 6})
	if out[1][0] == [2]float64{} {
		t.Fatal("a change between two active gains dropped the band's history")
	}
}

// framesDecoder is a custom source's decoder (a StreamerFactory's) playing
// the given frames.
type framesDecoder struct{ framesStreamer }

func (d *framesDecoder) Len() int         { return len(d.frames) }
func (d *framesDecoder) Position() int    { return d.pos }
func (d *framesDecoder) Seek(p int) error { d.pos = p; return nil }
func (d *framesDecoder) Close() error     { return nil }

// drain reads s to its end in chunks of chunk frames.
func drain(s beep.Streamer, chunk int) [][2]float64 {
	var out [][2]float64
	buf := make([][2]float64, chunk)
	for {
		n, ok := s.Stream(buf)
		out = append(out, buf[:n]...)
		if !ok {
			return out
		}
	}
}

// A source's bad value never reaches the resampler, whose history would
// spread it over the frames around it: what comes out is what the same
// source gives with that value silent, the other channel untouched.
func TestCustomSourceContainsNonFiniteBeforeResampling(t *testing.T) {
	for _, rate := range []beep.SampleRate{44100, 22050, 48000} {
		for _, bad := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
			for _, ch := range []int{0, 1} {
				t.Run(fmt.Sprintf("%d/%v/ch%d", rate, bad, ch), func(t *testing.T) {
					const n, at = 2000, 700
					dirty, silent := tone(n), tone(n)
					dirty[at][ch], silent[at][ch] = bad, 0
					p := &Player{sr: 44100, resampleQuality: 4}
					format := beep.Format{SampleRate: rate, NumChannels: 2, Precision: 4}
					got := drain(p.customPipeline(&framesDecoder{framesStreamer{frames: dirty}}, format, 0).stream, 512)
					want := drain(p.customPipeline(&framesDecoder{framesStreamer{frames: silent}}, format, 0).stream, 512)
					if len(got) != len(want) {
						t.Fatalf("got %d frames, want %d", len(got), len(want))
					}
					for i := range got {
						if got[i] != want[i] {
							t.Fatalf("frame %d = %v, want %v (the value silent)", i, got[i], want[i])
						}
					}
				})
			}
		}
	}
}

// FFmpeg's float PCM reaches the chain at the output rate, with no resampler
// before it: a bad value is silenced as it is decoded, its frame's other
// channel kept.
func TestFFmpegFloatPCMContainsNonFinite(t *testing.T) {
	nan, inf := float32(math.NaN()), float32(math.Inf(1))
	pcm := encodeF32(
		[2]float32{0.5, nan},
		[2]float32{inf, -0.25},
		[2]float32{-0.75, -inf},
		[2]float32{0.125, 0.375},
	)
	want := [][2]float64{{0.5, 0}, {0, -0.25}, {-0.75, 0}, {0.125, 0.375}}
	samples := make([][2]float64, len(want))
	var buf []byte
	state := newPipeStreamState(0)
	n, ok := streamFromReader(bufio.NewReader(&readResult{data: pcm}), samples, &buf, true, state)
	if n != len(want) || !ok || state.err.load() != nil {
		t.Fatalf("streamFromReader() = (%d, %v, %v), want (%d, true, nil)", n, ok, state.err.load(), len(want))
	}
	for i := range want {
		if samples[i] != want[i] {
			t.Errorf("frame %d = %v, want %v", i, samples[i], want[i])
		}
	}
}

// writeWAV writes frames as a 16-bit stereo WAV at the fixture rate.
func writeWAV(t *testing.T, name string, frames [][2]float64) string {
	t.Helper()
	data := make([]byte, 0, len(frames)*4)
	for _, f := range frames {
		data = binary.LittleEndian.AppendUint16(data, uint16(int16(math.Round(f[0]*32767))))
		data = binary.LittleEndian.AppendUint16(data, uint16(int16(math.Round(f[1]*32767))))
	}
	var h []byte
	h = append(h, "RIFF"...)
	h = binary.LittleEndian.AppendUint32(h, uint32(36+len(data)))
	h = append(h, "WAVEfmt "...)
	h = binary.LittleEndian.AppendUint32(h, 16)
	h = binary.LittleEndian.AppendUint16(h, 1)
	h = binary.LittleEndian.AppendUint16(h, 2)
	h = binary.LittleEndian.AppendUint32(h, fixtureRate)
	h = binary.LittleEndian.AppendUint32(h, fixtureRate*4)
	h = binary.LittleEndian.AppendUint16(h, 4)
	h = binary.LittleEndian.AppendUint16(h, 16)
	h = append(h, "data"...)
	h = binary.LittleEndian.AppendUint32(h, uint32(len(data)))
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, append(h, data...), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// setEQHistoryGains boosts a low band, whose history rings longest, and a mid
// band; the others stay bypassed.
func setEQHistoryGains(p *Player) {
	p.SetEQBand(0, 12)
	p.SetEQBand(4, 12)
}

// silentAfter checks that every frame the device read from the chain from at
// on is silence: nothing of the history before the action.
func silentAfter(t *testing.T, m *otoModel, at int) {
	t.Helper()
	if at >= len(m.out) {
		t.Fatalf("nothing recorded after frame %d", at)
	}
	for i, f := range m.out[at:] {
		if f != [2]float64{} {
			t.Fatalf("frame %d after the action = %v, want silence (EQ history of before)", i, f)
		}
	}
}

// A manual switch to a new track starts the EQ at rest.
func TestEQSwitchStartsAtRest(t *testing.T) {
	p, m := newModelPlayer(t, r12BufferMs, 2, 0, false)
	setEQHistoryGains(p)
	a := writeWAV(t, "a.wav", tone(3*fixtureRate))
	b := writeWAV(t, "b.wav", make([][2]float64, 3*fixtureRate))
	if err := p.PlayAt(a, 0, 0); err != nil {
		t.Fatal(err)
	}
	m.steps(7)
	at := chainStart(m)
	if err := p.PlayAt(b, 0, 0); err != nil {
		t.Fatal(err)
	}
	m.steps(12)
	silentAfter(t, m, at)
}

// Stop, then a new track: the EQ starts at rest.
func TestEQStopThenPlayStartsAtRest(t *testing.T) {
	p, m := newModelPlayer(t, r12BufferMs, 2, 0, false)
	setEQHistoryGains(p)
	a := writeWAV(t, "a.wav", tone(3*fixtureRate))
	b := writeWAV(t, "b.wav", make([][2]float64, 3*fixtureRate))
	if err := p.PlayAt(a, 0, 0); err != nil {
		t.Fatal(err)
	}
	m.steps(7)
	p.Stop()
	m.drain(2 * r12BufferMs * time.Millisecond)
	at := chainStart(m)
	if err := p.PlayAt(b, 0, 0); err != nil {
		t.Fatal(err)
	}
	m.steps(12)
	silentAfter(t, m, at)
}

// A native decoder's seek into a silent part: the EQ starts at rest there.
func TestEQNativeSeekStartsAtRest(t *testing.T) {
	p, m := newModelPlayer(t, r12BufferMs, 2, 0, false)
	setEQHistoryGains(p)
	frames := make([][2]float64, 3*fixtureRate)
	copy(frames, tone(fixtureRate)) // a second of tone, then silence
	a := writeWAV(t, "a.wav", frames)
	if err := p.PlayAt(a, 0, 0); err != nil {
		t.Fatal(err)
	}
	m.steps(7)
	at := chainStart(m)
	if err := p.Seek(1500 * time.Millisecond); err != nil {
		t.Fatal(err)
	}
	m.steps(12)
	silentAfter(t, m, at)
}

// FFmpeg's prepared seek, committed into a silent part: the EQ starts at
// rest there. The fake ffmpeg plays a tone from the start and silence from
// any -ss offset.
func TestEQPreparedFFmpegSeekStartsAtRest(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX shell fixtures")
	}
	dir := t.TempDir()
	toneFrames := make([][2]int16, 0, 3*fixtureRate)
	for _, f := range tone(3 * fixtureRate) {
		toneFrames = append(toneFrames, [2]int16{int16(f[0] * 32767), int16(f[1] * 32767)})
	}
	if err := os.WriteFile(filepath.Join(dir, "tone.pcm"), encodeS16(toneFrames...), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "silence.pcm"), make([]byte, 3*fixtureRate*pcmFrameSize16), 0o600); err != nil {
		t.Fatal(err)
	}
	writeExecutable(t, filepath.Join(dir, "ffmpeg"), `#!/bin/sh
case " $* " in
*" -ss "*) cat "$FAKE_PCM/silence.pcm" ;;
*) cat "$FAKE_PCM/tone.pcm" ;;
esac
`)
	writeExecutable(t, filepath.Join(dir, "ffprobe"), `#!/bin/sh
printf '3\n'
`)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_PCM", dir)
	track := filepath.Join(dir, "track.m4a") // opened, then handed to the fake ffmpeg by name
	if err := os.WriteFile(track, []byte("not read"), 0o600); err != nil {
		t.Fatal(err)
	}

	p, m := newModelPlayer(t, r12BufferMs, 2, 0, false)
	setEQHistoryGains(p)
	if err := p.PlayAt(track, 0, 0); err != nil {
		t.Fatal(err)
	}
	if _, ok := p.current.decoder.(preparedFFmpegSeeker); !ok {
		t.Fatalf("decoder %T does not take a prepared seek", p.current.decoder)
	}
	m.steps(7)
	at := chainStart(m)
	if err := p.Seek(time.Second); err != nil {
		t.Fatal(err)
	}
	m.steps(12)
	silentAfter(t, m, at)
}

// A gapless advance is one continuous signal: the EQ's history carries over
// into the next track exactly as if the two were one file.
func TestEQGaplessAdvanceKeepsHistory(t *testing.T) {
	p, m := newModelPlayer(t, r12BufferMs, 2, 0, false)
	setEQHistoryGains(p)
	aFrames := tone(fixtureRate / 5)
	a := writeWAV(t, "a.wav", aFrames)
	b := writeWAV(t, "b.wav", make([][2]float64, fixtureRate))

	// The reference: both tracks as decoded, through bands at the same
	// gains run without a break.
	var decoded [][2]float64
	for _, path := range []string{a, b} {
		tp, err := p.buildPipeline(path)
		if err != nil {
			t.Fatal(err)
		}
		decoded = append(decoded, drain(tp.stream, 512)...)
		tp.close()
	}
	var ref beep.Streamer = &framesStreamer{frames: decoded}
	for i := range 10 {
		ref = newBiquad(ref, eqFreqs[i], 1.4, &p.eqBands[i], fixtureRate)
	}
	want := drain(ref, 512)

	if err := p.PlayAt(a, 0, 0); err != nil {
		t.Fatal(err)
	}
	if err := p.Preload(b, 0); err != nil {
		t.Fatal(err)
	}
	for len(m.out) < m.chunk+len(aFrames)+4096 {
		m.step()
	}
	if !p.GaplessAdvanced() {
		t.Fatal("no gapless advance")
	}
	got := m.out[m.chunk:] // after Init's chunk of silence
	for i := range min(len(got), len(want)) {
		w := [2]float64{want[i][0] * reserve, want[i][1] * reserve} // #330: the common headroom, after the EQ
		if got[i] != w {
			t.Fatalf("frame %d (%d after the advance) = %v, want %v (one continuous signal)", i, i-len(aFrames), got[i], w)
		}
	}
	if tail := want[len(aFrames)]; tail == [2]float64{} {
		t.Fatal("the reference has no history across the advance to compare")
	}
}

// #330 (F1): the merged low-rate repair, at the rates a user can configure
// (config.clampSampleRate) and others a device can report, and at the gain
// extremes. A band at or above Nyquist leaves audio unchanged; every other
// band filters, stays finite and bounded, and settles.
func TestEQBandsStableAtConfiguredAndDetectedRates(t *testing.T) {
	const n = 65536 // long enough for the slowest band (70 Hz at 192 kHz, +12 dB) to settle
	rates := []float64{
		22050, 44100, 48000, 96000, 192000, // configured
		8000, 11025, 16000, 24000, 28000, 32000, 88200, 176400, // detected
	}
	for _, sr := range rates {
		for _, freq := range eqFreqs {
			for _, dB := range []float64{-12, -1, 1, 12} {
				checkImpulse(t, freq, dB, sr, n, freq < sr/2)
			}
		}
	}
}

// Just below Nyquist a band's poles sit close to the unit circle, so it
// rings longer, but it is still a filter and still settles.
func TestEQBandsNearNyquistSettle(t *testing.T) {
	const n = 65536
	for _, edge := range []float64{0.49, 0.499} {
		for _, freq := range []float64{12000, 14000, 16000} {
			for _, dB := range []float64{-12, 12} {
				checkImpulse(t, freq, dB, freq/edge, n, true)
			}
		}
	}
}

func checkImpulse(t *testing.T, freq, dB, sr float64, n int, filters bool) {
	t.Helper()
	out := impulseResponse(freq, dB, sr, n)
	if len(out) != n {
		t.Fatalf("sr=%v freq=%v dB=%v: got %d samples, want %d", sr, freq, dB, len(out), n)
	}
	tail := 0.0
	for i, y := range out {
		if !finite(y) || math.Abs(y) > 8 {
			t.Fatalf("sr=%v freq=%v dB=%v: sample %d = %g, want finite and bounded", sr, freq, dB, i, y)
		}
		if i >= n-1024 {
			tail = max(tail, math.Abs(y))
		}
	}
	if tail > 1e-6 {
		t.Errorf("sr=%v freq=%v dB=%v: impulse tail = %g, want settled below 1e-6", sr, freq, dB, tail)
	}
	identity := out[0] == 1
	for _, y := range out[1:] {
		identity = identity && y == 0
	}
	if filters == identity {
		t.Errorf("sr=%v freq=%v dB=%v: filters=%v, but the band left audio unchanged=%v", sr, freq, dB, filters, identity)
	}
}
