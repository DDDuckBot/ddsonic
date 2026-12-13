package player

import (
	"errors"
	"math"
	"sync"
	"testing"
	"time"
)

// #180: what the visualizer can read from the tap after each way playback
// ends, on the real chain (speed, EQ, tap, volume, ctrl) pulled by a
// goroutine at frame pace through the speaker seam, as the device pulls it.

const (
	visTapRate    = 48000
	visTapPull    = 512 // frames per pull, 10.7 ms
	visTapSpeaker = 2400
)

// toneDecoder streams a two-tone signal. frames < 0 streams without end.
// failAt > 0 fails there mid-stream: the signal would go on, but the read
// that reaches failAt is the decoder's last, and Err reports why.
type toneDecoder struct {
	pos, frames, failAt int
	err                 error
}

func (d *toneDecoder) Stream(samples [][2]float64) (int, bool) {
	if d.err != nil {
		return 0, false
	}
	n := len(samples)
	if d.frames >= 0 {
		n = min(n, d.frames-d.pos)
	}
	if d.failAt > 0 {
		n = min(n, d.failAt-d.pos)
	}
	for i := range samples[:n] {
		x := float64(d.pos+i) / visTapRate
		v := 0.4*math.Sin(2*math.Pi*440*x) + 0.2*math.Sin(2*math.Pi*3000*x)
		samples[i] = [2]float64{v, v}
	}
	d.pos += n
	if d.failAt > 0 && d.pos >= d.failAt {
		d.err = errors.New("synthetic decode error")
	}
	return n, n > 0
}

func (d *toneDecoder) Err() error    { return d.err }
func (*toneDecoder) Len() int        { return 0 }
func (d *toneDecoder) Position() int { return d.pos }
func (*toneDecoder) Seek(int) error  { return nil }
func (*toneDecoder) Close() error    { return nil }

type pacedPuller struct {
	stop chan struct{}
	done chan struct{}
	once sync.Once
}

func startPacedPuller() *pacedPuller {
	pp := &pacedPuller{stop: make(chan struct{}), done: make(chan struct{})}
	go func() {
		defer close(pp.done)
		r := &mixerReader{out: speaker}
		buf := make([]byte, visTapPull*outputBytesPerFrame)
		start := time.Now()
		pulled := 0
		for {
			select {
			case <-pp.stop:
				return
			default:
			}
			_, _ = r.Read(buf)
			pulled += visTapPull
			time.Sleep(time.Until(start.Add(time.Duration(pulled) * time.Second / visTapRate)))
		}
	}()
	return pp
}

func (pp *pacedPuller) close() {
	pp.once.Do(func() { close(pp.stop) })
	<-pp.done
}

func visTapPlayer(t *testing.T) *Player {
	t.Helper()
	useTestOutput(t)
	old := drainAfter
	drainAfter = func(time.Duration, func()) *time.Timer { return nil }
	t.Cleanup(func() { drainAfter = old })
	p := &Player{sr: visTapRate, gapless: &gaplessStreamer{}, suspended: true,
		tapBufferFrames: tapRingFrames(visTapSpeaker), speakerBufferFrames: visTapSpeaker}
	p.speed.Store(math.Float64bits(1.0))
	return p
}

func visPeak(s []float64) float64 {
	m := 0.0
	for _, v := range s {
		m = max(m, math.Abs(v))
	}
	return m
}

type tapReadout struct {
	playing, paused bool
	bandFrames      int
	bandPeak        float64
	rawFrames       int
	rawPeak         float64
	stereoPeak      float64
}

func readTap(p *Player) tapReadout {
	buf := make([]float64, 2048)
	n := p.SamplesInto(buf)
	wbuf := make([]float64, 2048)
	w := p.WaveformSamplesInto(wbuf)
	st := make([][2]float64, 1024)
	sn := p.StereoSamplesInto(st)
	sp := 0.0
	for _, f := range st[:sn] {
		sp = max(sp, math.Abs(f[0]), math.Abs(f[1]))
	}
	return tapReadout{p.IsPlaying(), p.IsPaused(), n, visPeak(buf[:n]), w, visPeak(wbuf[:w]), sp}
}

// The tap is left as it was when playback ends: after a stop, or the stop the
// model makes when the last track ends or fails, the player no longer plays,
// yet the band, waveform and stereo reads still return the track's last
// frames. Pausing keeps them too. The visualizer gates on the playing state
// instead (ui/model/vis_stopped_ddsonic_test.go). The audio is untouched.
func TestVisTapKeepsTheLastFramesWhenPlaybackEnds(t *testing.T) {
	cases := []struct {
		name       string
		dec        *toneDecoder
		act        func(p *Player)
		wantPaused bool
		wantErr    bool // the track ended on its decoder's error
	}{
		{name: "stop", dec: &toneDecoder{frames: -1}, act: func(p *Player) { p.Stop() }},
		{name: "natural completion", dec: &toneDecoder{frames: visTapRate / 4}},
		{name: "decoder failure", dec: &toneDecoder{frames: -1, failAt: visTapRate / 4}, wantErr: true},
		{name: "pause", dec: &toneDecoder{frames: -1}, act: func(p *Player) { p.TogglePause() }, wantPaused: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := visTapPlayer(t)
			if err := p.playPipelineForGeneration(&trackPipeline{decoder: tc.dec, stream: tc.dec}, 0); err != nil {
				t.Fatal(err)
			}
			pp := startPacedPuller()
			defer pp.close()
			if tc.act != nil {
				time.Sleep(150 * time.Millisecond)
				tc.act(p)
			} else {
				// As the model does: it polls Drained on its fast tick, then stops.
				deadline := time.Now().Add(5 * time.Second)
				for !p.Drained() {
					if time.Now().After(deadline) {
						t.Fatal("the track never drained")
					}
					time.Sleep(50 * time.Millisecond)
				}
				// The model reads the ending's error before it stops.
				if err := p.StreamErr(); (err != nil) != tc.wantErr {
					t.Fatalf("StreamErr when drained = %v, want an error: %v", err, tc.wantErr)
				}
				p.Stop()
			}
			time.Sleep(150 * time.Millisecond) // the device keeps pulling
			got := readTap(p)
			if got.playing != tc.wantPaused || got.paused != tc.wantPaused {
				t.Fatalf("playing, paused = %v, %v; want %v, %v", got.playing, got.paused, tc.wantPaused, tc.wantPaused)
			}
			if got.bandFrames == 0 || got.bandPeak < 0.1 || got.rawFrames == 0 || got.rawPeak < 0.1 || got.stereoPeak < 0.1 {
				t.Fatalf("tap after %s = %+v; want the track's last frames still readable", tc.name, got)
			}
			t.Logf("tap after %s: %+v", tc.name, got)
		})
	}
}
