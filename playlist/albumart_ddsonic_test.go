package playlist

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/dhowden/tag"
)

func TestCacheAlbumArtSizeLimit(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	cacheDir := filepath.Join(home, ".local", "share", "ddsonic", albumArtCacheDir)

	if got := cacheAlbumArt(&tag.Picture{Ext: "jpg", Data: []byte("normal cover")}); got == "" {
		t.Fatal("normal picture below the limit was not cached")
	}
	if got := cacheAlbumArt(&tag.Picture{Ext: "jpg", Data: bytes.Repeat([]byte{'a'}, AlbumArtPictureMaxBytes)}); got == "" {
		t.Fatal("picture at the limit was not cached")
	}
	if got := cacheAlbumArt(&tag.Picture{Ext: "jpg", Data: bytes.Repeat([]byte{'b'}, AlbumArtPictureMaxBytes+1)}); got != "" {
		t.Fatalf("picture over the limit cached at %q", got)
	}
	matches, err := filepath.Glob(filepath.Join(cacheDir, "*"))
	if err != nil {
		t.Fatalf("Glob: %v", err)
	}
	if len(matches) != 2 {
		t.Fatalf("cached files = %d, want the two pictures within the limit: %v", len(matches), matches)
	}
}

func TestCacheAlbumArtOversizeLeavesNoCacheDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	if got := cacheAlbumArt(&tag.Picture{Ext: "png", Data: bytes.Repeat([]byte{'c'}, AlbumArtPictureMaxBytes+1)}); got != "" {
		t.Fatalf("picture over the limit cached at %q", got)
	}
	if _, err := os.Stat(filepath.Join(home, ".local", "share", "ddsonic", albumArtCacheDir)); !os.IsNotExist(err) {
		t.Fatalf("cache dir stat err = %v, want not exist", err)
	}
}
