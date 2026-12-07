// ddsonic: reading a station file the listener picks to import into
// Radio → Favorites. The file is read as written, offline: no entry is
// fetched, probed or resolved against the file's folder, and checking the
// entries is the importer's (radio.Provider.ImportStations).

package resolve

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/bjarneo/cliamp/internal/tomlutil"
	"github.com/bjarneo/cliamp/playlist"
)

// Why StationFile read nothing. None quotes the file's contents.
var (
	ErrStationFileKind = errors.New("import a .toml, .m3u, .m3u8 or .pls file")
	ErrStationFileType = errors.New("not a regular file")
	ErrStationFileSize = errors.New("file too large for a station list")
	// ErrStationFileHLS is an HLS media or master playlist: one stream's
	// own playlist, whose segments or variants are no stations.
	ErrStationFileHLS = errors.New("that is a stream's own playlist, not a station list; add the stream's address with a")
)

// StationFile reads the stations listed in the file at path, each a Title
// (empty when the file gives none) and a Path, the entry as written, in
// the file's order. The kind is the name's extension: .toml is
// [[station]] sections with name and url, as radios.toml and an export
// write them; .m3u and .m3u8 a playlist with optional #EXTINF titles;
// .pls a playlist with numbered File and Title entries. An HLS playlist
// (isHLSPlaylist) is ErrStationFileHLS. Only a regular
// file of at most 1 MB is read.
func StationFile(path string) ([]playlist.Track, error) {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".toml", ".m3u", ".m3u8", ".pls":
	default:
		return nil, ErrStationFileKind
	}
	data, err := readStationFile(path)
	if err != nil {
		return nil, err
	}
	var tracks []playlist.Track
	switch ext {
	case ".toml":
		tomlutil.ParseSections(data, "station", func(f map[string]string) {
			tracks = append(tracks, playlist.Track{Title: f["name"], Path: f["url"]})
		})
	case ".pls":
		entries, err := parsePLS(bytes.NewReader(data))
		if err != nil {
			return nil, fmt.Errorf("read playlist: %w", err)
		}
		for _, e := range entries {
			tracks = append(tracks, playlist.Track{Title: e.Title, Path: e.File})
		}
	default:
		if isHLSPlaylist(data) {
			return nil, ErrStationFileHLS
		}
		entries, err := parseM3U(bytes.NewReader(data), "")
		if err != nil {
			return nil, fmt.Errorf("read playlist: %w", err)
		}
		for _, e := range entries {
			tracks = append(tracks, playlist.Track{Title: e.Title, Path: e.Path})
		}
	}
	return tracks, nil
}

// readStationFile reads path when it is a regular file of at most
// maxPlaylistBody bytes. It is looked at before it is opened, so a named
// pipe or a device is never opened, and checked again once open.
func readStationFile(path string) ([]byte, error) {
	before, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, ErrStationFileType
	}
	if before.Size() > maxPlaylistBody {
		return nil, ErrStationFileSize
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if after, err := f.Stat(); err != nil || !os.SameFile(before, after) {
		return nil, ErrStationFileType
	}
	data, err := io.ReadAll(io.LimitReader(f, maxPlaylistBody+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxPlaylistBody {
		return nil, ErrStationFileSize
	}
	return data, nil
}
