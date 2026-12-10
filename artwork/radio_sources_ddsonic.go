package artwork

// ddsonic: the identified radio artwork sources (#38, owner direction of
// 2026-12-10): an image the station's own metadata names for its current
// song, a confirmed album's Cover Art Archive front, and a directory
// station's favicon. Each is fetched from whatever public host serves it,
// following ordinary redirects across public hosts, with no list of hosts:
// Guard with AnyHost still checks every request and redirect (http or https
// only, no credentials, no https→http, at most maxGuardRedirects, refused
// when a proxy applies) and dials only addresses it resolved and found
// public, at each hop. An image that does not decode is discarded
// (ErrUndecodable) and the next candidate shows.

import (
	"errors"
	"net/url"
	"strings"
)

// ErrUndecodable means the bytes are not an image ddsonic shows: not PNG,
// JPEG or GIF, damaged, or over a decode limit. Loading them again would
// fail again.
var ErrUndecodable = errors.New("artwork: not a usable image")

// AnyHost is a Guard.Allow for the identified sources: every host name is
// approved, and what the name resolves to is still checked at each dial.
func AnyHost(host string) bool { return host != "" }

// guardedKeyPrefix starts a guarded Ref's key, apart from an ordinary Ref
// for the same URL.
const guardedKeyPrefix = "guarded:"

// maxGuardedURL bounds a guarded Ref's address, in bytes.
const maxGuardedURL = 4096

// GuardedURLRef locates the image at rawURL, an absolute http(s) URL with a
// host and no credentials, to be fetched only through a Guard; anything
// else is the zero Ref.
func GuardedURLRef(rawURL string) Ref {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" || len(rawURL) > maxGuardedURL {
		return Ref{}
	}
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Opaque != "" {
		return Ref{}
	}
	return Ref{Key: guardedKeyPrefix + rawURL, URL: rawURL, Guarded: true}
}
