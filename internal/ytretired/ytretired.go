// Package ytretired recognizes YouTube and YouTube Music references, which
// ddsonic no longer plays, resolves, searches or saves (docs/ddsonic/youtube.md).
//
// Every route that could reach YouTube asks Is first and answers with
// Refuse, so a reference from the command line, a pasted URL, a playlist
// file, the resume state or an old catalog row ends with the same error and
// starts no yt-dlp or network request. Nothing is substituted for it.
package ytretired

import (
	"errors"
	"strings"

	"github.com/bjarneo/cliamp/internal/appdir"
)

// ErrRetired is the error a YouTube reference ends with.
var ErrRetired = errors.New("YouTube and YouTube Music were retired from " + appdir.Name)

// Refuse returns ErrRetired for ref, naming it.
func Refuse(ref string) error {
	return &refusal{ref: ref}
}

type refusal struct{ ref string }

func (r *refusal) Error() string { return r.ref + ": " + ErrRetired.Error() }
func (r *refusal) Unwrap() error { return ErrRetired }

// hosts are YouTube's domains; a subdomain of one (www., m., music.) is
// YouTube too.
var hosts = []string{"youtube.com", "youtu.be", "youtube-nocookie.com", "youtubekids.com", "youtube.googleapis.com"}

// Is reports whether ref names YouTube: an http or https URL, in any case,
// on one of its domains, or a yt-dlp YouTube search (ytsearch:, ytsearch10:,
// ytsearchdate:, ytsearchall:).
func Is(ref string) bool {
	ref = strings.TrimSpace(ref)
	lower := strings.ToLower(ref)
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
	for _, h := range hosts {
		if host == h || strings.HasSuffix(host, "."+h) {
			return true
		}
	}
	return false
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

// isSearch reports whether lower is a yt-dlp YouTube search expression: the
// prefix ytsearch, letters or digits (a count, "date", "all"), and a colon.
func isSearch(lower string) bool {
	rest, ok := strings.CutPrefix(lower, "ytsearch")
	if !ok {
		return false
	}
	name, _, found := strings.Cut(rest, ":")
	if !found {
		return false
	}
	for _, c := range name {
		if (c < 'a' || c > 'z') && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}
