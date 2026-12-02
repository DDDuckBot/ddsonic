package resolve

// ddsonic: YouTube was retired. Every public way into the resolver refuses
// a YouTube address or search, before yt-dlp or the network is reached, and
// a playlist file that still names one keeps it as written.

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/bjarneo/cliamp/internal/ytdlp/ytdlptest"
	"github.com/bjarneo/cliamp/internal/ytretired"
)

var youtubeRefs = []string{
	"https://www.youtube.com/watch?v=dQw4w9WgXcQ",
	"http://youtube.com/watch?v=x&list=RDx",
	"HTTPS://YOUTU.BE/x",
	"https://m.youtube.com/watch?v=x",
	"https://music.youtube.com/watch?v=x&list=PLx",
	"https://www.youtube-nocookie.com/embed/x",
	"ytsearch1:never gonna",
	"ytsearch10:never gonna",
}

func TestYouTubeIsRefusedWithoutARun(t *testing.T) {
	fake := ytdlptest.Install(t, `{"url":"https://example.com/a","title":"A"}`+"\n")
	dir := t.TempDir()
	for _, ref := range youtubeRefs {
		calls := map[string]func() error{
			"Args":               func() error { _, err := Args([]string{ref}); return err },
			"Args, after a file": func() error { _, err := Args([]string{filepath.Join(dir, "missing.mp3"), ref}); return err },
			"URL":                func() error { _, err := URL(ref); return err },
			"Remote":             func() error { _, err := Remote([]string{ref}); return err },
			"ResolveYTDLBatch":   func() error { _, err := ResolveYTDLBatch(ref, 0, 10); return err },
			"DownloadYTDL":       func() error { _, err := DownloadYTDL(ref, dir); return err },
		}
		for name, call := range calls {
			if err := call(); !errors.Is(err, ytretired.ErrRetired) {
				t.Errorf("%s(%q) = %v, want the retirement", name, ref, err)
			}
		}
	}
	if runs := fake.Runs(t); len(runs) != 0 {
		t.Errorf("yt-dlp ran for a YouTube reference: %q", runs)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("a refused Save wrote %d entries", len(entries))
	}
}

// A playlist file written before the retirement loads as it is: its YouTube
// entries stay in their place, as written, for playback to refuse, and
// nothing is resolved, substituted or written back.
func TestPlaylistFileKeepsItsYouTubeEntries(t *testing.T) {
	fake := ytdlptest.Install(t, "")
	dir := t.TempDir()
	song := filepath.Join(dir, "song.mp3")
	if err := os.WriteFile(song, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	m3u := filepath.Join(dir, "mix.m3u")
	body := "#EXTM3U\n#EXTINF:212,Rick Astley - Never Gonna Give You Up\nhttps://www.youtube.com/watch?v=dQw4w9WgXcQ\nsong.mp3\nhttps://music.youtube.com/watch?v=x\n"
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
	want := []string{"https://www.youtube.com/watch?v=dQw4w9WgXcQ", song, "https://music.youtube.com/watch?v=x"}
	if len(paths) != len(want) || paths[0] != want[0] || paths[1] != want[1] || paths[2] != want[2] || len(r.Pending) != 0 {
		t.Errorf("tracks %q, pending %q; want %q and none pending", paths, r.Pending, want)
	}
	if got, _ := os.ReadFile(m3u); string(got) != body {
		t.Errorf("the playlist file changed:\n%s", got)
	}
	if runs := fake.Runs(t); len(runs) != 0 {
		t.Errorf("yt-dlp ran: %q", runs)
	}
}

// Other sites yt-dlp plays keep their route: classified for yt-dlp, not
// refused.
func TestNonYouTubeYTDLRoutesStay(t *testing.T) {
	for _, u := range []string{"https://soundcloud.com/artist/track", "https://artist.bandcamp.com/track/t", "scsearch1:x"} {
		r, err := Args([]string{u})
		if err != nil || len(r.Pending) != 1 || r.Pending[0] != u {
			t.Errorf("Args(%q) = %+v, %v; want it pending for yt-dlp", u, r, err)
		}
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
