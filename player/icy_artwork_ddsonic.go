package player

import (
	"net/url"
	"strings"
)

// ddsonic: broadcaster-supplied current-track artwork (Cover Duck, #38).
//
// A station may name an image for the song it is playing. The only form
// ddsonic has evidence of is the key=value StreamTitle envelope of #84:
// `[Artist - ]text="Title" song_spot="…" cartcutId="…" amgArtworkURL="…"`.
// Its amgArtworkURL value is taken as the station's own association of an
// image with the current song. Nothing else is: not a URL in an ordinary
// title, not StreamUrl (which stations use for anything), and not a field
// with a similar name. The displayed title is parseStreamTitle's, unchanged.
//
// A candidate is only an address. It is checked for form here (absolute
// http or https, a host, no credentials, bounded, printable); nothing
// resolves or retrieves it, and nothing shows it yet: the permission and a
// retrieval that refuses private and local addresses come first.

// ArtworkFieldICYAmg names the envelope field a candidate came from.
const ArtworkFieldICYAmg = "icy:amgArtworkURL"

// maxBroadcasterArtworkURL bounds a candidate address, in bytes.
const maxBroadcasterArtworkURL = 2048

// BroadcasterArtwork is an image address the station's own metadata names
// for its current song, with the field that named it; zero when none.
type BroadcasterArtwork struct {
	URL   string
	Field string
}

// icyMetadata is what one ICY metadata block reports: the display title and
// any artwork the station named for it.
type icyMetadata struct {
	Title   string
	Artwork BroadcasterArtwork
}

// parseICYMetadata reads a metadata block. Title is parseStreamTitle's.
func parseICYMetadata(meta string) icyMetadata {
	raw, ok := rawStreamTitle(meta)
	if !ok {
		return icyMetadata{}
	}
	m := icyMetadata{Title: unwrapKeyValueTitle(raw)}
	if u := envelopeArtwork(raw); u != "" {
		m.Artwork = BroadcasterArtwork{URL: u, Field: ArtworkFieldICYAmg}
	}
	return m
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
