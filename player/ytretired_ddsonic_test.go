package player

// ddsonic: YouTube was retired, and with yt-dlp so were the other web pages
// it played. Such an address that still reaches the player (a playlist file,
// the resume state, an old catalog row) is refused on every route, before
// the network is reached.

import (
	"errors"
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
