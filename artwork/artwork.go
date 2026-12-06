// Package artwork resolves a track to its album artwork, or its station's,
// and loads it: from a remote URL through an on-disk cache, from a local
// image file, or from a local audio file's embedded picture or its folder's
// cover file. It knows nothing of terminals or layout; the UI asks it for an
// image.
package artwork

import (
	"errors"
	"net/url"
	"slices"
	"strings"

	"github.com/bjarneo/cliamp/playlist"
)

// ErrNone means the track has no artwork ddsonic can find.
var ErrNone = errors.New("no artwork")

// Ref locates a track's artwork. Exactly one of URL, File and Audio is set;
// Key identifies the artwork for caches and for matching a load's result to
// the track it was for.
type Ref struct {
	Key   string
	URL   string // a remote image
	File  string // a local image file
	Audio string // a local audio file: its embedded picture, or its folder's cover file
}

// IsZero reports whether r locates no artwork.
func (r Ref) IsZero() bool { return r.Key == "" }

// Resolve returns where t's album artwork is, or the zero Ref. Providers record
// artwork as the track's AlbumArtURL (an http(s) URL, or a file:// URL for
// embedded art cliamp extracted); a local file with none is looked up from
// the file itself when loaded. Streams and tracks addressed by a URI (a
// provider's, like spotify:track:…) have none unless their provider set it.
func Resolve(t playlist.Track) Ref {
	if r := URLRef(t.AlbumArtURL); !r.IsZero() {
		return r
	}
	if t.Path != "" && !t.Stream && !hasScheme(t.Path) {
		return Ref{Key: "audio:" + t.Path, Audio: t.Path}
	}
	return Ref{}
}

// hasScheme reports whether path starts with a URI scheme ("spotify:",
// "https:"), as a file path does not. A one-letter scheme is a Windows
// drive.
func hasScheme(path string) bool {
	scheme, _, ok := strings.Cut(path, ":")
	if !ok || len(scheme) < 2 {
		return false
	}
	for i, r := range scheme {
		letter := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
		if !letter && (i == 0 || !(r >= '0' && r <= '9' || r == '+' || r == '-' || r == '.')) {
			return false
		}
	}
	return true
}

// URLRef locates the image at art, an http(s) URL or a file:// URL, or is
// the zero Ref for anything else.
func URLRef(art string) Ref {
	art = strings.TrimSpace(art)
	switch {
	case strings.HasPrefix(art, "https://"), strings.HasPrefix(art, "http://"):
		return Ref{Key: art, URL: art}
	case strings.HasPrefix(art, "file://"):
		if u, err := url.Parse(art); err == nil && u.Path != "" {
			return Ref{Key: "file:" + u.Path, File: u.Path}
		}
	}
	return Ref{}
}

// StationArtMeta is the ProviderMeta key under which a provider records the
// station artwork it is permitted to show for a track (an http(s) or
// file:// URL). No provider sets it yet: each source of station artwork
// needs its permission established first (#38).
const StationArtMeta = "artwork.station"

// Candidates returns where t's artwork may be, best first: the album
// artwork reliably identified for the recording playing on t now
// (recording, the zero Ref when there is none), t's own album artwork
// (Resolve), then its permitted station artwork. The info view shows the
// first that has an image, and nothing when none has: no placeholder.
func Candidates(t playlist.Track, recording Ref) []Ref {
	var refs []Ref
	for _, r := range []Ref{recording, Resolve(t), URLRef(t.Meta(StationArtMeta))} {
		if !r.IsZero() && !slices.Contains(refs, r) {
			refs = append(refs, r)
		}
	}
	return refs
}
