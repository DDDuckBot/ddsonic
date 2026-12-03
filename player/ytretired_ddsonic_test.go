package player

// ddsonic: YouTube was retired, and with yt-dlp so were the other web pages
// it played. Such an address that still reaches the player (a playlist file,
// the resume state, an old catalog row) is refused on every route, before
// the network is reached; a direct stream is not one.

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/internal/pageretired"
	"github.com/bjarneo/cliamp/internal/ytretired"
)

func TestPlayerRefusesRetiredPages(t *testing.T) {
	p := newQuietPlayer()
	for ref, want := range map[string]error{
		"https://www.youtube.com/watch?v=x":          ytretired.ErrRetired,
		"HTTP://YOUTU.BE/x":                          ytretired.ErrRetired,
		"https://music.youtube.com/watch?v=x":        ytretired.ErrRetired,
		"https://soundcloud.com/artist/track":        pageretired.ErrRetired,
		"HTTPS://Artist.Bandcamp.com/track/t":        pageretired.ErrRetired,
		"https://www.mixcloud.com/creator/show/":     pageretired.ErrRetired,
		"https://music.163.com/#/song?id=1973665667": pageretired.ErrRetired,
		"https://www.bilibili.com/video/BV1x":        pageretired.ErrRetired,
		"scsearch1:lofi beats":                       pageretired.ErrRetired,
	} {
		routes := map[string]func() error{
			"Play":                 func() error { return p.Play(ref, 0) },
			"PlayAtForGeneration":  func() error { return p.PlayAtForGeneration(ref, 0, 0, 0) },
			"Preload":              func() error { return p.Preload(ref, 0) },
			"PreloadForGeneration": func() error { return p.PreloadForGeneration(ref, 0, p.BeginPreload()) },
		}
		for name, route := range routes {
			if err := route(); !errors.Is(err, want) {
				t.Errorf("%s(%q) = %v, want %v", name, ref, err, want)
			}
		}
	}
	if p.current != nil || p.nextPipeline != nil {
		t.Error("a refused track left a pipeline behind")
	}
}

// A direct HLS address is not a page: with the pages refused, it still opens
// through FFmpeg from its URL, as before. The FFmpeg here is a synthetic
// stand-in that records its arguments and writes PCM, so nothing is fetched.
func TestDirectHLSStillOpensThroughFFmpeg(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX shell fixtures")
	}
	dir := t.TempDir()
	args := filepath.Join(dir, "args")
	writeExecutable(t, filepath.Join(dir, "ffmpeg"), "#!/bin/sh\nprintf '%s\\n' \"$@\" > '"+args+"'\nhead -c 4096 /dev/zero\nexec sleep 30\n")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	for _, url := range []string{
		"https://stream.example.org/live/index.m3u8",
		"https://cdn.example.org/radio/playlist.m3u8?token=x",
	} {
		p := newQuietPlayer()
		tp, err := p.buildPipeline(url)
		if err != nil {
			t.Fatalf("buildPipeline(%q): %v", url, err)
		}
		if _, ok := tp.decoder.(*ffmpegPipeStreamer); !ok {
			t.Errorf("%s: decoder %T, want FFmpeg reading the URL", url, tp.decoder)
		}
		if tp.livePrefetch == nil {
			t.Errorf("%s: no live prefetch, want the network pipeline", url)
		}
		tp.close()
		got, err := os.ReadFile(args)
		if err != nil {
			t.Fatal(err)
		}
		if lines := strings.Split(string(got), "\n"); !slices.Contains(lines, "-i") || !slices.Contains(lines, url) {
			t.Errorf("%s: FFmpeg ran with %q, want -i and the URL", url, lines)
		}
	}
}
