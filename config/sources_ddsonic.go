package config

// ddsonic: music-source enablement (#318). [local], [radio] and [spotify]
// enabled = false turns a source off at launch, as [spotify] enabled always
// did; anything else leaves it on. Its other settings, its sign-in, its
// favorites and its pins are kept. Settings → Music Sources saves it for
// the next launch.

import (
	"fmt"
	"strconv"
)

// The music sources Settings turns on and off, A–Z.
const (
	SourceLocal   = "local"
	SourceRadio   = "radio"
	SourceSpotify = "spotify"
)

// Sources are the music sources a config can turn off, A–Z.
var Sources = []string{SourceLocal, SourceRadio, SourceSpotify}

// LocalConfig holds the [local] settings.
type LocalConfig struct {
	Disabled bool // true only when enabled = false
}

// SourceEnabled reports whether source starts at launch, not counting
// whether it is set up: a Spotify without [spotify] is enabled, and not
// set up (SpotifyConfig.IsSet).
func (c Config) SourceEnabled(source string) bool {
	switch source {
	case SourceLocal:
		return !c.Local.Disabled
	case SourceRadio:
		return !c.Radio.Disabled
	case SourceSpotify:
		return !c.Spotify.Disabled
	}
	return false
}

// SaveSourceEnabled writes source's enabled and nothing else, keeping the
// rest of the file as the other section writers do. Local and Radio get
// their section when the file has none. Spotify is refused without
// [spotify] (NoSectionError): that section is its setup.
func SaveSourceEnabled(source string, on bool) error {
	switch source {
	case SourceLocal, SourceRadio:
		return saveSectionValue(source, "enabled", strconv.FormatBool(on))
	case SourceSpotify:
		return saveSectionEntry(source, "enabled", strconv.FormatBool(on), false)
	}
	return fmt.Errorf("%q is not a music source", source)
}
