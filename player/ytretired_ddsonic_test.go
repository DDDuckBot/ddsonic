package player

// ddsonic: YouTube was retired. A YouTube address that still reaches the
// player (a playlist file, the resume state, an old catalog row) is refused
// on every route, before yt-dlp or the network is reached.

import (
	"errors"
	"testing"

	"github.com/bjarneo/cliamp/internal/ytdlp/ytdlptest"
	"github.com/bjarneo/cliamp/internal/ytretired"
)

func TestPlayerRefusesYouTube(t *testing.T) {
	fake := ytdlptest.Install(t, "")
	p := newLoadPlayer()
	for _, ref := range []string{"https://www.youtube.com/watch?v=x", "HTTP://YOUTU.BE/x", "https://music.youtube.com/watch?v=x"} {
		routes := map[string]func() error{
			"Play":        func() error { return p.Play(ref, 0) },
			"Preload":     func() error { return p.Preload(ref, 0) },
			"PlayYTDL":    func() error { return p.PlayYTDL(ref, 0) },
			"PreloadYTDL": func() error { return p.PreloadYTDL(ref, 0) },
		}
		for name, route := range routes {
			if err := route(); !errors.Is(err, ytretired.ErrRetired) {
				t.Errorf("%s(%q) = %v, want the retirement", name, ref, err)
			}
		}
	}
	if runs := fake.Runs(t); len(runs) != 0 {
		t.Errorf("yt-dlp ran: %q", runs)
	}
	if p.current != nil || p.nextPipeline != nil {
		t.Error("a refused track left a pipeline behind")
	}
}
