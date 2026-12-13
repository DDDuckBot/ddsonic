package player

// #330 (F7): the ReplayGain boost ceiling. A positive gain is applied up to
// +24 dB at most. The peak still limits it where the peak is stricter, a gain
// with no reliable peak still never boosts, and cuts are unchanged. The
// expected values are the tags' own dB figures and the owner's +24 dB.

import (
	"math"
	"testing"
)

func TestReplayGainBoostIsHeldToPlus24dB(t *testing.T) {
	pair := func(gain, peak float64) gainTag { return gainTag{gain: gain, peak: peak, hasGain: true, hasPeak: true} }
	for _, tt := range []struct {
		name string
		rg   replayGain
		mode Normalization
		want float64
	}{
		{"a large boost a tiny peak allows", replayGain{track: pair(30, 0.001)}, NormalizationTrack, db(24)},
		{"the trust bound with a tiny peak", replayGain{track: pair(51, 0.001)}, NormalizationTrack, db(24)},
		{"just over the ceiling", replayGain{track: pair(24.01, 0.01)}, NormalizationTrack, db(24)},
		{"at the ceiling", replayGain{track: pair(24, 0.02)}, NormalizationTrack, db(24)},
		{"a quiet recording's +18", replayGain{track: pair(18, 0.1)}, NormalizationTrack, db(18)},
		{"the peak stricter than the ceiling", replayGain{track: pair(30, 0.1)}, NormalizationTrack, 1 / 0.1},
		{"a peak above full scale still cuts", replayGain{track: pair(30, 1.5)}, NormalizationTrack, 1 / 1.5},
		{"no peak: no boost", replayGain{track: gainTag{gain: 30, hasGain: true}}, NormalizationTrack, 1},
		{"a deep cut is unchanged", replayGain{track: pair(-40, 0.001)}, NormalizationTrack, db(-40)},
		{"the deepest trusted cut", replayGain{track: gainTag{gain: -51, hasGain: true}}, NormalizationTrack, db(-51)},
		{"album: the same ceiling", replayGain{album: pair(30, 0.001)}, NormalizationAlbum, db(24)},
		{"album never takes the track's", replayGain{track: pair(30, 0.001)}, NormalizationAlbum, 1},
	} {
		if got := tt.rg.linear(tt.mode); !near(got, tt.want) {
			t.Errorf("%s: linear = %v (%+.3f dB), want %v (%+.3f dB)", tt.name, got, 20*math.Log10(got), tt.want, 20*math.Log10(tt.want))
		}
	}
}

// Malformed and extreme tags read from a file: what is not reliable is
// ignored as before, and what is reliable is applied within the ceiling.
func TestExtremeReplayGainTagsFromAFile(t *testing.T) {
	for _, tt := range []struct {
		name       string
		gain, peak string
		want       float64
	}{
		{"+30 dB over a tiny peak", "+30.00 dB", "0.000001", db(24)},
		{"+51 dB, the trust bound", "+51 dB", "1e-9", db(24)},
		{"beyond the trust bound: ignored", "+60 dB", "0.0001", 1},
		{"exponent beyond the bound: ignored", "1e2 dB", "0.0001", 1},
		{"a peak that overflows: no boost", "+12 dB", "1e400", 1},
		{"a peak that is not finite: no boost", "+12 dB", "Inf", 1},
		{"a negative peak: no boost", "+12 dB", "-0.5", 1},
		{"a peak in words: no boost", "+12 dB", "quiet", 1},
		{"no unit, tiny peak", "+40", "0.00001", db(24)},
		{"a peak above full scale with a boost", "+6 dB", "1.25", 1 / 1.25},
		{"a cut with a damaged peak", "-9.5 dB", "NaN", db(-9.5)},
	} {
		tags := [][2]string{{"REPLAYGAIN_TRACK_GAIN", tt.gain}, {"REPLAYGAIN_TRACK_PEAK", tt.peak}}
		rg := readReplayGain(writeTemp(t, "a.mp3", append(id3TXXX(tags...), toneMP3(t)...)))
		if got := rg.linear(NormalizationTrack); !near(got, tt.want) {
			t.Errorf("%s (%q, %q): linear = %v, want %v", tt.name, tt.gain, tt.peak, got, tt.want)
		}
	}
}

// Generated quiet audio through the real pipeline: a movement 30 dB below
// full scale, tagged to be brought up 30 dB, is brought up 24 dB, in Track
// and in Album mode alike; and an album of quiet movements tagged with one
// large album gain keeps their recorded levels relative to each other.
func TestQuietAudioIsBoostedAtMostPlus24dB(t *testing.T) {
	quiet := math.Pow(10, -30.0/20)
	peak := "0.031623"
	tags := []string{
		"REPLAYGAIN_TRACK_GAIN=+30.00 dB", "REPLAYGAIN_TRACK_PEAK=" + peak,
		"REPLAYGAIN_ALBUM_GAIN=+30.00 dB", "REPLAYGAIN_ALBUM_PEAK=" + peak,
	}
	path := writeTemp(t, "quiet.flac", taggedFLAC(t, fixtureRate, sineAt(fixtureRate, 1000, quiet, 2*fixtureRate), tags...))
	for _, mode := range []Normalization{NormalizationTrack, NormalizationAlbum} {
		got := rms(heardTone(t, path, func(p *Player) { p.SetNormalization(mode) }))
		want := quiet / math.Sqrt2 * db(24) * reserve
		if d := dB(got, want); math.Abs(d) > 0.03 {
			t.Errorf("mode %v: the quiet movement heard %+.3f dB from +24 dB over its level", mode, d)
		}
	}

	album := []string{"REPLAYGAIN_ALBUM_GAIN=+36.00 dB", "REPLAYGAIN_ALBUM_PEAK=0.010000"}
	levels := []float64{0.001, 0.01, 0.003} // -60, -40, -50 dBFS
	var heard []float64
	for i, lv := range levels {
		rate := []int{44100, 48000, 22050}[i]
		p := writeTemp(t, "movement.flac", taggedFLAC(t, rate, sineAt(rate, 1000, lv, 2*rate), album...))
		got := rms(heardTone(t, p, func(p *Player) { p.SetNormalization(NormalizationAlbum) }))
		if d := dB(got, lv/math.Sqrt2*db(24)*reserve); math.Abs(d) > 0.05 {
			t.Errorf("album movement %d heard %+.3f dB from +24 dB over its level", i, d)
		}
		heard = append(heard, got)
	}
	for i := 1; i < len(levels); i++ {
		if d := dB(heard[i], heard[0]) - dB(levels[i], levels[0]); math.Abs(d) > 0.05 {
			t.Errorf("album movement %d heard %+.3f dB off its recorded level beside movement 0", i, d)
		}
	}
}
