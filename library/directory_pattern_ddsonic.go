package library

// ddsonic: a /pattern/ search of the persistent radio directory (#325).
// The directory has no regular expressions of its own, so its pages are
// read in order, as All Stations reads them, and the stations whose name or
// tags match are kept: never the directory online, which a pattern is
// never sent to. Ordinary words beside the pattern are matched here too,
// by search's word rules: the directory's own word search, paged in name
// order, costs far more per page than reading the pages in order does.

import (
	"cmp"
	"context"
	"slices"

	"github.com/bjarneo/cliamp/catalog"
)

// directoryPatternPage is how many matches a page gathers before it stops
// reading the directory; a rare pattern reads to the end.
const directoryPatternPage = 100

// directoryPatternLevel is the persistent directory's stations matching q,
// which holds a /pattern/, A–Z or Z–A by name (S), a page at a time.
type directoryPatternLevel struct {
	dir      StationDirectory
	q        catalog.Query
	contains string // the inline filter's text (#329)
}

// Narrowed implements NarrowableLevel.
func (l *directoryPatternLevel) Narrowed(text string) Level {
	n := *l
	n.contains = text
	return &n
}

// Title is the directory search's, which this search stands in for.
func (*directoryPatternLevel) Title() string { return "Radio directory" }

// Load implements Level: the first page, A–Z.
func (l *directoryPatternLevel) Load(ctx context.Context) ([]Entry, error) {
	entries, _, err := l.LoadPage(ctx, SortAZ, "")
	return entries, err
}

// LoadPage implements PagedLevel: the matches of the directory's pages
// from after on, until a page's worth have matched or the directory ends.
// The token is the directory's, after the last page read.
func (l *directoryPatternLevel) LoadPage(ctx context.Context, s Sort, after string) ([]Entry, string, error) {
	q := DirectoryQuery{Contains: l.contains, Order: DirectoryByName, After: after}
	if s == SortZA {
		q.Order = DirectoryByNameDesc
	}
	narrowed := narrowedTerms(l.q.Terms)
	// Patterns first: folding a station's text for a word costs more.
	terms := slices.Clone(l.q.Terms)
	slices.SortStableFunc(terms, func(a, b catalog.Term) int {
		return cmp.Compare(boolInt(a.Pattern == nil), boolInt(b.Pattern == nil))
	})
	var out []Entry
	for {
		entries, next, err := directoryPage(ctx, l.dir, q)
		if err != nil {
			return nil, "", err
		}
		for _, e := range entries {
			if stationMatchesTerms(e.Track.Title, e.Track.Genre, terms, narrowed) {
				out = append(out, e)
			}
		}
		if next == "" || len(out) >= directoryPatternPage {
			return out, next, nil
		}
		q.After = next
	}
}

// stationMatchesTerms reports whether every term matches a directory
// station: its name or tags, as the term's field allows (title: the name,
// genre: the tags).
func stationMatchesTerms(name, tags string, terms []catalog.Term, narrowed bool) bool {
	for _, t := range terms {
		var fields []string
		switch t.Field {
		case catalog.FieldAny:
			fields = []string{name, tags}
		case catalog.FieldTitle:
			fields = []string{name}
		case catalog.FieldGenre:
			fields = []string{tags}
		}
		matched := false
		for _, f := range fields {
			matched = matched || termMatches(f, t, narrowed)
		}
		if !matched {
			return false
		}
	}
	return len(terms) > 0
}

// Ranking implements SortableLevel.
func (*directoryPatternLevel) Ranking() Ranking { return RankVotes }

// NaturalSort implements SortableLevel.
func (*directoryPatternLevel) NaturalSort() string { return "" }

// Sorts implements SortableLevel: A–Z, and S turns it Z–A and back.
func (*directoryPatternLevel) Sorts() []Sort { return sortsAlphabetical }

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
