package player

import (
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// ddsonic (#297): what playback's own decoder found in the station it plays,
// alongside the title the playing station sent. Offline:
// the stations are local test servers, playback is the real Player on the
// device model (r12_output_ddsonic_test.go), no ffmpeg is needed.

// liveStation serves body as a live Icecast-style stream: no Content-Length,
// icy headers, and, when title is set, an ICY metadata block every metaint
// bytes carrying it.
func liveStation(t *testing.T, contentType string, body []byte, title string) *httptest.Server {
	t.Helper()
	const metaint = 1024
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("icy-name", "Test Station")
		if title != "" {
			w.Header().Set("icy-metaint", "1024")
		}
		w.WriteHeader(http.StatusOK)
		if title == "" {
			_, _ = w.Write(body)
			return
		}
		meta := []byte("StreamTitle='" + title + "';")
		blocks := (len(meta) + 15) / 16
		block := make([]byte, 1+blocks*16)
		block[0] = byte(blocks)
		copy(block[1:], meta)
		for i := 0; i < len(body); i += metaint {
			end := min(i+metaint, len(body))
			_, _ = w.Write(body[i:end])
			if end-i == metaint {
				_, _ = w.Write(block)
			}
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

// monoWAV is a 16-bit mono PCM WAV of silence at rate.
func monoWAV(rate int, seconds float64) []byte {
	n := int(seconds * float64(rate))
	data := make([]byte, n*2)
	var h []byte
	h = append(h, "RIFF"...)
	h = binary.LittleEndian.AppendUint32(h, uint32(36+len(data)))
	h = append(h, "WAVEfmt "...)
	h = binary.LittleEndian.AppendUint32(h, 16)
	h = binary.LittleEndian.AppendUint16(h, 1) // PCM
	h = binary.LittleEndian.AppendUint16(h, 1) // mono
	h = binary.LittleEndian.AppendUint32(h, uint32(rate))
	h = binary.LittleEndian.AppendUint32(h, uint32(rate*2))
	h = binary.LittleEndian.AppendUint16(h, 2)
	h = binary.LittleEndian.AppendUint16(h, 16)
	h = append(h, "data"...)
	h = binary.LittleEndian.AppendUint32(h, uint32(len(data)))
	return append(h, data...)
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestDetectedSourceFollowsTheStationPlaying(t *testing.T) {
	mp3, err := os.ReadFile(filepath.Join("testdata", "tone-440hz.mp3"))
	if err != nil {
		t.Fatal(err)
	}
	mp3Station := liveStation(t, "audio/mpeg", mp3, "Artist - Song")
	wavStation := liveStation(t, "audio/wav", monoWAV(22050, 1), "")
	mp3URL := mp3Station.URL + "/live"
	wavURL := wavStation.URL + "/mono.wav"

	p, _ := newModelPlayer(t, 100, 2, 0, false)

	if _, _, ok := p.DetectedSource(); ok {
		t.Fatal("a player with nothing loaded reports a detected source")
	}

	if err := p.PlayAt(mp3URL, 0, 0); err != nil {
		t.Fatalf("play MP3 station: %v", err)
	}
	path, got, ok := p.DetectedSource()
	// The MP3 decoder always gives two channels, mono or not, so channels
	// are not observed: no Channels.
	if want := (SourceFormat{Codec: "MP3", SampleRate: 44100}); !ok || path != mp3URL || got != want {
		t.Fatalf("MP3 station: DetectedSource = %q %+v %v, want %q %+v true", path, got, ok, mp3URL, want)
	}
	waitFor(t, "the MP3 station's ICY title", func() bool { return p.StreamTitle() == "Artist - Song" })

	// Switch: the detected source and the title become the new station's.
	if err := p.PlayAt(wavURL, 0, 0); err != nil {
		t.Fatalf("play WAV station: %v", err)
	}
	path, got, ok = p.DetectedSource()
	if want := (SourceFormat{Codec: "WAV", SampleRate: 22050, Channels: 1}); !ok || path != wavURL || got != want {
		t.Fatalf("WAV station: DetectedSource = %q %+v %v, want %q %+v true", path, got, ok, wavURL, want)
	}
	// The new station sends no title. The previous station's reader may
	// still deliver one during the switch; it is not shown for the new one.
	if title := p.StreamTitle(); title != "" {
		t.Fatalf("after the switch the title is %q, want none (the new station sends none)", title)
	}
	if p.SampleRate() == 22050 {
		t.Fatal("fixture error: the output rate must differ from the source's")
	}

	p.Stop()
	if path, got, ok := p.DetectedSource(); ok {
		t.Fatalf("after Stop DetectedSource = %q %+v, want nothing", path, got)
	}
}

// On every ffmpeg path the pipeline knows only the output format, which is
// never the source's: nothing is reported.
func TestDetectedSourceIsNotTheOutputFormat(t *testing.T) {
	p := newTestPlayer()
	p.current = &trackPipeline{path: "https://example.invalid/aac", live: true}
	p.current.format.SampleRate, p.current.format.NumChannels = 48000, 2
	if path, got, ok := p.DetectedSource(); ok {
		t.Fatalf("output-only pipeline: DetectedSource = %q %+v, want nothing", path, got)
	}
}

// The chained Vorbis decoder reports each logical stream it starts: the
// stream's own rate and channels, not the two it plays.
func TestDetectedSourceFollowsVorbisChains(t *testing.T) {
	cs, _ := newStubbedChainedStreamer(&scriptedSampleReader{}, 6)
	tp := &trackPipeline{path: "https://example.invalid/ogg", source: cs.detected}
	cs.noteSource(44100, 6)
	if got, want := tp.source(), (SourceFormat{Codec: "Vorbis", SampleRate: 44100, Channels: 6}); got != want {
		t.Fatalf("first chain: %+v, want %+v", got, want)
	}
	cs.noteSource(48000, 1)
	if got, want := tp.source(), (SourceFormat{Codec: "Vorbis", SampleRate: 48000, Channels: 1}); got != want {
		t.Fatalf("next chain: %+v, want %+v", got, want)
	}
}
