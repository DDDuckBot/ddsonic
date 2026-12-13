package player

// #330 (Golden Ears II): the common headroom. Every route reaches the output
// with the same 2 dB reserve, applied once on the shared bus, whatever its
// sample rate. The seam is the decoded samples the modelled device is handed
// (newModelPlayer); the expected values come from the source's own level and
// the owner's 2 dB, never from the stages' arithmetic.

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"

	"github.com/gopxl/beep/v2"

	"github.com/bjarneo/cliamp/internal/noise"
)

// reserve is the owner's target: 2 dB below the source, on every route.
var reserve = math.Pow(10, -2.0/20)

// sineAt is n frames of a hz sine of amplitude amp at rate, the right channel
// a quarter period behind the left.
func sineAt(rate int, hz, amp float64, n int) [][2]float64 {
	f := make([][2]float64, n)
	for i := range f {
		w := 2 * math.Pi * hz * float64(i) / float64(rate)
		f[i] = [2]float64{amp * math.Sin(w), amp * math.Cos(w)}
	}
	return f
}

// writeWAVAt writes frames as a 16-bit stereo WAV at rate.
func writeWAVAt(t *testing.T, name string, rate int, frames [][2]float64) string {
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
	h = binary.LittleEndian.AppendUint32(h, uint32(rate))
	h = binary.LittleEndian.AppendUint32(h, uint32(rate*4))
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

// rms is the RMS of both channels of frames.
func rms(frames [][2]float64) float64 {
	var sum float64
	for _, f := range frames {
		sum += f[0]*f[0] + f[1]*f[1]
	}
	return math.Sqrt(sum / float64(2*len(frames)))
}

// heardTone plays path from the start on a fresh modelled device and returns
// the steady middle of what the device was handed: past the start and the
// resampler's first window, short of the end.
func heardTone(t *testing.T, path string, setup func(p *Player)) [][2]float64 {
	t.Helper()
	p, m := newModelPlayer(t, r12BufferMs, 2, 0, false)
	if setup != nil {
		setup(p)
	}
	if err := p.PlayAt(path, 0, 0); err != nil {
		t.Fatal(err)
	}
	m.steps(24) // 1.5 s of a 2 s fixture
	first := -1
	for i, f := range m.out {
		if f != ([2]float64{}) {
			first = i
			break
		}
	}
	if first < 0 {
		t.Fatalf("%s: nothing heard", filepath.Base(path))
	}
	from, to := first+fixtureRate/4, first+fixtureRate
	if to > len(m.out) {
		t.Fatalf("%s: heard %d frames, want %d", filepath.Base(path), len(m.out)-first, to-first)
	}
	return m.out[from:to]
}

// dB is the level of a over b.
func dB(a, b float64) float64 { return 20 * math.Log10(a/b) }

// A native file is heard 2 dB below its own level whether or not it is
// resampled: the reserve no longer comes and goes with the file's rate.
func TestNativeFilesHearTheReserveAtEveryRate(t *testing.T) {
	const amp = 0.5
	want := amp / math.Sqrt2 * reserve
	for _, rate := range []int{44100, 48000, 22050, 32000, 96000} {
		path := writeWAVAt(t, "tone.wav", rate, sineAt(rate, 1000, amp, 2*rate))
		got := rms(heardTone(t, path, nil))
		if d := dB(got, want); math.Abs(d) > 0.03 {
			t.Errorf("%d Hz file heard at %.3f dB from source - 2 dB (rms %.5f, want %.5f)", rate, d, got, want)
		}
	}
}

// synthDecoder is a decoder a StreamerFactory hands the player, as the
// Spotify and generated-noise factories do: n frames of s.
type synthDecoder struct {
	s      beep.Streamer
	n, pos int
}

func (d *synthDecoder) Stream(samples [][2]float64) (int, bool) {
	if d.pos >= d.n {
		return 0, false
	}
	n, ok := d.s.Stream(samples[:min(len(samples), d.n-d.pos)])
	d.pos += n
	return n, ok
}
func (d *synthDecoder) Err() error       { return d.s.Err() }
func (d *synthDecoder) Len() int         { return d.n }
func (d *synthDecoder) Position() int    { return d.pos }
func (d *synthDecoder) Seek(p int) error { d.pos = p; return nil }
func (d *synthDecoder) Close() error     { return nil }

// factoryFor registers scheme on p to serve s at rate, n frames long.
func factoryFor(p *Player, scheme string, rate int, n int, s beep.Streamer) {
	p.RegisterStreamerFactory(scheme, func(string) (beep.StreamSeekCloser, beep.Format, time.Duration, error) {
		return &synthDecoder{s: s, n: n}, beep.Format{SampleRate: beep.SampleRate(rate), NumChannels: 2, Precision: 2}, 0, nil
	})
}

// A full-scale source the resampler rings on reaches the device within full
// scale: the reserve on the shared bus absorbs the overshoot it used to take
// in the helper. Ending sources are past this test's window; their last
// frames are a documented limit (docs/ddsonic/playback.md).
func TestResampledFullScaleSourcesStayWithinFullScale(t *testing.T) {
	for _, tc := range []struct {
		name string
		rate int
		src  func() beep.Streamer
	}{
		{"square 22.05 kHz", 22050, func() beep.Streamer { return &squareStreamer{sr: 22050, hz: 1000} }},
		{"square 48 kHz", 48000, func() beep.Streamer { return &squareStreamer{sr: 48000, hz: 1000} }},
		{"hot broadcast 22.05 kHz", 22050, func() beep.Streamer { return newHotBroadcastStreamer(22050) }},
		{"step 32 kHz", 32000, func() beep.Streamer { return &squareStreamer{sr: 32000, hz: 2} }},
	} {
		raw := peakAbs(beep.Resample(4, beep.SampleRate(tc.rate), fixtureRate, tc.src()), 4*fixtureRate)
		if raw <= 1 {
			t.Fatalf("%s: plain beep.Resample peaks at %v; the case shows no overshoot", tc.name, raw)
		}
		p, m := newModelPlayer(t, r12BufferMs, 2, 0, false)
		factoryFor(p, "synth:", tc.rate, 10*tc.rate, tc.src())
		if err := p.PlayAt("synth:x", 0, 0); err != nil {
			t.Fatal(err)
		}
		m.steps(64) // 4 s
		var peak float64
		for _, f := range m.out {
			peak = math.Max(peak, math.Max(math.Abs(f[0]), math.Abs(f[1])))
		}
		if peak > 1 {
			t.Errorf("%s: device handed %v (resampler alone %v); want within full scale", tc.name, peak, raw)
		}
		if want := raw * reserve; math.Abs(dB(peak, want)) > 0.1 {
			t.Errorf("%s: device peak %v, want the resampler's %v less 2 dB once (%v)", tc.name, peak, raw, want)
		}
	}
}

// firstSound is the index of the first frame of out that is not silence.
func firstSound(t *testing.T, out [][2]float64) int {
	t.Helper()
	for i, f := range out {
		if f != ([2]float64{}) {
			return i
		}
	}
	t.Fatal("nothing heard")
	return 0
}

// Every route the player builds reaches the device with the reserve
// exactly once: frame for frame the decoded source times 2 dB less, never
// the source as decoded (absent) nor 4 dB less (twice). The custom route is
// the one Spotify's decoded stream takes; generated noise is its own
// factory's; FFmpeg's output is already at the output rate.
func TestEveryRouteHearsTheReserveExactlyOnce(t *testing.T) {
	const n = 2 * fixtureRate
	check := func(t *testing.T, name string, m *otoModel, want [][2]float64) {
		t.Helper()
		got := m.out[firstSound(t, m.out):]
		if len(got) < len(want) {
			t.Fatalf("%s: heard %d frames, want %d", name, len(got), len(want))
		}
		for i, w := range want {
			w = [2]float64{w[0] * reserve, w[1] * reserve}
			if got[i] != w {
				t.Fatalf("%s: frame %d = %v, want %v (the source less 2 dB, once)", name, i, got[i], w)
			}
		}
	}

	t.Run("custom source at the output rate", func(t *testing.T) {
		src := sineAt(fixtureRate, 1000, 0.5, n)
		p, m := newModelPlayer(t, r12BufferMs, 2, 0, false)
		factoryFor(p, "spotify:", fixtureRate, n, &framesStreamer{frames: src})
		if err := p.PlayAt("spotify:track:synthetic", 0, 0); err != nil {
			t.Fatal(err)
		}
		m.steps(16)
		check(t, "custom", m, src[:fixtureRate/2])
	})

	t.Run("generated noise", func(t *testing.T) {
		const seed = 330
		ref, err := noise.New(noise.Pink, fixtureRate, seed)
		if err != nil {
			t.Fatal(err)
		}
		want := make([][2]float64, fixtureRate/2)
		ref.Stream(want)
		want = want[firstSound(t, want):] // the generator fades in from silence
		p, m := newModelPlayer(t, r12BufferMs, 2, 0, false)
		p.RegisterStreamerFactory(noise.Scheme, func(string) (beep.StreamSeekCloser, beep.Format, time.Duration, error) {
			g, err := noise.New(noise.Pink, fixtureRate, seed)
			if err != nil {
				return nil, beep.Format{}, 0, err
			}
			return g, g.Format(), 0, nil
		})
		if err := p.PlayAt(noise.URI(noise.Pink), 0, 0); err != nil {
			t.Fatal(err)
		}
		m.steps(16)
		check(t, "noise", m, want)
	})

	t.Run("local FFmpeg", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("uses POSIX shell fixtures")
		}
		// A stand-in ffmpeg on PATH: two seconds of s16le stereo, every
		// byte 0x20, so every sample is 0x2020/32768.
		dir := t.TempDir()
		writeExecutable(t, filepath.Join(dir, "ffmpeg"), "#!/bin/sh\nhead -c 352800 /dev/zero | tr '\\000' '\\040'\n")
		writeExecutable(t, filepath.Join(dir, "ffprobe"), "#!/bin/sh\nprintf '2.0\\n'\n")
		t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
		path := filepath.Join(dir, "synthetic.m4a")
		if err := os.WriteFile(path, []byte("synthetic"), 0o600); err != nil {
			t.Fatal(err)
		}
		const v = float64(0x2020) / 32768
		want := make([][2]float64, fixtureRate/2)
		for i := range want {
			want[i] = [2]float64{v, v}
		}
		p, m := newModelPlayer(t, r12BufferMs, 2, 0, false)
		if err := p.PlayAt(path, 0, 0); err != nil {
			t.Fatal(err)
		}
		// This case is about the reserve, not readiness: the device pulls
		// only once the read-ahead holds every pull the comparison covers,
		// so no startup silence, fade-in or underflow is in the window.
		// FFmpeg startup and underflow have their own tests
		// (finite_ffmpeg_ddsonic_test.go).
		waitForReadAhead(t, p, (len(want)+m.chunk-1)/m.chunk*m.chunk)
		m.steps(16)
		check(t, "ffmpeg", m, want)
	})
}

// waitForReadAhead waits until the current local FFmpeg decoder's
// read-ahead holds n frames not yet played. n is at most the read-ahead's
// capacity: FFmpeg's output can be longer than the buffer, so its end is no
// checkpoint while nothing plays.
func waitForReadAhead(t *testing.T, p *Player, n int) {
	t.Helper()
	p.mu.Lock()
	d, ok := p.current.decoder.(*localFFmpegStreamer)
	p.mu.Unlock()
	if !ok || d.ahead == nil {
		t.Fatal("the current decoder is not a local FFmpeg read-ahead")
	}
	a := d.ahead
	if n > len(a.buf) {
		t.Fatalf("waiting for %d frames, the read-ahead holds at most %d", n, len(a.buf))
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		a.mu.Lock()
		held, done := a.availableToReadLocked(), a.done
		a.mu.Unlock()
		if held >= n {
			return
		}
		if done {
			t.Fatalf("FFmpeg ended with %d frames read ahead, want %d", held, n)
		}
		if time.Now().After(deadline) {
			t.Fatalf("the read-ahead held %d frames after 10 s, want %d", held, n)
		}
		time.Sleep(time.Millisecond)
	}
}

// A custom source at another rate is heard at the same level as one at the
// output rate: both 2 dB below the source, the resampled one no further.
func TestCustomSourcesHearTheSameLevelAtEitherRate(t *testing.T) {
	const amp = 0.5
	want := amp / math.Sqrt2 * reserve
	for _, rate := range []int{44100, 48000, 22050} {
		p, m := newModelPlayer(t, r12BufferMs, 2, 0, false)
		factoryFor(p, "spotify:", rate, 2*rate, &framesStreamer{frames: sineAt(rate, 1000, amp, 2*rate)})
		if err := p.PlayAt("spotify:track:synthetic", 0, 0); err != nil {
			t.Fatal(err)
		}
		m.steps(24)
		first := firstSound(t, m.out)
		got := rms(m.out[first+fixtureRate/4 : first+fixtureRate])
		if d := dB(got, want); math.Abs(d) > 0.03 {
			t.Errorf("%d Hz custom source heard %.3f dB from source - 2 dB", rate, d)
		}
	}
}

// taggedFLAC builds a 16-bit stereo FLAC file of frames at rate, its Vorbis
// comment block holding comments: verbatim subframes in 4096-frame blocks,
// the sample rate taken from STREAMINFO.
func taggedFLAC(t *testing.T, rate int, frames [][2]float64, comments ...string) []byte {
	t.Helper()
	const block = 4096
	if len(frames) > 127*block {
		t.Fatal("taggedFLAC codes frame numbers in one byte")
	}
	out := []byte("fLaC")
	out = append(out, 0x00, 0x00, 0x00, 34) // STREAMINFO, not last
	out = binary.BigEndian.AppendUint16(out, block)
	out = binary.BigEndian.AppendUint16(out, block)
	out = append(out, 0, 0, 0, 0, 0, 0)
	packed := uint64(rate)<<44 | uint64(2-1)<<41 | uint64(16-1)<<36 | uint64(len(frames))
	out = binary.BigEndian.AppendUint64(out, packed)
	out = append(out, make([]byte, 16)...)
	out = append(out, flacComments(comments...)[4:]...) // the comment block, last

	for num, at := 0, 0; at < len(frames); num, at = num+1, at+block {
		chunk := frames[at:min(at+block, len(frames))]
		h := []byte{0xFF, 0xF8, 0x70, 0x18, byte(num)}
		h = binary.BigEndian.AppendUint16(h, uint16(len(chunk)-1))
		h = append(h, flacCRC8(h))
		for c := range 2 {
			h = append(h, 0x02) // verbatim subframe
			for _, f := range chunk {
				h = binary.BigEndian.AppendUint16(h, uint16(int16(math.Round(f[c]*32767))))
			}
		}
		h = binary.BigEndian.AppendUint16(h, flacCRC16(h))
		out = append(out, h...)
	}
	return out
}

// An album whose movements were mastered at different rates keeps their
// recorded levels relative to each other in Album mode: each is scaled by
// the album's gain and the reserve, and the resampled ones by nothing more.
func TestMixedRateAlbumKeepsItsMovementsRelativeLevels(t *testing.T) {
	album := []string{"REPLAYGAIN_ALBUM_GAIN=+4.00 dB", "REPLAYGAIN_ALBUM_PEAK=0.850000"}
	albumGain := 1 / 0.85 // +4 dB held to the album peak
	movements := []struct {
		rate      int
		level     float64
		trackGain string
	}{
		{44100, 0.1, "+15.00 dB"}, // a quiet slow movement
		{48000, 0.8, "-3.00 dB"},  // the loud finale
		{22050, 0.4, "+3.00 dB"},
	}
	var heard []float64
	for _, mv := range movements {
		tags := append([]string{"REPLAYGAIN_TRACK_GAIN=" + mv.trackGain, "REPLAYGAIN_TRACK_PEAK=" + strconv.FormatFloat(mv.level, 'f', 6, 64)}, album...)
		path := writeTemp(t, "movement.flac", taggedFLAC(t, mv.rate, sineAt(mv.rate, 1000, mv.level, 2*mv.rate), tags...))
		got := rms(heardTone(t, path, func(p *Player) { p.SetNormalization(NormalizationAlbum) }))
		want := mv.level / math.Sqrt2 * albumGain * reserve
		if d := dB(got, want); math.Abs(d) > 0.03 {
			t.Errorf("%d Hz movement heard %.3f dB from its level, the album gain and the reserve", mv.rate, d)
		}
		heard = append(heard, got)
	}
	for i := 1; i < len(movements); i++ {
		recorded := dB(movements[i].level, movements[0].level)
		if d := dB(heard[i], heard[0]) - recorded; math.Abs(d) > 0.03 {
			t.Errorf("movement %d (%d Hz) heard %.3f dB off its recorded level beside movement 0 (44.1 kHz)", i, movements[i].rate, d)
		}
	}
}
