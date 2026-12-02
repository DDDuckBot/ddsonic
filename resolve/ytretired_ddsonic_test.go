package resolve

// ddsonic: YouTube was retired, and with yt-dlp so were the other web pages
// it played (internal/pageretired). Every public way into the resolver
// refuses such an address or search before the network is reached, and a
// playlist file that still names one keeps it as written.

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/bjarneo/cliamp/internal/pageretired"
	"github.com/bjarneo/cliamp/internal/ytretired"
)

var retiredRefs = map[string]error{
	"https://www.youtube.com/watch?v=dQw4w9WgXcQ":   ytretired.ErrRetired,
	"http://youtube.com/watch?v=x&list=RDx":         ytretired.ErrRetired,
	"HTTPS://YOUTU.BE/x":                            ytretired.ErrRetired,
	"https://m.youtube.com/watch?v=x":               ytretired.ErrRetired,
	"https://music.youtube.com/watch?v=x&list=PLx":  ytretired.ErrRetired,
	"https://www.youtube-nocookie.com/embed/x":      ytretired.ErrRetired,
	"ytsearch1:never gonna":                         ytretired.ErrRetired,
	"ytsearch10:never gonna":                        ytretired.ErrRetired,
	"https://soundcloud.com/artist/track":           pageretired.ErrRetired,
	"https://soundcloud.com/artist/sets/a-playlist": pageretired.ErrRetired,
	"HTTPS://ARTIST.BANDCAMP.COM/album/name":        pageretired.ErrRetired,
	"https://www.mixcloud.com/creator/show-name/":   pageretired.ErrRetired,
	"https://music.163.com/#/song?id=1973665667":    pageretired.ErrRetired,
	"https://www.bilibili.com/video/BV1xxxxxxxxx":   pageretired.ErrRetired,
	"https://space.bilibili.com/1/lists/2":          pageretired.ErrRetired,
	"https://b23.tv/abc":                            pageretired.ErrRetired,
	"scsearch1:lofi beats":                          pageretired.ErrRetired,
}

// noNetwork makes every request the resolver's clients send fail, and
// returns the URLs they were asked for.
func noNetwork(t *testing.T) func() []string {
	t.Helper()
	var mu sync.Mutex
	var asked []string
	rt := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		asked = append(asked, r.URL.String())
		mu.Unlock()
		return nil, errors.New("offline test: no network")
	})
	oldHTTP, oldSniff := httpClient, sniffClient
	httpClient, sniffClient = &http.Client{Transport: rt}, &http.Client{Transport: rt}
	t.Cleanup(func() { httpClient, sniffClient = oldHTTP, oldSniff })
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), asked...)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestRetiredReferencesAreRefusedOffline(t *testing.T) {
	asked := noNetwork(t)
	dir := t.TempDir()
	for ref, want := range retiredRefs {
		calls := map[string]func() error{
			"Args":               func() error { _, err := Args([]string{ref}); return err },
			"Args, after a file": func() error { _, err := Args([]string{filepath.Join(dir, "missing.mp3"), ref}); return err },
			"URL":                func() error { _, err := URL(ref); return err },
			"Remote":             func() error { _, err := Remote([]string{ref}); return err },
		}
		for name, call := range calls {
			if err := call(); !errors.Is(err, want) {
				t.Errorf("%s(%q) = %v, want %v", name, ref, err, want)
			}
		}
	}
	if got := asked(); len(got) != 0 {
		t.Errorf("a retired reference reached the network: %q", got)
	}
}

// A direct audio stream, an HLS stream or a podcast feed on another host is
// not a page: it is classified as before, not refused.
func TestDirectStreamsAreNotRetired(t *testing.T) {
	noNetwork(t)
	for _, u := range []string{
		"https://stream.example.org/radio.mp3",
		"https://cf-media.sndcdn.com/abc.128.mp3",
		"https://stream.example.org/live/index.m3u8",
	} {
		r, err := Args([]string{u})
		if err != nil || len(r.Pending)+len(r.Tracks) != 1 {
			t.Errorf("Args(%q) = %+v, %v; want it kept", u, r, err)
		}
	}
}

// A playlist file written before the retirement loads as it is: its YouTube
// and page entries stay in their place, as written, for playback to refuse,
// and nothing is resolved, fetched, substituted or written back.
func TestPlaylistFileKeepsItsRetiredEntries(t *testing.T) {
	asked := noNetwork(t)
	dir := t.TempDir()
	song := filepath.Join(dir, "song.mp3")
	if err := os.WriteFile(song, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	m3u := filepath.Join(dir, "mix.m3u")
	body := "#EXTM3U\n#EXTINF:212,Rick Astley - Never Gonna Give You Up\nhttps://www.youtube.com/watch?v=dQw4w9WgXcQ\nsong.mp3\nhttps://soundcloud.com/artist/track\nhttps://music.youtube.com/watch?v=x\nscsearch1:lofi beats\n"
	if err := os.WriteFile(m3u, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := Args([]string{m3u})
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, tr := range r.Tracks {
		paths = append(paths, tr.Path)
	}
	want := []string{"https://www.youtube.com/watch?v=dQw4w9WgXcQ", song, "https://soundcloud.com/artist/track", "https://music.youtube.com/watch?v=x", "scsearch1:lofi beats"}
	if len(paths) != len(want) || len(r.Pending) != 0 {
		t.Fatalf("tracks %q, pending %q; want %q and none pending", paths, r.Pending, want)
	}
	for i := range want {
		if paths[i] != want[i] {
			t.Errorf("track %d = %q, want %q", i, paths[i], want[i])
		}
	}
	if got, _ := os.ReadFile(m3u); string(got) != body {
		t.Errorf("the playlist file changed:\n%s", got)
	}
	if got := asked(); len(got) != 0 {
		t.Errorf("loading the playlist reached the network: %q", got)
	}
}

// A YouTube search in a playlist file stays as written: it is not taken for
// a file beside the playlist.
func TestPlaylistFileKeepsAYouTubeSearch(t *testing.T) {
	dir := t.TempDir()
	m3u := filepath.Join(dir, "mix.m3u")
	if err := os.WriteFile(m3u, []byte("ytsearch1:never gonna\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := Args([]string{m3u})
	if err != nil || len(r.Tracks) != 1 || r.Tracks[0].Path != "ytsearch1:never gonna" {
		t.Errorf("Args = %+v, %v; want the entry as written", r, err)
	}
}
