package model

import (
	"strings"

	"github.com/bjarneo/cliamp/catalog"
)

// updateSearch narrows the queue to the tracks whose shown name holds the
// query, case and accents folded, in the queue's order, as a library list's
// filter does (ddsonic #329, owner decision 7586331292): no fuzzy match and
// no ranking. With no query the whole queue shows. The highlighted track
// stays highlighted while it matches; otherwise the first match is.
func (m *Model) updateSearch() {
	keep := -1
	if m.search.cursor >= 0 && m.search.cursor < len(m.search.results) {
		keep = m.search.results[m.search.cursor]
	}
	m.search.results = nil
	m.search.cursor, m.search.scroll = 0, 0
	needle := ""
	if strings.TrimSpace(m.search.query) != "" {
		needle = catalog.Fold(m.search.query)
	}
	for i, t := range m.playlist.Tracks() {
		if needle != "" && !strings.Contains(catalog.Fold(trackViewName(t)), needle) {
			continue
		}
		if i == keep {
			m.search.cursor = len(m.search.results)
		}
		m.search.results = append(m.search.results, i)
	}
	m.searchMaybeAdjustScroll(m.searchVisible())
}
