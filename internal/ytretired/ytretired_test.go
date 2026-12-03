package ytretired

import (
	"errors"
	"testing"
)

func TestIs(t *testing.T) {
	youtube := []string{
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ",
		"http://youtube.com/watch?v=x",
		"HTTPS://WWW.YOUTUBE.COM/watch?v=x",
		"Https://YouTu.be/x",
		"https://m.youtube.com/watch?v=x",
		"https://music.youtube.com/watch?v=x&list=RDAMVMx",
		"https://music.youtube.com/playlist?list=PLx",
		"https://youtu.be/x?t=42",
		"https://www.youtube-nocookie.com/embed/x",
		"https://www.youtubekids.com/watch?v=x",
		"https://youtube.com./watch?v=x",
		"https://youtube.com:443/watch?v=x",
		"https://user@youtube.com/watch?v=x",
		"https://youtube.com/watch?v=%zz", // net/url rejects the escape
		"  https://youtu.be/x  ",
		"ytsearch:never gonna",
		"ytsearch1:never gonna",
		"ytsearch10:never gonna",
		"YTSearch5:x",
		"ytsearchdate5:x",
		"ytsearchall:x",
	}
	for _, ref := range youtube {
		if !Is(ref) {
			t.Errorf("Is(%q) = false, want true", ref)
		}
	}
	other := []string{
		"",
		"/home/me/Music/youtube.com.mp3",
		"youtube.com/watch?v=x", // no scheme: a file name
		"https://notyoutube.com/watch?v=x",
		"https://youtube.com.example.org/x",
		"https://example.org/?u=https://youtube.com/watch?v=x",
		"https://soundcloud.com/artist/track",
		"https://artist.bandcamp.com/track/t",
		"https://stream.example.org/radio.mp3",
		"scsearch10:x",
		"ytsearch",
		"ytsearch-x:y",
		"spotify:track:4uLU6hMCjMI75M1A2tKUQC",
		"ftp://youtube.com/x",
	}
	for _, ref := range other {
		if Is(ref) {
			t.Errorf("Is(%q) = true, want false", ref)
		}
	}
}

func TestRefuse(t *testing.T) {
	err := Refuse("https://youtu.be/x")
	if !errors.Is(err, ErrRetired) {
		t.Fatalf("Refuse does not wrap ErrRetired: %v", err)
	}
	if want := "https://youtu.be/x: YouTube and YouTube Music were retired from ddsonic"; err.Error() != want {
		t.Errorf("Refuse = %q, want %q", err, want)
	}
}
