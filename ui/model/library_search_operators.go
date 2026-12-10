package model

// ddsonic: source: and type: retired from the search input (#325). The
// selectors choose the source and the type (library_search_tabs.go), so a
// source: or type: the user types chooses nothing: it stays in the query
// as typed, the search ignores it (library.SearchLevel), and the status
// line says so and names the selector that chooses instead. The query
// language itself (catalog.ParseQuery) is unchanged: field terms and
// phrases keep their meaning, and a source: or type: inside a phrase is
// text.

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/bjarneo/cliamp/catalog"
)

// libSearchRetiredWords is query's source: (or provider:) and type: words
// that the query language reads as operators, outside phrases and
// /patterns/.
func libSearchRetiredWords(query string) []string {
	var words []string
	quoted := false
	for i := 0; i < len(query); {
		r, size := utf8.DecodeRuneInString(query[i:])
		if r == '"' {
			quoted = !quoted
		}
		if r == '/' && !quoted { // a pattern runs to its closing slash
			i = libSearchPatternEnd(query, i)
			continue
		}
		if quoted || r == '"' || unicode.IsSpace(r) {
			i += size
			continue
		}
		j := i
		for j < len(query) {
			r, size := utf8.DecodeRuneInString(query[j:])
			if unicode.IsSpace(r) || r == '"' {
				break
			}
			if r == '/' && query[j-1] == ':' { // field:/pattern/
				j = libSearchPatternEnd(query, j)
				break
			}
			j += size
		}
		if word := query[i:j]; libSearchRetiredWord(word) {
			words = append(words, word)
		}
		i = j
	}
	return words
}

// libSearchPatternEnd is the index after the pattern opening at query[i]:
// after its closing slash, one a backslash does not escape, or the end
// (catalog.ParseQuery's rule).
func libSearchPatternEnd(query string, i int) int {
	for j := i + 1; j < len(query); j++ {
		switch query[j] {
		case '\\':
			j++
		case '/':
			return j + 1
		}
	}
	return len(query)
}

// libSearchRetiredWord reports whether word is a source: or type: with a
// value the query language knows: source:local, provider:spotify,
// type:albums.
func libSearchRetiredWord(word string) bool {
	name, _, ok := strings.Cut(word, ":")
	if !ok {
		return false
	}
	switch strings.ToLower(name) {
	case "source", "provider", "type":
		q := catalog.ParseQuery(word)
		return len(q.Providers) > 0 || len(q.Kinds) > 0
	}
	return false
}

// libSearchSayRetired says on the status line that the search ignores the
// retired words query has and old had not, and which selector chooses
// instead, where search has it.
func (m *Model) libSearchSayRetired(old, query string) {
	had := libSearchRetiredWords(old)
	var said []string
	for _, w := range libSearchRetiredWords(query) {
		if slices.Contains(had, w) {
			continue
		}
		what := "Search ignores " + w
		f := m.libTop()
		switch isType := strings.EqualFold(w[:4], "type"); {
		case isType && libSearchTypes(f, m.libSearchShown(f)) != nil:
			what += "; Shift ← → chooses the type"
		case !isType && libSearchSources(f) != nil:
			what += "; Shift ↑ ↓ chooses the source"
		}
		said = append(said, what)
	}
	if len(said) > 0 {
		m.status.Warningf(statusTTLMedium, "%s", strings.Join(said, ". "))
	}
}
