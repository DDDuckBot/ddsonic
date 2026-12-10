package player

import (
	"net/url"
	"path"
	"strings"
)

// ddsonic: broadcaster-supplied current-track artwork (Cover Duck, #38).
//
// A station may name an image for the song it is playing. ddsonic has
// evidence of two forms, and takes only these:
//
//   - the key=value StreamTitle envelope of #84:
//     `[Artist - ]text="Title" song_spot="…" cartcutId="…" amgArtworkURL="…"`,
//     whose amgArtworkURL value is the station's own association of an
//     image with the current song;
//   - Radio Paradise's StreamUrl cover (Pretty Good Duck; coordinator
//     observation in Ducklab Report b39c9c58e7cf, and OwnTone's published
//     example of StreamUrl as the current cover beside icy-url as the
//     homepage): a block's nonempty StreamTitle paired with one StreamUrl
//     naming a cover asset under http(s)://img.radioparadise.com/covers/
//     with an image suffix, and no port, query, fragment or userinfo.
//
// Nothing else is: not a URL in an ordinary title, not any other StreamUrl
// (which stations use for homepages, links and anything else), and not a
// field with a similar name. The envelope's field comes first when a block
// has both. The displayed title is parseStreamTitle's, unchanged.
//
// A candidate is only an address. It is checked for form here (absolute
// http or https, a host, no credentials, bounded, printable); nothing
// resolves or retrieves it, and nothing shows it yet: the permission and a
// retrieval that refuses private and local addresses come first.

// ArtworkFieldICYAmg names the envelope field a candidate came from.
const ArtworkFieldICYAmg = "icy:amgArtworkURL"

// ArtworkFieldICYStreamURLCover names the recognized StreamUrl cover form.
const ArtworkFieldICYStreamURLCover = "icy:StreamUrl-cover"

// streamURLCoverHost and streamURLCoverPath are the one grounded StreamUrl
// cover convention's host and path prefix.
const (
	streamURLCoverHost = "img.radioparadise.com"
	streamURLCoverPath = "/covers/"
)

// maxBroadcasterArtworkURL bounds a candidate address, in bytes.
const maxBroadcasterArtworkURL = 2048

// BroadcasterArtwork is an image address the station's own metadata names
// for its current song, with the field that named it; zero when none.
type BroadcasterArtwork struct {
	URL   string
	Field string
}

// parseICYMetadata reads a metadata block. Title is parseStreamTitle's.
func parseICYMetadata(meta string) streamReport {
	raw, ok := rawStreamTitle(meta)
	if !ok {
		return streamReport{}
	}
	m := streamReport{Title: unwrapKeyValueTitle(raw), from: reportICY}
	if u := envelopeArtwork(raw); u != "" {
		m.Artwork = BroadcasterArtwork{URL: u, Field: ArtworkFieldICYAmg}
	} else if u := streamURLCover(meta); u != "" && m.Title != "" {
		m.Artwork = BroadcasterArtwork{URL: u, Field: ArtworkFieldICYStreamURLCover}
	}
	return m
}

// streamURLCover returns the block's StreamUrl when it is a recognized
// cover asset (above), else "". The StreamUrl must be its own field after
// StreamTitle's, and the only one.
func streamURLCover(meta string) string {
	const titleKey, urlKey = "StreamTitle='", "StreamUrl='"
	_, after, ok := strings.Cut(meta, titleKey)
	if !ok {
		return ""
	}
	_, rest, ok := strings.Cut(after, "';")
	if !ok || strings.Count(rest, urlKey) != 1 || !strings.HasPrefix(rest, urlKey) && !strings.Contains(rest, ";"+urlKey) {
		return ""
	}
	_, value, _ := strings.Cut(rest, urlKey)
	if v, _, ok := strings.Cut(value, "';"); ok {
		value = v
	} else if i := strings.LastIndex(value, "'"); i >= 0 {
		value = value[:i]
	} else {
		return ""
	}
	if checkArtworkURL(value) == "" || strings.ContainsAny(value, "?#") {
		return ""
	}
	u, err := url.Parse(value)
	if err != nil || u.Host != streamURLCoverHost || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return ""
	}
	name, ok := strings.CutPrefix(u.Path, streamURLCoverPath)
	if !ok || name == "" || strings.Contains(name, "..") || strings.HasSuffix(name, "/") {
		return ""
	}
	switch ext := strings.ToLower(path.Ext(name)); ext {
	case ".jpg", ".jpeg", ".png", ".gif":
		return value
	}
	return ""
}

// envelopeArtwork returns the amgArtworkURL of a well-formed envelope, or "".
// The envelope is the part from text="…" on, as unwrapKeyValueTitle finds
// it; what follows the text value must be only ` key="value"` pairs, with
// the field once. Anything else, including the field before text=, gives "".
func envelopeArtwork(title string) string {
	if unwrapKeyValueTitle(title) == title {
		return "" // not an envelope
	}
	const key = `text="`
	i := strings.Index(title, key)
	_, tail, _ := strings.Cut(title[i+len(key):], `"`)
	var found string
	n := 0
	for tail != "" {
		rest, ok := strings.CutPrefix(tail, " ")
		if !ok {
			return ""
		}
		name, rest, ok := strings.Cut(rest, `="`)
		if !ok || !isEnvelopeKey(name) {
			return ""
		}
		value, rest, ok := strings.Cut(rest, `"`)
		if !ok {
			return ""
		}
		if name == "amgArtworkURL" {
			found = value
			n++
		}
		tail = rest
	}
	if n != 1 {
		return ""
	}
	return checkArtworkURL(found)
}

func isEnvelopeKey(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_') {
			return false
		}
	}
	return true
}

// checkArtworkURL returns s when it is a usable candidate address, else "".
func checkArtworkURL(s string) string {
	if s == "" || len(s) > maxBroadcasterArtworkURL {
		return ""
	}
	for i := 0; i < len(s); i++ {
		if s[i] <= ' ' || s[i] == 0x7f {
			return ""
		}
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Hostname() == "" || u.User != nil || u.Opaque != "" {
		return ""
	}
	return s
}
