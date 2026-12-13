package player

// ddsonic (#261 §14): Volume Normalization, conservative and local only.
// A local file plays scaled by the ReplayGain its own tags give, read when
// its pipeline is built: Track mode by the track's gain, Album mode by the
// album's. Off, the default, plays every file as before. Nothing is
// measured or guessed, and no file is written: a file without a reliable
// value for the mode plays at its own level, and Album mode never falls
// back to the track's gain, which would level an album's movements.
//
// A positive gain raises the level by +24 dB at most (#330). Peak
// protection keeps it within the peak's headroom where that is stricter
// (and a tagged peak above full scale is brought down to it). It uses the mode's
// own peak, so in Album mode every track of an album is scaled by the same
// factor and keeps its level relative to the others. Without a peak a
// gain only ever cuts.
//
// The gain is its own stage, on the track's stream before the gapless
// streamer: it never moves the volume, the mute, the sleep fade or the
// output device, and they never move it. The mode is taken when the track
// starts, so a change applies from the next track and the level never
// steps mid-track; a seek keeps it. Streams, provider tracks (Spotify keeps
// its own normalisation), radio and ambient sounds are not normalized.
// Ogg Opus files are not either: their loudness is in the header's output
// gain and R128 tags, not ReplayGain.

import (
	"bytes"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/dhowden/tag"
	"github.com/gopxl/beep/v2"
)

// Normalization is Volume Normalization's mode.
type Normalization int32

const (
	NormalizationOff Normalization = iota
	NormalizationTrack
	NormalizationAlbum
)

// SetNormalization sets the mode the next track starts with; an unknown
// mode is Off.
func (p *Player) SetNormalization(n Normalization) {
	if n < NormalizationOff || n > NormalizationAlbum {
		n = NormalizationOff
	}
	p.normalization.Store(int32(n))
}

// Normalization returns the mode the next track starts with.
func (p *Player) Normalization() Normalization { return Normalization(p.normalization.Load()) }

// maxReplayGainDB bounds a gain tag that can be trusted; one beyond it is
// ignored, not clamped.
const maxReplayGainDB = 51

// maxReplayGainBoostDB is the most a trusted gain raises the level (#330).
// A tag's peak can be wrong without anything showing it, short of measuring
// the audio, which ddsonic does not do; a tiny peak with a large gain could
// otherwise raise a track by up to maxReplayGainDB. +24 dB still brings very
// quiet recordings up. The peak limits a boost further where it is stricter.
const maxReplayGainBoostDB = 24

// gainTag is one ReplayGain pair, a gain in dB and a linear sample peak,
// each only when its tag is reliable.
type gainTag struct {
	gain, peak       float64
	hasGain, hasPeak bool
}

// linear is the pair's linear gain: unity without a gain, and a gain held
// to +24 dB and to the peak's headroom, or to unity without a peak.
func (g gainTag) linear() float64 {
	if !g.hasGain {
		return 1
	}
	limit := 1.0
	if g.hasPeak {
		limit = 1 / g.peak
	}
	return math.Min(math.Pow(10, math.Min(g.gain, maxReplayGainBoostDB)/20), limit)
}

// replayGain is a file's ReplayGain tags.
type replayGain struct{ track, album gainTag }

// linear is the gain mode applies: the track's pair or the album's, never
// the one in place of the other.
func (rg replayGain) linear(mode Normalization) float64 {
	switch mode {
	case NormalizationTrack:
		return rg.track.linear()
	case NormalizationAlbum:
		return rg.album.linear()
	}
	return 1
}

// readReplayGain reads a local file's ReplayGain tags: ID3v2 TXXX frames,
// FLAC and Ogg Vorbis comments, and MP4 freeform atoms. A file it cannot
// read, or an Ogg Opus file, has none.
func readReplayGain(path string) replayGain {
	f, err := os.Open(path)
	if err != nil {
		return replayGain{}
	}
	defer f.Close()
	head := make([]byte, 64)
	n, _ := io.ReadFull(f, head)
	if bytes.HasPrefix(head[:n], []byte("OggS")) && bytes.Contains(head[:n], []byte("OpusHead")) {
		return replayGain{}
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return replayGain{}
	}
	m, err := tag.ReadFrom(f)
	if err != nil || m == nil {
		return replayGain{}
	}
	return replayGainFromRaw(m.Raw())
}

// replayGainFromRaw picks the four ReplayGain tags out of a file's raw
// metadata, matched without regard to case. A tag given twice with
// different values is unreliable, and so ignored.
func replayGainFromRaw(raw map[string]any) replayGain {
	values := map[string]string{}
	conflict := map[string]bool{}
	for k, v := range raw {
		var key, val string
		switch v := v.(type) {
		case *tag.Comm: // ID3v2: TXXX, TXXX_0, …; TXX in v2.2
			if !strings.HasPrefix(k, "TXX") {
				continue
			}
			key, val = v.Description, v.Text
		case string: // Vorbis comments, MP4 freeform atoms
			key, val = k, v
		default:
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		if !strings.HasPrefix(key, "replaygain_") {
			continue
		}
		val = strings.Trim(val, "\x00 \t")
		if old, ok := values[key]; ok && old != val {
			conflict[key] = true
		}
		values[key] = val
	}
	get := func(key string) (string, bool) {
		v, ok := values[key]
		return v, ok && !conflict[key]
	}
	var rg replayGain
	rg.track.gain, rg.track.hasGain = parseGain(get("replaygain_track_gain"))
	rg.track.peak, rg.track.hasPeak = parsePeak(get("replaygain_track_peak"))
	rg.album.gain, rg.album.hasGain = parseGain(get("replaygain_album_gain"))
	rg.album.peak, rg.album.hasPeak = parsePeak(get("replaygain_album_peak"))
	return rg
}

// parseGain reads a gain tag, "-6.50 dB": finite and within
// ±maxReplayGainDB.
func parseGain(s string, ok bool) (float64, bool) {
	if !ok {
		return 0, false
	}
	s = strings.TrimSpace(s)
	if len(s) >= 2 && strings.EqualFold(s[len(s)-2:], "db") {
		s = strings.TrimSpace(s[:len(s)-2])
	}
	g, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(g) || math.Abs(g) > maxReplayGainDB {
		return 0, false
	}
	return g, true
}

// parsePeak reads a peak tag, "0.988525": finite and positive.
func parsePeak(s string, ok bool) (float64, bool) {
	if !ok {
		return 0, false
	}
	p, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || math.IsNaN(p) || math.IsInf(p, 0) || p <= 0 {
		return 0, false
	}
	return p, true
}

// isLocalFile reports whether path is a local file the player opens itself:
// not a URL, an SSH path, or a path a provider's factory or resolver opens.
func (p *Player) isLocalFile(path string) bool {
	return !isURL(path) && !isSSH(path) && p.matchCustomURI(path) == nil && p.matchSourceResolver(path) == nil
}

// withReplayGain puts a local file's normalization stage on its stream.
func (p *Player) withReplayGain(path string, s beep.Streamer) beep.Streamer {
	return &replayGainStage{s: s, rg: readReplayGain(path), mode: &p.normalization}
}

// replayGainStage scales a track by its ReplayGain for the mode in effect
// at its first buffer.
type replayGainStage struct {
	s       beep.Streamer
	rg      replayGain
	mode    *atomic.Int32
	started bool
	gain    float64
}

func (r *replayGainStage) Stream(samples [][2]float64) (int, bool) {
	if !r.started {
		r.started = true
		r.gain = r.rg.linear(Normalization(r.mode.Load()))
	}
	n, ok := r.s.Stream(samples)
	if r.gain != 1 {
		for i := range n {
			samples[i][0] *= r.gain
			samples[i][1] *= r.gain
		}
	}
	return n, ok
}

func (r *replayGainStage) Err() error { return r.s.Err() }
