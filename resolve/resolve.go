// Package resolve converts CLI arguments (files, directories, globs, URLs,
// M3U playlists, and RSS feeds) into a flat list of playlist tracks.
package resolve

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bjarneo/cliamp/internal/appmeta" // ddsonic
	"github.com/bjarneo/cliamp/internal/pageretired"
	"github.com/bjarneo/cliamp/internal/ytretired"
	"github.com/bjarneo/cliamp/player"
	"github.com/bjarneo/cliamp/playlist"
)

// httpClient is used for feed and M3U resolution. It has a generous but
// finite timeout to prevent hanging on unresponsive servers.
var httpClient = &http.Client{
	Timeout:   30 * time.Second,
	Transport: &uaTransport{rt: http.DefaultTransport},
}

// sniffClient probes content types during Args classification, which runs on
// the startup path before the TUI launches. It uses a short timeout so a slow
// or unresponsive server can stall startup by at most a few seconds rather
// than the 30s the feed/M3U client allows.
var sniffClient = &http.Client{
	Timeout:   5 * time.Second,
	Transport: &uaTransport{rt: http.DefaultTransport},
}

// uaTransport injects the cliamp User-Agent header into every request.
type uaTransport struct{ rt http.RoundTripper }

func (t *uaTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set("User-Agent", appmeta.UserAgent()) // ddsonic
	return t.rt.RoundTrip(req)
}

// Result holds the output of Args: instantly-resolved tracks and
// remote URLs (feeds, M3U) that need async HTTP fetching.
type Result struct {
	Tracks  []playlist.Track // local files, dirs, plain stream URLs
	Pending []string         // feed/M3U URLs to resolve asynchronously
}

// Args separates CLI arguments into immediately-resolved local tracks
// and pending remote URLs (feeds, M3U) that require HTTP fetching.
//
// ddsonic: a YouTube address or search among args (internal/ytretired), or
// another web page yt-dlp played (internal/pageretired), refuses the whole
// call, before anything is read or fetched: both were retired, and nothing
// is played in their place.
func Args(args []string) (Result, error) {
	var r Result
	var files []string

	for _, arg := range args {
		if ytretired.Is(arg) {
			return Result{}, ytretired.Refuse(arg)
		}
		if pageretired.Is(arg) {
			return Result{}, pageretired.Refuse(arg)
		}
	}
	for _, arg := range args {
		if playlist.IsURL(arg) {
			if playlist.IsFeed(arg) || playlist.IsM3U(arg) || playlist.IsPLS(arg) || playlist.IsXiaoyuzhouEpisode(arg) || sniffFeedURL(arg) {
				r.Pending = append(r.Pending, arg)
			} else {
				files = append(files, arg)
			}
			continue
		}
		matches, err := filepath.Glob(arg)
		if err != nil || len(matches) == 0 {
			matches = []string{arg}
		}
		for _, path := range matches {
			if playlist.IsLocalM3U(path) {
				tracks, err := resolveLocalM3U(path)
				if err != nil {
					return r, fmt.Errorf("loading m3u %s: %w", path, err)
				}
				r.Tracks = append(r.Tracks, tracks...)
				continue
			}
			if playlist.IsLocalPLS(path) {
				tracks, err := resolveLocalPLS(path)
				if err != nil {
					return r, fmt.Errorf("loading pls %s: %w", path, err)
				}
				r.Tracks = append(r.Tracks, tracks...)
				continue
			}
			resolved, err := CollectAudioFiles(path)
			if err != nil {
				return r, fmt.Errorf("scanning %s: %w", path, err)
			}
			files = append(files, resolved...)
		}
	}

	r.Tracks = append(r.Tracks, scanTracks(files)...)
	return r, nil
}

// Remote fetches feed and M3U URLs and returns the resolved tracks.
//
// Callers must pass URLs that have already been classified as remote
// playlists, as Args does: a URL matching none of the cases below falls
// through to resolveFeed. Use URL for input that has not been classified yet,
// such as an address typed interactively. A YouTube address or another
// retired web page (ddsonic) is refused, whoever passed it.
func Remote(urls []string) ([]playlist.Track, error) {
	var tracks []playlist.Track
	for _, u := range urls {
		switch {
		case ytretired.Is(u):
			return nil, ytretired.Refuse(u)
		case pageretired.Is(u):
			return nil, pageretired.Refuse(u)
		case playlist.IsXiaoyuzhouEpisode(u):
			t, err := resolveXiaoyuzhouEpisode(u)
			if err != nil {
				return nil, fmt.Errorf("resolving xiaoyuzhou episode %s: %w", u, err)
			}
			tracks = append(tracks, t...)
		case playlist.IsFeed(u):
			t, err := resolveFeed(u)
			if err != nil {
				return nil, fmt.Errorf("resolving feed %s: %w", u, err)
			}
			tracks = append(tracks, t...)
		case playlist.IsM3U(u):
			t, err := resolveM3U(u)
			if err != nil {
				return nil, fmt.Errorf("resolving m3u %s: %w", u, err)
			}
			tracks = append(tracks, t...)
		case playlist.IsPLS(u):
			t, err := resolvePLS(u)
			if err != nil {
				return nil, fmt.Errorf("resolving pls %s: %w", u, err)
			}
			tracks = append(tracks, t...)
		default:
			// URL was classified as a feed by content-type sniffing.
			t, err := resolveFeed(u)
			if err != nil {
				return nil, fmt.Errorf("resolving feed %s: %w", u, err)
			}
			tracks = append(tracks, t...)
		}
	}
	return tracks, nil
}

// URL resolves one interactive URL using the same classification as command-line
// arguments, including raw streams, feeds and remote playlists.
func URL(rawURL string) ([]playlist.Track, error) {
	result, err := Args([]string{rawURL})
	if err != nil {
		return nil, err
	}
	tracks := result.Tracks
	if len(result.Pending) > 0 {
		remote, err := Remote(result.Pending)
		if err != nil {
			return nil, err
		}
		tracks = append(tracks, remote...)
	}
	return tracks, nil
}

// sniffFeedURL does a HEAD request and returns true if the Content-Type
// indicates an RSS/Atom feed. Used as a fallback when the URL has no
// recognizable file extension (e.g. https://feeds.megaphone.fm/GLT1412515089).
func sniffFeedURL(rawURL string) bool {
	// URLs with a known audio extension are never feeds — skip the
	// network round-trip to avoid misclassification when CDNs return
	// unexpected Content-Types for HEAD requests.
	if u, err := url.Parse(rawURL); err == nil {
		if player.SupportedExts[strings.ToLower(filepath.Ext(u.Path))] {
			return false
		}
	}

	resp, err := sniffClient.Head(rawURL)
	if err != nil {
		return false
	}
	resp.Body.Close()
	ct := resp.Header.Get("Content-Type")
	mediaType, _, _ := mime.ParseMediaType(ct)
	switch mediaType {
	case "application/rss+xml", "application/atom+xml",
		"application/xml", "text/xml":
		return true
	}
	return false
}

// CollectAudioFiles returns audio file paths for the given argument.
// If path is a directory, it walks it recursively collecting supported files.
// If path is a file with a supported extension, it returns it directly.
func CollectAudioFiles(path string) ([]string, error) {
	return AudioFiles(path, true)
}

// AudioFiles returns sorted audio file paths under dir. When recursive is
// false only the directory's immediate children are considered. A file path
// with a supported extension is returned directly.
func AudioFiles(dir string, recursive bool) ([]string, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("stat audio path %q: %w", dir, err)
	}
	if !info.IsDir() {
		if player.SupportedExts[strings.ToLower(filepath.Ext(dir))] {
			return []string{dir}, nil
		}
		return nil, nil
	}

	if recursive {
		var files []string
		err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				// Skip entries we cannot read instead of aborting the scan, so
				// one unreadable subdirectory cannot empty the whole result.
				if d != nil && d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if !d.IsDir() && player.SupportedExts[strings.ToLower(filepath.Ext(p))] {
				files = append(files, p)
			}
			return nil
		})
		if err != nil {
			return nil, fmt.Errorf("walk audio directory %q: %w", dir, err)
		}

		slices.Sort(files)
		return files, nil
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read audio directory %q: %w", dir, err)
	}
	var files []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if player.SupportedExts[strings.ToLower(filepath.Ext(p))] {
			files = append(files, p)
		}
	}
	slices.Sort(files)
	return files, nil
}

// TracksFromPaths converts file paths to Tracks concurrently with tag
// reading, preserving order.
func TracksFromPaths(files []string) []playlist.Track {
	return scanTracks(files)
}

// LocalPlaylist resolves a local M3U/M3U8 or PLS playlist file into tracks.
// Relative paths are resolved by the underlying parser against the playlist
// file's directory, matching normal playback import behavior.
func LocalPlaylist(path string) ([]playlist.Track, error) {
	if playlist.IsLocalM3U(path) {
		return resolveLocalM3U(path)
	}
	if playlist.IsLocalPLS(path) {
		return resolveLocalPLS(path)
	}
	return nil, fmt.Errorf("unsupported playlist file %q", path)
}

// scanTracks converts file paths to Tracks concurrently, preserving order.
func scanTracks(files []string) []playlist.Track {
	if len(files) == 0 {
		return nil
	}
	tracks := make([]playlist.Track, len(files))
	workers := min(len(files), 8)
	var wg sync.WaitGroup
	ch := make(chan int, len(files))
	for i := range files {
		ch <- i
	}
	close(ch)
	wg.Add(workers)
	for range workers {
		go func() {
			defer wg.Done()
			for i := range ch {
				tracks[i] = playlist.TrackFromPath(files[i])
			}
		}()
	}
	wg.Wait()
	return tracks
}

// resolveFeed fetches a podcast RSS feed and returns tracks with metadata.
func resolveFeed(feedURL string) ([]playlist.Track, error) {
	return Feed(context.Background(), feedURL)
}

// maxPlaylistBody caps how much of a remote playlist we read before
// classifying it. HLS/M3U and PLS playlists are tiny (a few KB); 1 MB is a
// generous safety bound.
const maxPlaylistBody = 1 << 20

// resolveM3U fetches an M3U/M3U8 URL. HLS playlists (master or media) are a
// single live/VOD stream — not a track list — so the original URL is handed to
// the player, where ffmpeg resolves the relative chunklist/segment URIs and
// follows the live segment window. Plain M3U files are parsed as track lists.
func resolveM3U(m3uURL string) ([]playlist.Track, error) {
	resp, err := httpClient.Get(m3uURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("http status %s", resp.Status)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxPlaylistBody))
	if err != nil {
		return nil, err
	}

	if isHLSPlaylist(body) {
		// Parsing an HLS playlist as a track list would extract the relative
		// "chunklist_*.m3u8" URI as a bogus local-file track and fail with
		// "open source: ... no such file or directory".
		t := playlist.TrackFromPath(m3uURL) // Stream=true; title derived from URL
		// #EXT-X-ENDLIST only appears in media playlists, so VOD behind a
		// master playlist is conservatively treated as live.
		t.Realtime = !bytes.Contains(body, []byte("#EXT-X-ENDLIST"))
		return []playlist.Track{t}, nil
	}

	entries, err := parseM3U(bytes.NewReader(body), "")
	if err != nil {
		return nil, err
	}
	entries = filterRemoteEntries(responseURL(resp), entries, func(e *m3uEntry) *string { return &e.Path })
	return entriesToTracks(entries), nil
}

// resolvePLS fetches a PLS playlist URL and returns tracks.
func resolvePLS(plsURL string) ([]playlist.Track, error) {
	resp, err := httpClient.Get(plsURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("http status %s", resp.Status)
	}

	// Read one byte past the cap so an oversized playlist is reported rather
	// than silently truncated: io.LimitReader alone would cut mid-line and
	// hand parsePLS a partial "FileN=https:/", which becomes a bogus track.
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxPlaylistBody+1))
	if err != nil {
		return nil, fmt.Errorf("reading pls playlist: %w", err)
	}
	if len(body) > maxPlaylistBody {
		return nil, fmt.Errorf("pls playlist exceeds %d bytes", maxPlaylistBody)
	}

	entries, err := parsePLS(bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	entries = filterRemoteEntries(responseURL(resp), entries, func(e *plsEntry) *string { return &e.File })
	return plsEntriesToTracks(entries), nil
}

// isHLSPlaylist reports whether an M3U body is an HLS playlist (master or media)
// rather than a plain list of media URLs. HLS is identified by its #EXT-X-* tags.
func isHLSPlaylist(body []byte) bool {
	return bytes.Contains(body, []byte("#EXT-X-STREAM-INF")) || // master
		bytes.Contains(body, []byte("#EXT-X-TARGETDURATION")) || // media
		bytes.Contains(body, []byte("#EXT-X-MEDIA-SEQUENCE")) // media
}

// parseItunesDuration parses an <itunes:duration> value into seconds.
// Accepts "HH:MM:SS", "MM:SS", or a plain seconds string (integer or float).
// Returns 0 for any invalid or negative input.
func parseItunesDuration(s string) int {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	// parseSec handles fractional seconds (e.g. "61.5" → 61).
	parseSec := func(s string) (int, error) {
		f, err := strconv.ParseFloat(s, 64)
		return int(f), err
	}

	parts := strings.Split(s, ":")
	var result int
	switch len(parts) {
	case 1:
		n, err := parseSec(parts[0])
		if err != nil {
			return 0
		}
		result = n
	case 2:
		m, err1 := strconv.Atoi(parts[0])
		sec, err2 := parseSec(parts[1])
		if err1 != nil || err2 != nil {
			return 0
		}
		result = m*60 + sec
	case 3:
		h, err1 := strconv.Atoi(parts[0])
		m, err2 := strconv.Atoi(parts[1])
		sec, err3 := parseSec(parts[2])
		if err1 != nil || err2 != nil || err3 != nil {
			return 0
		}
		result = h*3600 + m*60 + sec
	default:
		return 0
	}
	if result < 0 {
		return 0
	}
	return result
}

// humanizeBasename converts a URL basename like "clr-podcast-467" into "clr podcast 467".
// A trailing known audio extension (e.g. "track.mp3") is dropped so it doesn't
// leak into the title; non-media suffixes (e.g. "3.5-remix") are left intact.
func humanizeBasename(s string) string {
	if ext := filepath.Ext(s); ext != "" && player.SupportedExts[strings.ToLower(ext)] {
		s = strings.TrimSuffix(s, ext)
	}
	return strings.ReplaceAll(s, "-", " ")
}
