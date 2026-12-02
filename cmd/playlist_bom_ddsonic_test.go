package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/internal/appdir"
)

// writeBOMPlaylist writes body to the named playlist file with a leading
// UTF-8 byte order mark, as some editors on Windows save it.
func writeBOMPlaylist(t *testing.T, name, body string) string {
	t.Helper()
	dir, err := appdir.Dir()
	if err != nil {
		t.Fatalf("appdir.Dir: %v", err)
	}
	path := filepath.Join(dir, "playlists", name+".toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	if err := os.WriteFile(path, append([]byte("\xef\xbb\xbf"), body...), 0o644); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	return path
}

func TestPlaylistWithBOMKeepsFirstTrackOnShowAndAdd(t *testing.T) {
	home := setupTestEnv(t)
	path := writeBOMPlaylist(t, "Bom",
		"[[track]]\npath = \"https://example.invalid/a.mp3\"\ntitle = \"Alpha\"\n\n"+
			"[[track]]\npath = \"https://example.invalid/b.mp3\"\ntitle = \"Bravo\"\n")

	out, err := captureStdout(t, func() error { return PlaylistShow("Bom", true) })
	if err != nil {
		t.Fatalf("PlaylistShow: %v", err)
	}
	if !strings.Contains(out, "Alpha") || !strings.Contains(out, "Bravo") {
		t.Fatalf("PlaylistShow = %q, want Alpha and Bravo", out)
	}

	audio := filepath.Join(home, "media", "charlie.mp3")
	writeAudioFile(t, audio)
	if _, err := captureStdout(t, func() error { return PlaylistAdd("Bom", []string{audio}, nil) }); err != nil {
		t.Fatalf("PlaylistAdd: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	for _, want := range []string{"Alpha", "Bravo", "charlie.mp3"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("saved playlist missing %q:\n%s", want, data)
		}
	}
}

func TestPlaylistWithBOMKeepsFirstDirSourceOnShowAndAdd(t *testing.T) {
	home := setupTestEnv(t)
	music := filepath.Join(home, "music")
	writeAudioFile(t, filepath.Join(music, "song.mp3"))
	path := writeBOMPlaylist(t, "BomDir", "[[dir]]\npath = \""+music+"\"\n")

	out, err := captureStdout(t, func() error { return PlaylistDirs("BomDir") })
	if err != nil {
		t.Fatalf("PlaylistDirs: %v", err)
	}
	if !strings.Contains(out, music) {
		t.Fatalf("PlaylistDirs = %q, want %q", out, music)
	}

	audio := filepath.Join(home, "media", "charlie.mp3")
	writeAudioFile(t, audio)
	if _, err := captureStdout(t, func() error { return PlaylistAdd("BomDir", []string{audio}, nil) }); err != nil {
		t.Fatalf("PlaylistAdd: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if !strings.Contains(string(data), "[[dir]]") || !strings.Contains(string(data), music) {
		t.Errorf("saved playlist lost its [[dir]] source:\n%s", data)
	}
}
