// ddsonic: the orders S lists a radio list's loaded rows in (#297). Kept in
// its own file so upstream merges stay conflict-free.

package library

import (
	"cmp"
	"slices"
	"strings"

	"github.com/bjarneo/cliamp/catalog"
)

// Sort is an order S can list a SortableLevel's loaded rows in.
type Sort int

const (
	// SortNatural is the order the rows load in, where that order has a
	// purpose of its own: Trending Stations, most trending first.
	SortNatural Sort = iota
	SortAZ
	SortZA
	// SortMost and SortLeast rank rows by their Entry.Rank.
	SortMost
	SortLeast
)

// Ranking is what a sortable list's rows rank by, their Entry.Rank.
type Ranking int

const (
	// RankVotes ranks stations by the directory's votes for them.
	RankVotes Ranking = iota
	// RankStations ranks categories (countries, tags) by how many
	// stations the directory lists in them.
	RankStations
)

// SortableLevel is implemented by the levels S sorts. It is an explicit
// opt-in: a list whose order means something S would lose (a history,
// newest first) does not implement it. The UI sorts the rows a load
// returned; S never loads them again.
type SortableLevel interface {
	Ranking() Ranking
	// NaturalSort names the order the rows load in when the list opens in
	// that order ("Most Trending"); "" when it opens A–Z.
	NaturalSort() string
}

// OpeningSort is the order l opens in.
func OpeningSort(l SortableLevel) Sort {
	if l.NaturalSort() != "" {
		return SortNatural
	}
	return SortAZ
}

// SortName names order s of l, as the header shows it.
func SortName(l SortableLevel, s Sort) string {
	votes := l.Ranking() == RankVotes
	switch s {
	case SortNatural:
		return l.NaturalSort()
	case SortZA:
		return "Z–A"
	case SortMost:
		if votes {
			return "Most Popular"
		}
		return "Most Stations"
	case SortLeast:
		if votes {
			return "Least Popular"
		}
		return "Fewest Stations"
	}
	return "A–Z"
}

// NextSort is the order S moves to from s: A–Z, Z–A, most, least, and A–Z
// again. A list that opened in its natural order moves to A–Z and does not
// come back to it until it is opened again. The ranked orders stay in the
// cycle when no row has a known rank: they then list the rows A–Z
// (SortedOrder), guessing no rank.
func NextSort(s Sort) Sort {
	switch s {
	case SortAZ:
		return SortZA
	case SortZA:
		return SortMost
	case SortMost:
		return SortLeast
	}
	return SortAZ
}

// MixedLevel is a SortableLevel some of whose rows S leaves where they
// load: in Favorites, the favorite channels among the starred stations.
// SortsRow reports whether S moves e; S orders those rows among the places
// they hold.
type MixedLevel interface {
	SortsRow(e Entry) bool
}

// sortsRow reports whether S moves e in l.
func sortsRow(l SortableLevel, e Entry) bool {
	ml, ok := l.(MixedLevel)
	return !ok || ml.SortsRow(e)
}

// SortedRows is how many of entries S moves in l.
func SortedRows(l SortableLevel, entries []Entry) int {
	n := 0
	for _, e := range entries {
		if sortsRow(l, e) {
			n++
		}
	}
	return n
}

// LevelOrder returns the indexes of entries, l's rows as loaded, in order
// s (SortedOrder). A row S does not move in l keeps its index; the rows it
// moves fill the other places in order s.
func LevelOrder(l SortableLevel, entries []Entry, s Sort) []int {
	if _, ok := l.(MixedLevel); !ok {
		return SortedOrder(entries, s)
	}
	var moved []int
	var rows []Entry
	for i, e := range entries {
		if sortsRow(l, e) {
			moved = append(moved, i)
			rows = append(rows, e)
		}
	}
	order := make([]int, len(entries))
	for i := range order {
		order[i] = i
	}
	for k, j := range SortedOrder(rows, s) {
		order[moved[k]] = moved[j]
	}
	return order
}

// SortedOrder returns the indexes of entries, the rows as loaded, in order
// s. Rows stay under their section headings, sections in the order they
// first appear. A–Z is the library's name order (sortedByName); Z–A is its
// reverse. The ranked orders put rows with a known rank first, by rank,
// ties A–Z; rows without one follow, A–Z. Rows equal in every key keep
// their loaded order.
func SortedOrder(entries []Entry, s Sort) []int {
	section := map[string]int{}
	for _, e := range entries {
		if _, ok := section[e.Section]; !ok {
			section[e.Section] = len(section)
		}
	}
	keys := make([]string, len(entries))
	for i, e := range entries {
		keys[i] = catalog.SortKey(e.Title)
	}
	byName := func(a, b int) int {
		return cmp.Or(
			strings.Compare(keys[a], keys[b]),
			strings.Compare(entries[a].Title, entries[b].Title),
			strings.Compare(rowID(entries[a]), rowID(entries[b])),
		)
	}
	order := make([]int, len(entries))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		ea, eb := entries[a], entries[b]
		if c := cmp.Compare(section[ea.Section], section[eb.Section]); c != 0 || s == SortNatural {
			return c
		}
		switch s {
		case SortZA:
			return byName(b, a)
		case SortMost, SortLeast:
			if ea.Rank.Known != eb.Rank.Known {
				if ea.Rank.Known {
					return -1
				}
				return 1
			}
			if ea.Rank.Known && ea.Rank.N != eb.Rank.N {
				if s == SortMost {
					return cmp.Compare(eb.Rank.N, ea.Rank.N)
				}
				return cmp.Compare(ea.Rank.N, eb.Rank.N)
			}
		}
		return byName(a, b)
	})
	return order
}

// rowID tells apart rows of one name: a station's stream URL, else the
// row's ID.
func rowID(e Entry) string {
	if e.Track != nil {
		return e.Track.Path
	}
	return e.ID
}
