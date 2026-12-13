package player

import (
	"net/url"
	"strings"
)

// ddsonic (#302, Lean Duck): the direct-stream URL classification main
// registers with RegisterBufferedURLMatcher. A URL it accepts is a finite
// file served by a media server endpoint, so buildPipeline sends it
// straight to the buffered download pipeline (seekable, gapless, within the
// temporary-storage reserve) without first probing the response, and keeps
// it there when the server sends no length. Every other URL is classified
// by its response, as before.
//
// It was main's union of nine provider packages' matchers. Those providers
// are inactive, and the owner retires most of them (#302), while a
// user-supplied URL of the same shape still has to play as it did. So the
// matching itself lives here, copied from the packages unchanged: what
// each one parses, folds to lower case, and looks for. The packages keep
// their own copies while they remain. Qobuz's and Tidal's matchers held
// only URLs their own provider resolved in the process; ddsonic constructs
// neither, so they matched nothing and have no counterpart here.
//
// Nothing is normalized or added: no host, scheme or network policy.

// IsBufferedStreamURL reports whether u is a direct-stream endpoint of a
// shape the provider matchers recognized.
func IsBufferedStreamURL(u string) bool {
	return isSubsonicStreamURL(u) ||
		isEmbyStreamURL(u) ||
		isPlexStreamURL(u) ||
		isAudiobookshelfStreamURL(u) ||
		isLyrionStreamURL(u) ||
		isYandexStreamURL(u)
}

// isSubsonicStreamURL is navidrome.IsSubsonicStreamURL: a Subsonic stream
// or download endpoint.
func isSubsonicStreamURL(path string) bool {
	u, err := url.Parse(path)
	if err != nil {
		return false
	}
	p := strings.ToLower(u.Path)
	return strings.HasSuffix(p, "/rest/stream") ||
		strings.HasSuffix(p, "/rest/stream.view") ||
		strings.HasSuffix(p, "/rest/download") ||
		strings.HasSuffix(p, "/rest/download.view")
}

// isEmbyStreamURL is embyapi.IsStreamURL, behind jellyfin.IsStreamURL and
// emby.IsStreamURL: an item download endpoint.
func isEmbyStreamURL(path string) bool {
	u, err := url.Parse(path)
	if err != nil {
		return false
	}
	p := strings.ToLower(u.Path)
	return strings.Contains(p, "/items/") && strings.HasSuffix(p, "/download")
}

// isPlexStreamURL is plex.IsStreamURL: a library part endpoint.
func isPlexStreamURL(urlStr string) bool {
	u, err := url.Parse(urlStr)
	if err != nil {
		return false
	}
	return strings.Contains(strings.ToLower(u.Path), "/library/parts/")
}

// isAudiobookshelfStreamURL is audiobookshelf.IsStreamURL: an item-file
// endpoint.
func isAudiobookshelfStreamURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	p := strings.ToLower(u.Path)
	return strings.Contains(p, "/api/items/") && strings.Contains(p, "/file/")
}

// lyrionMusicPath and lyrionDownloadSuffix are lyrion's musicPath and
// downloadSuffix.
const (
	lyrionMusicPath      = "/music/"
	lyrionDownloadSuffix = "/download"
)

// isLyrionStreamURL is lyrion.IsStreamURL: an LMS file endpoint, case as
// given.
func isLyrionStreamURL(path string) bool {
	u, err := url.Parse(path)
	if err != nil {
		return false
	}
	p := u.Path
	if !strings.HasPrefix(p, lyrionMusicPath) {
		return false
	}
	// Accept /download and transcoding variants such as /download.mp3.
	rest := p[len(lyrionMusicPath):]
	idx := strings.LastIndex(rest, lyrionDownloadSuffix)
	if idx <= 0 {
		return false
	}
	// Nothing may follow "download" except a format extension.
	tail := rest[idx+len(lyrionDownloadSuffix):]
	return tail == "" || strings.HasPrefix(tail, ".")
}

// isYandexStreamURL is yandex.IsStreamURL: a Yandex Music signed stream
// endpoint, matched in the raw string, case as given, without parsing.
func isYandexStreamURL(u string) bool {
	return strings.Contains(u, "//api.music.yandex.net/get-") ||
		strings.Contains(u, ".strm.yandex.net/") ||
		// Resolved CDN URLs, e.g.
		// https://s130.music.yandex.ru/get-mp3/<hash>/...
		strings.Contains(u, ".music.yandex.ru/get-")
}
