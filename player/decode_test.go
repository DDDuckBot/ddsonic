package player

import (
	"encoding/binary"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/gopxl/beep/v2"
)

func TestIsHLS(t *testing.T) {
	if !isHLS(".m3u8") {
		t.Error(".m3u8 should be HLS")
	}
	for _, ext := range []string{".mp3", ".m3u", ".aac", ""} {
		if isHLS(ext) {
			t.Errorf("%q should not be HLS", ext)
		}
	}
}

func TestNeedsFFmpeg(t *testing.T) {
	tests := []struct {
		ext  string
		want bool
	}{
		{ext: ".aac", want: true},
		{ext: ".aacp", want: true},
		{ext: ".opus", want: true},
		{ext: ".mp3", want: false},
		{ext: ".ogg", want: false},
	}

	for _, tt := range tests {
		if got := needsFFmpeg(tt.ext); got != tt.want {
			t.Errorf("needsFFmpeg(%q) = %v, want %v", tt.ext, got, tt.want)
		}
	}
}

func TestSupportedExtsIncludesAACP(t *testing.T) {
	if !SupportedExts[".aacp"] {
		t.Fatal("SupportedExts[.aacp] = false, want true")
	}
}

func TestOpenSourceClassifiesHTTPResponse(t *testing.T) {
	tests := []struct {
		name     string
		chunked  bool
		icy      bool
		prefetch bool
		live     bool
	}{
		{name: "chunked radio", chunked: true, icy: true, prefetch: true, live: true},
		{name: "finite chunked file", chunked: true, prefetch: true},
		{name: "content length"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "audio/mpeg")
				if tt.icy {
					w.Header().Set("Icy-Name", "Test Radio")
				}
				if tt.chunked {
					w.WriteHeader(http.StatusOK)
					w.(http.Flusher).Flush()
					<-r.Context().Done()
					return
				}
				_, _ = w.Write([]byte("finite audio"))
			}))
			defer server.Close()

			src, err := openSource(server.URL, nil)
			if err != nil {
				t.Fatalf("openSource: %v", err)
			}
			defer src.body.Close()
			if src.prefetch != tt.prefetch || src.live != tt.live {
				t.Fatalf("prefetch/live = %v/%v, want %v/%v (Content-Length %d)", src.prefetch, src.live, tt.prefetch, tt.live, src.contentLength)
			}
		})
	}
}

// AIFF is admitted unconditionally and decoded only through optional FFmpeg,
// like the other FFmpeg formats, so it is refused over SSH (#58).
func TestAIFFIsAnFFmpegFormat(t *testing.T) {
	for _, ext := range []string{".aif", ".aiff", ".aifc"} {
		if !SupportedExts[ext] {
			t.Errorf("SupportedExts[%q] = false, want true", ext)
		}
		if !needsFFmpeg(ext) {
			t.Errorf("needsFFmpeg(%q) = false, want true", ext)
		}
	}
}

// Without FFmpeg a listed AIFF file fails with the same clear message as the
// other optional formats (#58).
func TestAIFFWithoutFFmpegSaysFFmpegIsRequired(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	_, _, err := decodeFFmpegLocal(filepath.Join(t.TempDir(), "song.aiff"), 44100, 16)
	if err == nil || !strings.Contains(err.Error(), "ffmpeg is required to play .aiff files") {
		t.Fatalf("decodeFFmpegLocal error = %v, want the ffmpeg-required message", err)
	}
}

// Radio servers advertise raw FLAC under the legacy x- aliases as well as the
// registered type, often with parameters. Each must select the native FLAC
// decoder; Ogg types keep their own route.
func TestExtFromContentTypeFLACAliases(t *testing.T) {
	tests := []struct {
		ct   string
		want string
	}{
		{ct: "audio/flac", want: ".flac"},
		{ct: "audio/x-flac", want: ".flac"},
		{ct: "application/x-flac", want: ".flac"},
		{ct: "Audio/X-FLAC; charset=utf-8", want: ".flac"},
		{ct: " application/x-flac ;rate=44100", want: ".flac"},
		{ct: "audio/ogg", want: ".ogg"},
		{ct: "application/ogg; codecs=flac", want: ".ogg"},
		{ct: "audio/x-flac-other", want: ""},
		{ct: "text/html", want: ""},
	}
	for _, tt := range tests {
		if got := extFromContentType(tt.ct); got != tt.want {
			t.Errorf("extFromContentType(%q) = %q, want %q", tt.ct, got, tt.want)
		}
	}
}

// An extensionless live radio URL that sends raw FLAC under either x- alias
// is decoded by the native FLAC decoder, not handed to optional FFmpeg. A URL
// extension still takes precedence over the Content-Type.
func TestLiveRadioFLACAliasUsesNativeDecoder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX shell fixtures")
	}
	const left, right = 8192, -8192
	body := syntheticFLAC(t, 44100, 4096, left, right)

	tests := []struct {
		name       string
		urlPath    string
		ct         string
		wantNative bool
	}{
		{name: "audio/x-flac", urlPath: "/stream", ct: "audio/x-flac", wantNative: true},
		{name: "application/x-flac with parameter", urlPath: "/live", ct: "application/x-flac; charset=binary", wantNative: true},
		{name: "ogg extension keeps precedence", urlPath: "/stream.ogg", ct: "audio/x-flac", wantNative: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			argsPath := filepath.Join(dir, "ffmpeg-args")
			writeExecutable(t, filepath.Join(dir, "ffmpeg"), `#!/bin/sh
printf '%s\n' "$*" >> "$FFMPEG_ARGS"
printf '\000\100\000\300'
`)
			t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
			t.Setenv("FFMPEG_ARGS", argsPath)

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", tt.ct)
				w.Header().Set("Icy-Name", "Synthetic FLAC Radio")
				w.(http.Flusher).Flush()
				_, _ = w.Write(body)
			}))
			t.Cleanup(srv.Close)

			p := &Player{sr: beep.SampleRate(44100), bitDepth: 16}
			tp, err := p.buildPipeline(srv.URL + tt.urlPath)
			if err != nil {
				t.Fatalf("buildPipeline() error = %v", err)
			}
			defer tp.close()

			_, statErr := os.Stat(argsPath)
			ffmpegRan := statErr == nil
			_, isFFmpeg := tp.decoder.(*ffmpegPipeStreamer)
			if !tt.wantNative {
				if !ffmpegRan || !isFFmpeg {
					t.Fatalf("decoder = %T, ffmpeg ran = %v; want the existing FFmpeg fallback", tp.decoder, ffmpegRan)
				}
				return
			}
			if ffmpegRan || isFFmpeg {
				t.Fatalf("decoder = %T, ffmpeg ran = %v; want native FLAC", tp.decoder, ffmpegRan)
			}
			if !tp.live || tp.seekable {
				t.Errorf("live/seekable = %v/%v, want true/false", tp.live, tp.seekable)
			}
			if f := tp.format; f.SampleRate != 44100 || f.NumChannels != 2 || f.Precision != 2 {
				t.Errorf("format = %+v, want the synthetic STREAMINFO (44100 Hz, 2 ch, 16-bit)", f)
			}
			if !streamsStereo(tp.stream, 2*time.Second) {
				t.Error("native FLAC pipeline produced no decoded left>0/right<0 samples")
			}
		})
	}
}

// streamsStereo drains s until it ends or the deadline passes and reports
// whether any sample carried the synthetic positive-left, negative-right pair.
func streamsStereo(s beep.Streamer, timeout time.Duration) bool {
	buf := make([][2]float64, 512)
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		n, ok := s.Stream(buf)
		for _, smp := range buf[:n] {
			if smp[0] > 0 && smp[1] < 0 {
				return true
			}
		}
		if !ok {
			return false
		}
		time.Sleep(time.Millisecond)
	}
	return false
}

// syntheticFLAC builds a minimal raw FLAC stream: a STREAMINFO block and one
// frame of two constant 16-bit subframes.
func syntheticFLAC(t *testing.T, sampleRate, blockSize int, left, right int16) []byte {
	t.Helper()
	if sampleRate != 44100 || blockSize < 257 || blockSize > 65536 {
		t.Fatalf("syntheticFLAC supports 44100 Hz and 16-bit block-size codes only")
	}
	out := []byte("fLaC")
	out = append(out, 0x80, 0x00, 0x00, 34) // last block, STREAMINFO, length 34
	out = binary.BigEndian.AppendUint16(out, uint16(blockSize))
	out = binary.BigEndian.AppendUint16(out, uint16(blockSize))
	out = append(out, 0, 0, 0, 0, 0, 0) // unknown min/max frame size
	packed := uint64(sampleRate)<<44 | uint64(2-1)<<41 | uint64(16-1)<<36 | uint64(blockSize)
	out = binary.BigEndian.AppendUint64(out, packed)
	out = append(out, make([]byte, 16)...) // MD5 unset

	frame := []byte{
		0xFF, 0xF8, // sync, fixed block size
		0x79, // 16-bit block size follows; 44.1 kHz
		0x18, // two independent channels; 16-bit samples
		0x00, // frame number 0
	}
	frame = binary.BigEndian.AppendUint16(frame, uint16(blockSize-1))
	frame = append(frame, flacCRC8(frame))
	for _, v := range []int16{left, right} {
		frame = append(frame, 0x00) // constant subframe, no wasted bits
		frame = binary.BigEndian.AppendUint16(frame, uint16(v))
	}
	frame = binary.BigEndian.AppendUint16(frame, flacCRC16(frame))
	return append(out, frame...)
}

func flacCRC8(b []byte) byte {
	var crc byte
	for _, c := range b {
		crc ^= c
		for range 8 {
			if crc&0x80 != 0 {
				crc = crc<<1 ^ 0x07
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}

func flacCRC16(b []byte) uint16 {
	var crc uint16
	for _, c := range b {
		crc ^= uint16(c) << 8
		for range 8 {
			if crc&0x8000 != 0 {
				crc = crc<<1 ^ 0x8005
			} else {
				crc <<= 1
			}
		}
	}
	return crc
}
