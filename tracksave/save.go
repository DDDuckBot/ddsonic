// Package tracksave persists downloaded tracks in the user's music directory.
package tracksave

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/bjarneo/cliamp/internal/appdir"
	"github.com/bjarneo/cliamp/internal/fileutil"
	"github.com/bjarneo/cliamp/internal/pageretired"
	"github.com/bjarneo/cliamp/internal/ytretired"
	"github.com/bjarneo/cliamp/playlist"
)

// Save downloads or copies track into ~/Music/cliamp and returns its path.
func Save(track playlist.Track) (string, error) {
	return SaveTo(track, "")
}

// Directory resolves the configured directory, falling back to ~/Music/cliamp.
func Directory(directory string) (string, error) {
	if directory != "" {
		if !filepath.IsAbs(directory) {
			return "", fmt.Errorf("download directory must be an absolute path")
		}
		resolved, err := filepath.Abs(directory)
		if err != nil {
			return "", fmt.Errorf("resolve download directory: %w", err)
		}
		return resolved, nil
	}
	return appdir.DownloadsDir() // ddsonic
}

// SaveTo downloads or copies a track to the configured directory.
func SaveTo(track playlist.Track, directory string) (string, error) {
	saveDir, err := Directory(directory)
	if err != nil {
		return "", err
	}
	if ytretired.Is(track.Path) { // ddsonic: YouTube's Save was retired with it
		return "", ytretired.Refuse(track.Path)
	}
	if pageretired.Is(track.Path) { // ddsonic: and the other pages' Save with yt-dlp
		return "", pageretired.Refuse(track.Path)
	}
	if err := os.MkdirAll(saveDir, 0o755); err != nil {
		return "", err
	}
	if track.Stream || !insideTempDir(track.Path) {
		return "", fmt.Errorf("only downloaded tracks can be saved")
	}
	name := track.Title
	if name == "" {
		name = strings.TrimSuffix(filepath.Base(track.Path), filepath.Ext(track.Path))
	}
	if track.Artist != "" {
		name = track.Artist + " - " + name
	}
	name = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\\:*?"<>|`, r) {
			return '_'
		}
		return r
	}, name)
	destination := filepath.Join(saveDir, name+filepath.Ext(track.Path))
	if err := fileutil.CopyFile(track.Path, destination); err != nil {
		return "", err
	}
	return destination, nil
}

func insideTempDir(path string) bool {
	relative, err := filepath.Rel(os.TempDir(), path)
	return err == nil && relative != "." && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)) && !filepath.IsAbs(relative)
}
