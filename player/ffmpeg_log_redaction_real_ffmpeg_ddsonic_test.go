package player

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/applog"
)

// #139: the actual FFmpeg echoes the address it opened, credentials and
// all, into the error the player returns. The app log keeps the cause
// and not the credentials. Loopback only; the credentials are synthetic.
// Skipped unless DDSONIC_REAL_FFMPEG=1 (gapless_seam_real_ffmpeg_ddsonic_test.go):
//
//	DDSONIC_REAL_FFMPEG=1 go test -count=1 -run TestRealFFmpegDiagnosticsLog -v ./player/
func TestRealFFmpegDiagnosticsLogWithoutCredentials(t *testing.T) {
	requireRealFFmpeg(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/live/index.m3u8":
			// A playlist whose segment is signed and gone.
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			fmt.Fprint(w, "#EXTM3U\n#EXT-X-TARGETDURATION:2\n#EXT-X-MEDIA-SEQUENCE:1\n#EXTINF:2.0,\nseg1.ts?token=SYNTHSEGTOKEN\n#EXT-X-ENDLIST\n")
		case "/srt/index.m3u8":
			// A playlist whose segment is an SRT address FFmpeg may not
			// open from HLS; FFmpeg's refusal echoes it.
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			fmt.Fprint(w, "#EXTM3U\n#EXT-X-TARGETDURATION:2\n#EXTINF:2.0,\nsrt://127.0.0.1:9/?passphrase=SYNTHPHRASE\n#EXT-X-ENDLIST\n")
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")

	for _, c := range []struct{ name, url, cause string }{
		{"playlist gone", "http://synthuser:synthpass@" + host + "/gone/index.m3u8?sig=SYNTHSIG&station=7", "404 Not Found"},
		{"encoded userinfo", "http://synth%40user:synth%3Apass@" + host + "/gone/index.m3u8?X-Amz-Signature=SYNTHSIG", "404 Not Found"},
		// FFmpeg resolves the segment against the playlist, userinfo included.
		{"segment gone", "http://synthuser:synthpass@" + host + "/live/index.m3u8?sig=SYNTHSIG", "Error when loading first segment 'http://<redacted>@" + host + "/live/seg1.ts?token=<redacted>'"},
		{"SRT segment refused", "http://" + host + "/srt/index.m3u8", "srt://127.0.0.1:9/?passphrase=<redacted> is not in allowed_segment_extensions"},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := openFFmpegURL(c.url)
			if err == nil {
				t.Fatal("FFmpeg opened a gone address")
			}
			raw := err.Error()
			// The control: FFmpeg's own diagnostic does echo the input.
			if !strings.Contains(raw, "SYNTHSIG") && !strings.Contains(raw, "synthpass") && !strings.Contains(raw, "synth%3Apass") && !strings.Contains(raw, "SYNTHPHRASE") {
				t.Skipf("this FFmpeg did not echo the address, nothing to redact: %q", raw)
			}
			path := filepath.Join(t.TempDir(), "ddsonic.log")
			closeLog, ierr := applog.Init(path, applog.LevelInfo)
			if ierr != nil {
				t.Fatal(ierr)
			}
			applog.Error("%s: %v", "Couldn't open Synth FM: check the connection or address", err) // as newShortError
			if cerr := closeLog(); cerr != nil {
				t.Fatal(cerr)
			}
			b, _ := os.ReadFile(path)
			log := string(b)
			for _, secret := range []string{"synthuser", "synthpass", "synth%40user", "synth%3Apass", "SYNTHSIG", "SYNTHSEGTOKEN", "SYNTHPHRASE"} {
				if strings.Contains(log, secret) {
					t.Errorf("log keeps %q:\n%s", secret, log)
				}
			}
			for _, kept := range []string{host, "ffmpeg decode: exit status", c.cause} {
				if !strings.Contains(log, kept) {
					t.Errorf("log lost %q:\n%s", kept, log)
				}
			}
			t.Logf("raw FFmpeg error is %d bytes; log line kept the cause", len(raw))
		})
	}
}

// openFFmpegURL opens url as the player opens an HLS station
// (decodeFFmpegURLStream) and returns its start error.
func openFFmpegURL(url string) error {
	d, _, err := decodeFFmpegStream(url, 44100, 16)
	if err != nil {
		return err
	}
	defer d.Close()
	if err := d.waitForInitialAudio(ffmpegPipeTimeout); err != nil {
		return &FFmpegURLError{Err: err}
	}
	return nil
}

// #139: real FFmpeg's stderr, where the stderr cap cuts inside the user
// name or password it echoes. Filler written first stands in for the
// earlier diagnostics of a long run, so the cap lands at the cut. The cut
// line is dropped whole, and the log keeps neither credential prefix.
func TestRealFFmpegStderrCapCutKeepsNoCredentialPrefix(t *testing.T) {
	requireRealFFmpeg(t)
	srv := httptest.NewServer(http.NotFoundHandler())
	defer srv.Close()
	input := "http://synthuser:synthpass@" + strings.TrimPrefix(srv.URL, "http://") + "/gone/index.m3u8?sig=SYNTHSIG"
	run := func(filler string) (*limitedBuffer, error) {
		cmd := exec.Command("ffmpeg", "-i", input, "-f", "s16le", "-acodec", "pcm_s16le", "-ar", "44100", "-ac", "2", "-loglevel", "error", "pipe:1")
		p := newFFmpegProcess(cmd)
		_, _ = p.stderr.Write([]byte(filler))
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		return p.stderr, p.wait()
	}
	whole, err := run("")
	raw := whole.String()
	if err == nil || !strings.Contains(raw, "synthuser:synthpass@") {
		t.Skipf("this FFmpeg did not echo the userinfo, nothing to cut: %v", err)
	}
	for _, c := range []struct{ name, cutAfter string }{
		{"cut inside the user name", "synthu"},
		{"cut inside the password", "synthuser:synthpa"},
	} {
		t.Run(c.name, func(t *testing.T) {
			cut := strings.Index(raw, c.cutAfter) + len(c.cutAfter)
			pad := subprocessStderrLimit - cut
			filler := strings.Repeat(strings.Repeat("w", 63)+"\n", pad/64)
			if r := pad % 64; r > 0 {
				filler += strings.Repeat("w", r-1) + "\n"
			}
			if kept := (filler + raw)[:subprocessStderrLimit]; !strings.HasSuffix(kept, c.cutAfter) {
				t.Fatalf("fixture cap lands at %q", kept[len(kept)-20:])
			}
			_, err := run(filler)
			if err == nil {
				t.Fatal("FFmpeg opened a gone address")
			}
			path := filepath.Join(t.TempDir(), "ddsonic.log")
			closeLog, ierr := applog.Init(path, applog.LevelInfo)
			if ierr != nil {
				t.Fatal(ierr)
			}
			applog.Error("%s: %v", "Couldn't open Synth FM: check the connection or address", err)
			if cerr := closeLog(); cerr != nil {
				t.Fatal(cerr)
			}
			b, _ := os.ReadFile(path)
			log := string(b)
			for _, secret := range []string{"synthu", "synthpa", "SYNTHSIG"} {
				if strings.Contains(log, secret) {
					t.Errorf("log keeps %q", secret)
				}
			}
			// The complete lines before the cut stay: here FFmpeg's first
			// error, which precedes the echo. FFmpeg's [name @ 0x…] prefix
			// differs between runs.
			firstLine, _, _ := strings.Cut(raw, "\n")
			if i := strings.LastIndex(firstLine, "] "); i >= 0 {
				firstLine = firstLine[i+2:]
			}
			if strings.Contains(firstLine, "synthu") {
				firstLine = ""
			}
			for _, kept := range []string{"ffmpeg decode: exit status", "[stderr truncated]", firstLine} {
				if !strings.Contains(log, kept) {
					t.Errorf("log lost %q", kept)
				}
			}
			t.Logf("real stderr %d bytes, cut at byte %d of it; first line kept: %t", len(raw), cut, firstLine != "")
		})
	}
}
