package player

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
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
	} {
		t.Run(c.name, func(t *testing.T) {
			err := openFFmpegURL(c.url)
			if err == nil {
				t.Fatal("FFmpeg opened a gone address")
			}
			raw := err.Error()
			// The control: FFmpeg's own diagnostic does echo the input.
			if !strings.Contains(raw, "SYNTHSIG") && !strings.Contains(raw, "synthpass") && !strings.Contains(raw, "synth%3Apass") {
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
			for _, secret := range []string{"synthuser", "synthpass", "synth%40user", "synth%3Apass", "SYNTHSIG", "SYNTHSEGTOKEN"} {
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
