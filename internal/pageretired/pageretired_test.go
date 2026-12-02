package pageretired

import (
	"errors"
	"testing"
)

func TestIs(t *testing.T) {
	pages := []string{
		"https://soundcloud.com/artist/track",
		"http://soundcloud.com/artist/sets/x",
		"HTTPS://SoundCloud.com/artist/track",
		"https://www.soundcloud.com/artist/track",
		"https://m.soundcloud.com/artist/track",
		"https://www.mixcloud.com/creator/show/",
		"https://music.163.com/#/song?id=1973665667",
		"https://artist.bandcamp.com/album/name",
		"https://bandcamp.com/discover",
		"https://www.bilibili.com/video/BV1xxxxxxxxx",
		"https://space.bilibili.com/1/lists/2",
		"https://b23.tv/abc",
		"https://soundcloud.com./artist/track",
		"https://soundcloud.com:443/artist/track",
		"https://user@soundcloud.com/artist/track",
		"https://soundcloud.com/artist/%zz", // net/url rejects the escape
		"  https://soundcloud.com/artist/track  ",
		"scsearch:lofi beats",
		"scsearch1:lofi beats",
		"scsearch50:trending",
		"SCSearch5:x",
	}
	for _, ref := range pages {
		if !Is(ref) {
			t.Errorf("Is(%q) = false, want true", ref)
		}
	}
	other := []string{
		"",
		"/home/me/Music/soundcloud.com.mp3",
		"soundcloud.com/artist/track", // no scheme: a file name
		"https://notsoundcloud.com/x",
		"https://soundcloud.com.example.org/x",
		"https://example.org/?u=https://soundcloud.com/artist/track",
		"https://cf-media.sndcdn.com/x.mp3", // a direct audio URL, not a page
		"https://stream.mixcloud.com/x.m4a", // not one of the page hosts yt-dlp got
		"https://bandcamp.com.example.org/x",
		"https://stream.example.org/radio.mp3",
		"https://stream.example.org/live.m3u8",
		"https://www.youtube.com/watch?v=x", // YouTube's own refusal (internal/ytretired)
		"ytsearch1:x",
		"scsearch",
		"scsearchall:x",
		"spotify:track:4uLU6hMCjMI75M1A2tKUQC",
		"ftp://soundcloud.com/x",
	}
	for _, ref := range other {
		if Is(ref) {
			t.Errorf("Is(%q) = true, want false", ref)
		}
	}
}

func TestRefuse(t *testing.T) {
	err := Refuse("https://soundcloud.com/a/b")
	if !errors.Is(err, ErrRetired) {
		t.Fatalf("Refuse: %v is not ErrRetired", err)
	}
	want := "https://soundcloud.com/a/b: SoundCloud, Mixcloud, Bandcamp, Bilibili and NetEase pages were retired from ddsonic"
	if err.Error() != want {
		t.Fatalf("Refuse: %q, want %q", err.Error(), want)
	}
}
