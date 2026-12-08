package model

// ddsonic: source: and type: retired from the search input (#325). The
// selectors do what they did (library_search_tabs.go), so a source: or
// type: the user types becomes the selector's choice once its word is done,
// and leaves the query, and the status line says so. The query language
// itself (catalog.ParseQuery) is unchanged: field terms and phrases stay in
// the query, and a source: or type: inside a phrase is text.

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/library"
)

// libSearchOperator is a retired operator found in the query: the bytes
// [start, end) it takes, with a space beside it, and what it chooses.
type libSearchOperator struct {
	start, end int
	source     string             // a source:, by catalog provider name
	kind       catalog.SearchKind // a type:
}

// libSearchOperators finds query's finished source: (or provider:) and type:
// words with a value the query language knows: those followed by a space,
// or with done (Enter), the last too. A word in quotes is a phrase's text.
func libSearchOperators(query string, done bool) []libSearchOperator {
	var ops []libSearchOperator
	quoted := false
	for i := 0; i < len(query); {
		r, size := utf8.DecodeRuneInString(query[i:])
		if r == '"' {
			quoted = !quoted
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
			j += size
		}
		word := query[i:j]
		finished := j < len(query) && query[j] != '"' || j == len(query) && done
		if op, ok := libSearchOperatorWord(word); ok && finished {
			op.start, op.end = i, j
			ops = append(ops, op)
		}
		i = j
	}
	return ops
}

// libSearchOperatorWord reads word as a retired operator, as the query
// language would: source:local, provider:spotify, type:albums.
func libSearchOperatorWord(word string) (libSearchOperator, bool) {
	name, value, ok := strings.Cut(word, ":")
	if !ok || value == "" {
		return libSearchOperator{}, false
	}
	value = strings.ToLower(value)
	switch strings.ToLower(name) {
	case "source", "provider":
		if slices.Contains([]string{catalog.Spotify, catalog.Local, catalog.Radio, catalog.Sounds}, value) {
			return libSearchOperator{source: value}, true
		}
	case "type":
		value = strings.TrimSuffix(value, "s")
		for _, k := range catalog.SearchKinds {
			if string(k) == value {
				return libSearchOperator{kind: k}, true
			}
		}
	}
	return libSearchOperator{}, false
}

// libSearchAdopt takes query's finished source: and type: words into the
// selectors and returns the query without them, moving the text cursor with
// the text it was in. A source that is not searched, or a type the source
// does not have, is said on the status line and chosen nowhere.
func (m *Model) libSearchAdopt(query string, done bool) string {
	ops := libSearchOperators(query, done)
	if len(ops) == 0 {
		return query
	}
	f := m.libTop()
	sl, _ := f.level.(library.SearchLevel)
	var chose, refused []string
	for _, op := range ops { // sources first: a new one resets the type
		if op.source == "" {
			continue
		}
		label := library.SourceLabel(op.source)
		sources := libSearchSources(f)
		switch {
		case slices.Contains(sources, op.source):
			if m.libSearchShown(f) != op.source && f.tabs != nil {
				f.tabs.marks[m.libSearchShown(f)] = f.mark()
			}
			m.libSearchSetSource(op.source)
			chose = append(chose, "source "+label)
		case sources == nil && sl != nil && slices.Equal(sl.Sources(), []string{op.source}):
			chose = append(chose, "source "+label) // the only source: chosen already
		default:
			refused = append(refused, label+" is not searched here")
		}
	}
	for _, op := range ops {
		if op.kind == "" {
			continue
		}
		typ := library.SearchTypeOf(op.kind)
		shown := m.libSearchShown(f)
		if slices.Contains(libSearchTypes(f, shown), typ) {
			m.lib.searchType = typ
			chose = append(chose, "type "+typ)
		} else {
			name := library.SourceLabel(shown)
			if name == "" {
				name = "Search"
			}
			refused = append(refused, name+" has no "+strings.ToLower(typ)+" to choose")
		}
	}
	query = m.libSearchCut(query, ops)
	switch {
	case len(refused) > 0:
		m.status.Warningf(statusTTLMedium, "%s; use Shift ↑ ↓ for the source, Shift ← → for the type", strings.Join(refused, "; "))
	default:
		m.status.Showf(statusTTLMedium, "Search: %s chosen (source: and type: are now Shift ↑ ↓ and Shift ← →)", strings.Join(chose, ", "))
	}
	return query
}

// libSearchCut removes ops' words from query, each with a space beside it,
// and moves the text cursor with the text it was in.
func (m *Model) libSearchCut(query string, ops []libSearchOperator) string {
	m.textInput.begin(librarySearchField, query)
	cursor := m.textInput.cursor
	for _, op := range slices.Backward(ops) {
		start, end := op.start, op.end
		if end < len(query) && query[end] == ' ' {
			end++
		} else if start > 0 && query[start-1] == ' ' {
			start--
		}
		switch {
		case cursor >= end:
			cursor -= end - start
		case cursor > start:
			cursor = start
		}
		query = query[:start] + query[end:]
	}
	m.textInput.cursor = cursor
	return query
}
