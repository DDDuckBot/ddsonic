package noise

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/gopxl/beep/v2"

	"github.com/bjarneo/cliamp/internal/appdir"
)

// Scheme prefixes a noise track's path: ddsonic-noise:pink. The player
// plays such paths through Factory.
const Scheme = appdir.Name + "-noise:"

// Colors are the colors offered, in the order they are listed.
var Colors = []Color{White, Pink, Brown, Gray}

// Name is the color's display name, e.g. "Pink noise".
func (c Color) Name() string {
	if c == "" {
		return ""
	}
	return strings.ToUpper(string(c[:1])) + string(c[1:]) + " noise"
}

// Description is one factual sentence about how the color sounds.
func (c Color) Description() string {
	return descriptions[c]
}

var descriptions = map[Color]string{
	White: "Bright, steady broadband noise, commonly used to mask background sounds.",
	Pink:  "Softer, balanced noise, popular for relaxation and sleep.",
	Brown: "Deep, low-frequency rumble, popular for relaxation and focus.",
	Gray:  "Noise shaped around human hearing sensitivity for a perceptually balanced sound.",
}

// URI is the track path that plays c.
func URI(c Color) string { return Scheme + string(c) }

// Parse returns the color a track path plays, and whether it is a noise
// path of a known color.
func Parse(path string) (Color, bool) {
	rest, ok := strings.CutPrefix(path, Scheme)
	if !ok {
		return "", false
	}
	_, known := shapes[Color(rest)]
	return Color(rest), known
}

// Factory returns the player's StreamerFactory for noise paths, generating
// at sr, the output's sample rate, so nothing needs resampling. Each play
// draws a new random seed.
func Factory(sr int) func(uri string) (beep.StreamSeekCloser, beep.Format, time.Duration, error) {
	return func(uri string) (beep.StreamSeekCloser, beep.Format, time.Duration, error) {
		c, ok := Parse(uri)
		if !ok {
			return nil, beep.Format{}, 0, fmt.Errorf("noise: unknown sound %q", uri)
		}
		g, err := New(c, sr, rand.Uint64())
		if err != nil {
			return nil, beep.Format{}, 0, err
		}
		return g, g.Format(), 0, nil
	}
}
