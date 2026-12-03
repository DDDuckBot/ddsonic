// Package pageretired recognizes the web pages ddsonic once played through
// yt-dlp (SoundCloud, Mixcloud, Bandcamp, Bilibili and NetEase Cloud Music)
// and SoundCloud searches (scsearch:). ddsonic no longer plays, resolves,
// searches or saves them: yt-dlp was retired (docs/ddsonic/yt-dlp.md).
//
// Every route that could reach such a page asks Is first and answers with
// Refuse, so a reference from the command line, the control socket, a pasted
// URL, a playlist file or the resume state ends with the same error and makes
// no request. Nothing is substituted for it. Direct audio URLs on other hosts
// (a station's stream, a podcast episode) are not pages, and play as before.
package pageretired

import (
	"errors"
	"strings"

	"github.com/bjarneo/cliamp/internal/appdir"
)

// ErrRetired is the error a retired page reference ends with.
var ErrRetired = errors.New("SoundCloud, Mixcloud, Bandcamp, Bilibili and NetEase pages were retired from " + appdir.Name)

// Refuse returns ErrRetired for ref, naming it.
func Refuse(ref string) error {
	return &refusal{ref: ref}
}

type refusal struct{ ref string }

func (r *refusal) Error() string { return r.ref + ": " + ErrRetired.Error() }
func (r *refusal) Unwrap() error { return ErrRetired }

// Is reports whether ref is one of the pages yt-dlp played: an http or https
// URL, in any case, on soundcloud.com, mixcloud.com, music.163.com or b23.tv
// (or their www. and m. addresses), on bilibili.com or bandcamp.com or any of
// their subdomains, or a SoundCloud search (scsearch:, scsearch10:). These
// are the addresses ddsonic handed to yt-dlp, and no others.
func Is(ref string) bool {
	lower := strings.ToLower(strings.TrimSpace(ref))
	if isSearch(lower) {
		return true
	}
	rest, ok := strings.CutPrefix(lower, "http://")
	if !ok {
		if rest, ok = strings.CutPrefix(lower, "https://"); !ok {
			return false
		}
	}
	host := hostOf(rest)
	switch strings.TrimPrefix(strings.TrimPrefix(host, "www."), "m.") {
	case "soundcloud.com", "mixcloud.com", "music.163.com", "b23.tv", "bilibili.com", "bandcamp.com":
		return true
	}
	return strings.HasSuffix(host, ".bilibili.com") || strings.HasSuffix(host, ".bandcamp.com")
}

// hostOf returns the host of an http(s) URL without its scheme, read by
// hand so that a URL net/url would reject (a bad escape) is still known.
func hostOf(rest string) string {
	if i := strings.IndexAny(rest, "/?#\\"); i >= 0 {
		rest = rest[:i]
	}
	if i := strings.LastIndexByte(rest, '@'); i >= 0 {
		rest = rest[i+1:]
	}
	if i := strings.LastIndexByte(rest, ':'); i >= 0 && !strings.HasSuffix(rest, "]") {
		rest = rest[:i]
	}
	return strings.TrimSuffix(rest, ".")
}

// isSearch reports whether lower is a yt-dlp SoundCloud search: the prefix
// scsearch, an optional count and a colon.
func isSearch(lower string) bool {
	rest, ok := strings.CutPrefix(lower, "scsearch")
	if !ok {
		return false
	}
	count, _, found := strings.Cut(rest, ":")
	if !found {
		return false
	}
	for _, c := range count {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}
