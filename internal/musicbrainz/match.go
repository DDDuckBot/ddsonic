package musicbrainz

import (
	"regexp"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// normalize folds only formatting: Unicode compatibility forms, case,
// typographic quotes and dashes, and whitespace. It keeps letters, accents and
// words, so "Song" and "Song (Live)" stay different and "&" is not "and".
func normalize(s string) string {
	s = strings.ToLower(norm.NFKC.String(s))
	s = typography.Replace(s)
	return strings.Join(strings.Fields(s), " ")
}

var typography = strings.NewReplacer(
	"‘", "'", "’", "'", "‛", "'", "′", "'",
	"“", `"`, "”", `"`, "‟", `"`, "″", `"`,
	"‐", "-", "‑", "-", "‒", "-", "–", "-", "—", "-", "―", "-", "−", "-",
)

// creditMatches reports whether artist (normalized) is the recording's
// artist: the whole credit as displayed (with join phrases), or, for a
// single-artist credit, the credited name, the artist's name or sort name, or
// one of its aliases when the reply includes them.
func creditMatches(credits []mbArtistCredit, artist string) bool {
	if len(credits) == 0 {
		return false
	}
	if normalize(creditString(credits)) == artist {
		return true
	}
	if len(credits) != 1 {
		return false
	}
	a := credits[0].Artist
	names := []string{credits[0].Name, a.Name, a.SortName}
	for _, al := range a.Aliases {
		names = append(names, al.Name, al.SortName)
	}
	for _, n := range names {
		if n != "" && normalize(n) == artist {
			return true
		}
	}
	return false
}

// versionWords mark a recording as a particular version in its
// disambiguation ("live, 2001-05-05", "2011 remaster", "demo").
var versionWord = regexp.MustCompile(`\b(live|remaster|remastered|demo|acoustic|remix|mix|edit|version|instrumental|karaoke|re-recorded|re-recording|rerecorded|session|rehearsal|alternate|take|unplugged|orchestral|cover)\b`)

// unnamedVersion reports whether a disambiguation marks a version that the
// source title (normalized) does not itself name.
func unnamedVersion(disambiguation, title string) bool {
	for _, w := range versionWord.FindAllString(normalize(disambiguation), -1) {
		if !regexp.MustCompile(`\b` + regexp.QuoteMeta(w) + `\b`).MatchString(title) {
			return true
		}
	}
	return false
}
