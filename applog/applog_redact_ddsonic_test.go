package applog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ddsonic (#139): FFmpeg's stderr echoes the URL it opened. The log file
// keeps the cause and the address's host and path, not its credentials;
// the footer, which shows what the caller wrote, is unchanged.
func TestLogFileOmitsURLCredentialsFromFFmpegDiagnostics(t *testing.T) {
	reset(t)
	path := filepath.Join(t.TempDir(), "ddsonic.log")
	closeFn, err := Init(path, LevelInfo)
	if err != nil {
		t.Fatalf("Init: %v", err)
	}
	const stderr = "[hls @ 0x55d1] Opening 'https://synthuser:synthpass@127.0.0.1:8443/live/index.m3u8?sig=SYNTHSIG&station=7' for reading\n" +
		"[https @ 0x55d2] HTTP error 404 Not Found\n" +
		"[in#0 @ 0x55d3] Error opening input: Server returned 404 Not Found\n" +
		"Error opening input file https://synthuser:synthpass@127.0.0.1:8443/live/index.m3u8?sig=SYNTHSIG&station=7.\n" +
		"Error opening input files: Server returned 404 Not Found"
	Error("Couldn't open Synth FM: check the connection or address: ffmpeg decode: exit status 1: %s", stderr)
	UserError("raw %s", "https://synthuser:synthpass@127.0.0.1/x?sig=SYNTHSIG")
	if err := closeFn(); err != nil {
		t.Fatalf("close: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	for _, secret := range []string{"synthuser", "synthpass", "SYNTHSIG"} {
		if strings.Contains(got, secret) {
			t.Errorf("log file keeps %q:\n%s", secret, got)
		}
	}
	for _, kept := range []string{"127.0.0.1:8443/live/index.m3u8", "station=7", "HTTP error 404 Not Found", "Server returned 404 Not Found", "sig=<redacted>"} {
		if !strings.Contains(got, kept) {
			t.Errorf("log file lost %q:\n%s", kept, got)
		}
	}
	footer := Drain()
	if len(footer) != 1 || footer[0].Text != "raw https://synthuser:synthpass@127.0.0.1/x?sig=SYNTHSIG" {
		t.Errorf("footer changed: %+v", footer)
	}
}
