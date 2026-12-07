//go:build !windows

// ddsonic: tests for reading a station file the listener picks to import
// into Radio → Favorites (station_file_ddsonic.go). Synthetic data only.

package resolve

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/playlist"
)

func stationLines(tracks []playlist.Track) []string {
	out := make([]string, len(tracks))
	for i, t := range tracks {
		out[i] = t.Title + "|" + t.Path
	}
	return out
}

func writeStationFile(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// A station file is read by its name's extension: TOML's [[station]]
// sections (radios.toml's and an export's shape), an M3U or M3U8
// playlist's entries with their #EXTINF titles, a PLS playlist's numbered
// entries. Entries are as written: a relative path is not made a path
// beside the file, nothing is fetched, and no entry is checked here.
func TestStationFileReadsEachFormat(t *testing.T) {
	cases := []struct {
		name, content string
		want          []string
	}{
		{"mine.toml", "# kept\n[[station]]\nname = \"One\"\nurl = \"https://one.example/live\"\n\n[[station]]\nurl = \"https://untitled.example/live\"\n",
			[]string{"One|https://one.example/live", "|https://untitled.example/live"}},
		{"list.M3U", "\xef\xbb\xbf#EXTM3U\r\n#EXTINF:-1,Two FM\r\nhttp://two.example/s\r\nsong.mp3\r\n",
			[]string{"Two FM|http://two.example/s", "|song.mp3"}},
		{"list.m3u8", "#EXTINF:-1,Três\nhttps://tres.example/s\n",
			[]string{"Três|https://tres.example/s"}},
		{"list.pls", "[playlist]\nFile2=https://b.example/s\nTitle2=B\nFile1=https://a.example/s\nNumberOfEntries=2\n",
			[]string{"|https://a.example/s", "B|https://b.example/s"}},
	}
	for _, c := range cases {
		got, err := StationFile(writeStationFile(t, c.name, c.content))
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if !slices.Equal(stationLines(got), c.want) {
			t.Errorf("%s = %v, want %v", c.name, stationLines(got), c.want)
		}
	}
}

// Only a regular file, of a known kind and no bigger than a playlist
// needs, is read: a folder, a named pipe (which would wait for a writer),
// a missing file, another extension and an oversized file are refused,
// each with an error that does not quote the file's contents.
func TestStationFileRefusesWhatIsNoStationFile(t *testing.T) {
	dir := t.TempDir()
	folder := filepath.Join(dir, "folder.m3u")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	fifo := filepath.Join(dir, "pipe.pls")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	big := writeStationFile(t, "big.m3u", "#EXTM3U\n"+strings.Repeat("https://big.example/s?secretvalue\n", 40000))
	for _, path := range []string{folder, fifo, filepath.Join(dir, "missing.toml"), writeStationFile(t, "notes.txt", "https://x.example/s\n"), big} {
		done := make(chan error, 1)
		go func() { _, err := StationFile(path); done <- err }()
		select {
		case err := <-done:
			if err == nil {
				t.Errorf("%s read, want it refused", filepath.Base(path))
			} else if strings.Contains(err.Error(), "secretvalue") || strings.Contains(err.Error(), "x.example") {
				t.Errorf("%s: error %q quotes the contents", filepath.Base(path), err)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("%s: still reading, want it refused at once", filepath.Base(path))
		}
	}
}

// An HLS playlist, a stream's own media or master playlist, is no station
// list: it is refused as a whole, so its segments or variants never become
// stations. A regular M3U8 station list with #EXTM3U and #EXTINF reads.
func TestStationFileRefusesHLSPlaylists(t *testing.T) {
	media := "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:10\n#EXT-X-MEDIA-SEQUENCE:7\n#EXTINF:10.0,\nhttps://cdn.example/seg7.ts\n#EXTINF:10.0,\nhttps://cdn.example/seg8.ts\n"
	master := "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=128000\nhttps://cdn.example/low.m3u8\n#EXT-X-STREAM-INF:BANDWIDTH=256000\nhttps://cdn.example/high.m3u8\n"
	for name, body := range map[string]string{"media.m3u8": media, "master.m3u8": master, "media.m3u": media} {
		got, err := StationFile(writeStationFile(t, name, body))
		if !errors.Is(err, ErrStationFileHLS) || len(got) != 0 {
			t.Errorf("%s = %v, %v; want ErrStationFileHLS", name, stationLines(got), err)
		}
	}
	list := "#EXTM3U\n#EXTINF:-1,One FM\nhttps://one.example/live.m3u8\n#EXTINF:-1,Two FM\nhttps://two.example/stream\n"
	got, err := StationFile(writeStationFile(t, "stations.m3u8", list))
	if want := []string{"One FM|https://one.example/live.m3u8", "Two FM|https://two.example/stream"}; err != nil || !slices.Equal(stationLines(got), want) {
		t.Errorf("station list = %v, %v; want %v", stationLines(got), err, want)
	}
}
