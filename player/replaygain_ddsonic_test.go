package player

// ddsonic (#261 §14): Volume Normalization from a local file's own
// ReplayGain tags. The files here are synthetic: the tagged MP3s are the
// synthesized tone-440hz.mp3 fixture behind an ID3v2 tag built in the test,
// and the FLAC, MP4 and Ogg Opus files carry tags only.

import (
	"bytes"
	"encoding/binary"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func db(g float64) float64 { return math.Pow(10, g/20) }

func near(a, b float64) bool { return math.Abs(a-b) <= 1e-12*math.Max(1, math.Abs(b)) }

// Track uses the track's gain, Album the album's, Off neither; a positive
// gain is held to the peak's headroom, and with no peak it never boosts.
// Missing gain is unity, and Album never falls back to the track's.
func TestReplayGainLinearGain(t *testing.T) {
	full := replayGain{
		track: gainTag{gain: -7, peak: 0.9, hasGain: true, hasPeak: true},
		album: gainTag{gain: -4, peak: 0.95, hasGain: true, hasPeak: true},
	}
	for _, tt := range []struct {
		name string
		rg   replayGain
		mode Normalization
		want float64
	}{
		{"off ignores the tags", full, NormalizationOff, 1},
		{"track", full, NormalizationTrack, db(-7)},
		{"album", full, NormalizationAlbum, db(-4)},
		{"track boost within headroom", replayGain{track: gainTag{gain: 3, peak: 0.5, hasGain: true, hasPeak: true}}, NormalizationTrack, db(3)},
		{"track boost held to the peak", replayGain{track: gainTag{gain: 6, peak: 0.8, hasGain: true, hasPeak: true}}, NormalizationTrack, 1 / 0.8},
		{"a cut over a peak above full scale", replayGain{track: gainTag{gain: -1, peak: 1.25, hasGain: true, hasPeak: true}}, NormalizationTrack, 1 / 1.25},
		{"no peak: a cut applies", replayGain{track: gainTag{gain: -3, hasGain: true}}, NormalizationTrack, db(-3)},
		{"no peak: no boost", replayGain{track: gainTag{gain: 3, hasGain: true}}, NormalizationTrack, 1},
		{"no track gain", replayGain{album: full.album}, NormalizationTrack, 1},
		{"no album gain: no track fallback", replayGain{track: full.track}, NormalizationAlbum, 1},
		{"album ignores the track peak", replayGain{track: gainTag{gain: 2, peak: 0.99, hasGain: true, hasPeak: true}, album: gainTag{gain: 2, peak: 0.5, hasGain: true, hasPeak: true}}, NormalizationAlbum, db(2)},
		{"album boost held to the album peak", replayGain{album: gainTag{gain: 6, peak: 0.8, hasGain: true, hasPeak: true}}, NormalizationAlbum, 1 / 0.8},
		{"album, no peak: no boost", replayGain{album: gainTag{gain: 2, hasGain: true}}, NormalizationAlbum, 1},
		{"no tags", replayGain{}, NormalizationAlbum, 1},
		{"an unknown mode is off", full, Normalization(9), 1},
	} {
		if got := tt.rg.linear(tt.mode); !near(got, tt.want) {
			t.Errorf("%s: linear = %v, want %v", tt.name, got, tt.want)
		}
	}
}

// An album's movements keep their levels relative to each other in Album
// mode, its peak protection included: every movement shares the album's
// gain and peak, so each is scaled by the same factor. Track mode, by
// contrast, brings them to one level.
func TestAlbumModeKeepsTheMovementsRelativeLevels(t *testing.T) {
	for _, album := range []gainTag{
		{gain: -5, peak: 0.98, hasGain: true, hasPeak: true}, // a cut
		{gain: 4, peak: 0.9, hasGain: true, hasPeak: true},   // a boost the album peak holds back
		{gain: 4, hasGain: true},                             // a boost with no peak: none
	} {
		// A quiet slow movement, a loud finale, and one in between:
		// the source level and the track gain that would level each.
		movements := []struct{ level, trackGain float64 }{{0.1, 9}, {0.8, -6}, {0.4, 0}}
		var outAlbum, outTrack []float64
		for _, mv := range movements {
			rg := replayGain{track: gainTag{gain: mv.trackGain, peak: mv.level, hasGain: true, hasPeak: true}, album: album}
			outAlbum = append(outAlbum, mv.level*rg.linear(NormalizationAlbum))
			outTrack = append(outTrack, mv.level*rg.linear(NormalizationTrack))
		}
		for i := range movements {
			srcRatio := movements[i].level / movements[0].level
			if got := outAlbum[i] / outAlbum[0]; !near(got, srcRatio) {
				t.Errorf("album %+v: movement %d is %v of the first, want %v as recorded", album, i, got, srcRatio)
			}
		}
		if near(outTrack[0], outTrack[1]*movements[0].level/movements[1].level) {
			t.Errorf("album %+v: Track mode kept the recorded ratio; it should level them", album)
		}
	}
}

// id3TXXX builds an ID3v2.3 tag holding TXXX frames, description→value.
func id3TXXX(frames ...[2]string) []byte {
	var body bytes.Buffer
	for _, f := range frames {
		payload := append([]byte{0}, []byte(f[0]+"\x00"+f[1])...)
		body.WriteString("TXXX")
		binary.Write(&body, binary.BigEndian, uint32(len(payload)))
		body.Write([]byte{0, 0})
		body.Write(payload)
	}
	n := body.Len()
	head := []byte{'I', 'D', '3', 3, 0, 0, byte(n >> 21 & 0x7f), byte(n >> 14 & 0x7f), byte(n >> 7 & 0x7f), byte(n & 0x7f)}
	return append(head, body.Bytes()...)
}

// flacComments builds a FLAC file's head holding a Vorbis comment block.
func flacComments(comments ...string) []byte {
	var block bytes.Buffer
	binary.Write(&block, binary.LittleEndian, uint32(4))
	block.WriteString("test")
	binary.Write(&block, binary.LittleEndian, uint32(len(comments)))
	for _, c := range comments {
		binary.Write(&block, binary.LittleEndian, uint32(len(c)))
		block.WriteString(c)
	}
	n := block.Len()
	out := []byte("fLaC")
	out = append(out, 0x80|4, byte(n>>16), byte(n>>8), byte(n))
	return append(out, block.Bytes()...)
}

// mp4Atom is an MP4 atom: size, name, body.
func mp4Atom(name string, body ...[]byte) []byte {
	b := bytes.Join(body, nil)
	out := binary.BigEndian.AppendUint32(nil, uint32(8+len(b)))
	return append(append(out, name...), b...)
}

// mp4Freeform builds an MP4 file's head holding iTunes freeform atoms,
// name→value, as taggers write ReplayGain into M4A files.
func mp4Freeform(tags ...[2]string) []byte {
	var items [][]byte
	for _, t := range tags {
		items = append(items, mp4Atom("----",
			mp4Atom("mean", []byte{0, 0, 0, 0}, []byte("com.apple.iTunes")),
			mp4Atom("name", []byte{0, 0, 0, 0}, []byte(t[0])),
			mp4Atom("data", []byte{0, 0, 0, 1, 0, 0, 0, 0}, []byte(t[1]))))
	}
	return append(mp4Atom("ftyp", []byte("M4A \x00\x00\x00\x00M4A ")),
		mp4Atom("moov", mp4Atom("udta", mp4Atom("meta", []byte{0, 0, 0, 0}, mp4Atom("ilst", items...))))...)
}

// oggPage is one Ogg page holding packet.
func oggPage(seq uint32, packet []byte) []byte {
	out := []byte("OggS")
	out = append(out, 0, 0)
	out = binary.LittleEndian.AppendUint64(out, 0)
	out = binary.LittleEndian.AppendUint32(out, 1)
	out = binary.LittleEndian.AppendUint32(out, seq)
	out = binary.LittleEndian.AppendUint32(out, 0)
	out = append(out, 1, byte(len(packet)))
	return append(out, packet...)
}

// opusWithComments builds an Ogg Opus file's head whose OpusTags carry
// comments.
func opusWithComments(comments ...string) []byte {
	head := append([]byte("OpusHead"), 1, 2, 0, 0, 0x80, 0xbb, 0, 0, 0, 0, 0)
	var tags bytes.Buffer
	tags.WriteString("OpusTags")
	binary.Write(&tags, binary.LittleEndian, uint32(4))
	tags.WriteString("test")
	binary.Write(&tags, binary.LittleEndian, uint32(len(comments)))
	for _, c := range comments {
		binary.Write(&tags, binary.LittleEndian, uint32(len(c)))
		tags.WriteString(c)
	}
	return append(oggPage(0, head), oggPage(1, tags.Bytes())...)
}

func writeTemp(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func toneMP3(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", "tone-440hz.mp3"))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

var fullTags = [][2]string{
	{"REPLAYGAIN_TRACK_GAIN", "-6.50 dB"},
	{"REPLAYGAIN_TRACK_PEAK", "0.988525"},
	{"REPLAYGAIN_ALBUM_GAIN", "-4.25 dB"},
	{"REPLAYGAIN_ALBUM_PEAK", "0.999969"},
}

var fullGain = replayGain{
	track: gainTag{gain: -6.5, peak: 0.988525, hasGain: true, hasPeak: true},
	album: gainTag{gain: -4.25, peak: 0.999969, hasGain: true, hasPeak: true},
}

func comments(tags [][2]string) []string {
	var out []string
	for _, tg := range tags {
		out = append(out, tg[0]+"="+tg[1])
	}
	return out
}

// The four ReplayGain tags are read from the file's own metadata, as the
// common taggers write them in MP3, FLAC, Ogg Vorbis and M4A files, in
// either case. Opus files carry R128 gains instead, which are not read.
func TestReplayGainIsReadFromTheFilesTags(t *testing.T) {
	lower := make([][2]string, len(fullTags))
	for i, tg := range fullTags {
		val := tg[1]
		if v, ok := strings.CutSuffix(val, " dB"); ok {
			val = v + "db"
		}
		lower[i] = [2]string{strings.ToLower(tg[0]), val}
	}
	for _, tt := range []struct {
		name string
		file string
		data []byte
		want replayGain
	}{
		{"mp3 TXXX", "a.mp3", append(id3TXXX(fullTags...), toneMP3(t)...), fullGain},
		{"mp3 TXXX lower case", "a.mp3", append(id3TXXX(lower...), toneMP3(t)...), fullGain},
		{"flac vorbis comments", "a.flac", flacComments(comments(fullTags)...), fullGain},
		{"m4a freeform atoms", "a.m4a", mp4Freeform(lower...), fullGain},
		{"track only", "a.mp3", append(id3TXXX(fullTags[:2]...), toneMP3(t)...), replayGain{track: fullGain.track}},
		{"no tag", "a.mp3", toneMP3(t), replayGain{}},
		{"opus: R128 and ReplayGain both ignored", "a.opus", opusWithComments(append(comments(fullTags), "R128_TRACK_GAIN=-1280")...), replayGain{}},
		{"not audio", "a.mp3", []byte("not audio"), replayGain{}},
	} {
		got := readReplayGain(writeTemp(t, tt.file, tt.data))
		if got != tt.want {
			t.Errorf("%s: read %+v, want %+v", tt.name, got, tt.want)
		}
	}
	if got := readReplayGain(filepath.Join(t.TempDir(), "missing.mp3")); got != (replayGain{}) {
		t.Errorf("a missing file read %+v, want none", got)
	}
}

// A value that cannot be trusted is no value: unparsable, not finite, out
// of range, a peak that is not positive, or two that disagree. The tag
// beside it still counts.
func TestUnreliableReplayGainIsIgnored(t *testing.T) {
	for _, tt := range []struct {
		name string
		tags [][2]string
		want replayGain
	}{
		{"words", [][2]string{{"REPLAYGAIN_TRACK_GAIN", "loud"}, {"REPLAYGAIN_TRACK_PEAK", "0.5"}}, replayGain{track: gainTag{peak: 0.5, hasPeak: true}}},
		{"not finite", [][2]string{{"REPLAYGAIN_TRACK_GAIN", "NaN dB"}, {"REPLAYGAIN_ALBUM_GAIN", "+Inf dB"}}, replayGain{}},
		{"out of range", [][2]string{{"REPLAYGAIN_TRACK_GAIN", "+80 dB"}, {"REPLAYGAIN_ALBUM_GAIN", "-60 dB"}}, replayGain{}},
		{"peak not positive", [][2]string{{"REPLAYGAIN_TRACK_GAIN", "-3 dB"}, {"REPLAYGAIN_TRACK_PEAK", "0"}, {"REPLAYGAIN_ALBUM_PEAK", "-1"}}, replayGain{track: gainTag{gain: -3, hasGain: true}}},
		{"disagreeing duplicates", [][2]string{{"REPLAYGAIN_TRACK_GAIN", "-3 dB"}, {"replaygain_track_gain", "-9 dB"}, {"REPLAYGAIN_ALBUM_GAIN", "-2 dB"}}, replayGain{album: gainTag{gain: -2, hasGain: true}}},
		{"agreeing duplicates", [][2]string{{"REPLAYGAIN_TRACK_GAIN", "-3 dB"}, {"replaygain_track_gain", "-3 dB"}}, replayGain{track: gainTag{gain: -3, hasGain: true}}},
		{"another description", [][2]string{{"REPLAYGAIN_REFERENCE_LOUDNESS", "89 dB"}, {"MP3GAIN_MINMAX", "100,200"}}, replayGain{}},
	} {
		got := readReplayGain(writeTemp(t, "a.mp3", append(id3TXXX(tt.tags...), toneMP3(t)...)))
		if got != tt.want {
			t.Errorf("%s: read %+v, want %+v", tt.name, got, tt.want)
		}
	}
}

// streamAll decodes a pipeline's stream to its end, left channel.
func streamAll(t *testing.T, tp *trackPipeline) []float64 {
	t.Helper()
	defer tp.close()
	var out []float64
	buf := make([][2]float64, 512)
	for {
		n, ok := tp.stream.Stream(buf)
		for i := range n {
			out = append(out, buf[i][0])
		}
		if !ok || n == 0 {
			break
		}
	}
	if len(out) < 44100 {
		t.Fatalf("decoded %d samples, want the 2 s tone", len(out))
	}
	return out
}

// build builds path's pipeline as a play does, the mode set first.
func build(t *testing.T, p *Player, path string) *trackPipeline {
	t.Helper()
	tp, err := p.buildPipeline(path)
	if err != nil {
		t.Fatalf("build %s: %v", path, err)
	}
	return tp
}

// A local file plays with its gain for the mode in effect when it starts:
// the real decoder's samples, each scaled by exactly that gain. Off and a
// file without tags play exactly as before.
func TestLocalTrackPlaysWithItsReplayGain(t *testing.T) {
	plain := writeTemp(t, "plain.mp3", toneMP3(t))
	tagged := writeTemp(t, "tagged.mp3", append(id3TXXX(fullTags...), toneMP3(t)...))
	ref := streamAll(t, build(t, &Player{sr: 44100}, plain))

	for _, tt := range []struct {
		mode Normalization
		path string
		gain float64
	}{
		{NormalizationOff, tagged, 1},
		{NormalizationTrack, tagged, db(-6.5)},
		{NormalizationAlbum, tagged, db(-4.25)},
		{NormalizationAlbum, plain, 1},
	} {
		p := &Player{sr: 44100}
		p.SetNormalization(tt.mode)
		got := streamAll(t, build(t, p, tt.path))
		if len(got) != len(ref) {
			t.Fatalf("mode %v %s: %d samples, want %d", tt.mode, filepath.Base(tt.path), len(got), len(ref))
		}
		for i := range ref {
			if want := ref[i] * tt.gain; got[i] != want && !(tt.gain != 1 && near(got[i], want)) {
				t.Fatalf("mode %v %s: sample %d = %v, want %v", tt.mode, filepath.Base(tt.path), i, got[i], want)
			}
		}
	}
}

// The mode is taken when the track starts playing, not when it is built
// (a preload) and not while it plays: a change applies from the next
// track, so the level never steps mid-track.
func TestNormalizationModeAppliesFromTheTrackStart(t *testing.T) {
	plain := writeTemp(t, "plain.mp3", toneMP3(t))
	tagged := writeTemp(t, "tagged.mp3", append(id3TXXX(fullTags...), toneMP3(t)...))
	ref := streamAll(t, build(t, &Player{sr: 44100}, plain))

	p := &Player{sr: 44100}
	tp := build(t, p, tagged) // built while Off, as a preload may be
	p.SetNormalization(NormalizationTrack)
	buf := make([][2]float64, 4096)
	n, _ := tp.stream.Stream(buf) // starts under Track
	p.SetNormalization(NormalizationAlbum)
	got := make([]float64, 0, len(ref))
	for i := range n {
		got = append(got, buf[i][0])
	}
	got = append(got, streamAll(t, tp)...)
	for i := range ref {
		if want := ref[i] * db(-6.5); !near(got[i], want) {
			t.Fatalf("sample %d = %v, want %v (Track throughout)", i, got[i], want)
		}
	}
}

// Only local files are normalized: the same tagged file served over HTTP
// (loopback) plays at its level, its tags unread.
func TestStreamedTracksAreNotNormalized(t *testing.T) {
	data := append(id3TXXX(fullTags...), toneMP3(t)...)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Header().Set("Content-Length", strconv.Itoa(len(data))) // a file, not a live stream
		w.Write(data)
	}))
	defer srv.Close()

	play := func(mode Normalization) []float64 {
		p := &Player{sr: 44100}
		p.SetNormalization(mode)
		tp, err := p.buildPipeline(srv.URL + "/tagged.mp3")
		if err != nil {
			t.Fatal(err)
		}
		return streamAll(t, tp)
	}
	ref, got := play(NormalizationOff), play(NormalizationAlbum)
	if len(got) != len(ref) {
		t.Fatalf("%d samples, want %d", len(got), len(ref))
	}
	for i := range ref {
		if got[i] != ref[i] {
			t.Fatalf("sample %d = %v, want %v unnormalized", i, got[i], ref[i])
		}
	}
}

// The normalization gain is its own: it never moves the volume or the
// mute, and they never move it.
func TestNormalizationIsApartFromVolumeAndMute(t *testing.T) {
	p := &Player{}
	p.SetVolume(-12)
	p.SetMuted(true)
	p.SetNormalization(NormalizationAlbum)
	if p.Volume() != -12 || !p.Muted() {
		t.Errorf("after SetNormalization: Volume %v, Muted %v; want -12, true", p.Volume(), p.Muted())
	}
	p.SetVolume(3)
	p.SetMuted(false)
	if p.Normalization() != NormalizationAlbum {
		t.Errorf("Normalization = %v after a volume change, want Album", p.Normalization())
	}
	p.SetNormalization(Normalization(7))
	if p.Normalization() != NormalizationOff {
		t.Errorf("an unknown mode set %v, want Off", p.Normalization())
	}
}
