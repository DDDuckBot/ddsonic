// ddsonic: the orders S lists a radio list's loaded rows in (#297). Kept in
// its own file so upstream merges stay conflict-free.

package library

import (
	"cmp"
	"slices"
	"strings"
	"unicode"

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
	// Sorts is the orders S cycles through, each once, the first the order
	// the list opens in. After the last, S comes back to the first, so a
	// list that opens in its own ranking (most trending, most popular) can
	// always be brought back to it.
	Sorts() []Sort
	// NaturalSort names SortNatural, the order the rows load in when that
	// order has a purpose of its own ("Most Trending"); "" when Sorts has
	// no SortNatural.
	NaturalSort() string
}

// Opening orders and cycles of the radio lists (#297). Each starts with the
// order its list opens in.
var (
	// sortsByName opens A–Z: Countries, under their headings.
	sortsByName = []Sort{SortAZ, SortZA, SortMost, SortLeast}
	// sortsByRank opens ranked, largest first: directory station lists
	// (Most Popular), Genres & Tags (Most Stations).
	sortsByRank = []Sort{SortMost, SortLeast, SortAZ, SortZA}
	// sortsNaturalFirst opens in the load's own order (Trending, most
	// trending first), then cycles as sortsByName does.
	sortsNaturalFirst = []Sort{SortNatural, SortAZ, SortZA, SortMost, SortLeast}
	// sortsAlphabetical is A–Z and Z–A only: Favorites, which keep no
	// numbers to rank by.
	sortsAlphabetical = []Sort{SortAZ, SortZA}
)

// OpeningSort is the order l opens in.
func OpeningSort(l SortableLevel) Sort {
	if sorts := l.Sorts(); len(sorts) > 0 {
		return sorts[0]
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

// NextSort is the order S moves l to from s: the next of l's Sorts, the
// first after the last. The ranked orders stay in the cycle when no row
// has a known rank: they then list the rows A–Z (SortedOrder), guessing no
// rank.
func NextSort(l SortableLevel, s Sort) Sort {
	sorts := l.Sorts()
	if len(sorts) == 0 {
		return SortAZ
	}
	i := slices.Index(sorts, s)
	return sorts[(i+1)%len(sorts)]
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

// FlatRankedLevel is a SortableLevel whose ranked orders list its rows in
// one list without headings, however its alphabetical orders group them:
// Countries, ranked worldwide by their stations. A row marked Subdivision
// (a home country's region) is no peer of the others: the ranked orders
// leave it out, and the alphabetical ones list it under its heading.
type FlatRankedLevel interface {
	FlatRanking()
}

// flatRanked reports whether l lists its rows flat in order s.
func flatRanked(l SortableLevel, s Sort) bool {
	_, ok := l.(FlatRankedLevel)
	return ok && (s == SortMost || s == SortLeast)
}

// Arrange is l's rows as loaded, entries, in order s: order holds each
// shown row's index in entries, and rows the rows as the list shows them.
// A FlatRankedLevel's ranked orders show its rows without their headings
// and leave out its Subdivision rows, so order may hold fewer indexes than
// entries; nothing else of a row changes.
func Arrange(l SortableLevel, entries []Entry, s Sort) (order []int, rows []Entry) {
	order = LevelOrder(l, entries, s)
	flat := flatRanked(l, s)
	rows = make([]Entry, len(order))
	for i, j := range order {
		rows[i] = entries[j]
		if flat {
			rows[i].Section = ""
		}
	}
	return order, rows
}

// LevelOrder returns the indexes of entries, l's rows as loaded, in order
// s (SortedOrder). A row S does not move in l keeps its index; the rows it
// moves fill the other places in order s. A FlatRankedLevel's ranked
// orders rank its rows in one list, without its Subdivision rows
// (FlatRankedLevel).
func LevelOrder(l SortableLevel, entries []Entry, s Sort) []int {
	if _, ok := l.(MixedLevel); !ok {
		return sortedOrder(entries, s, flatRanked(l, s))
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
// first appear.
//
// A–Z is the library's name order (catalog.SortKey: case and accents
// folded, leading punctuation dropped), Latin names first: a name whose
// first letter is not Latin follows every Latin one, and every name with no
// letter at all. Z–A reverses the names within each of the two groups and
// keeps the Latin names first. The ranked orders put rows with a known rank
// first, by rank; rows without a rank follow. Ties, and the rows without a
// rank, are in name order with no Latin-first group: a ranking has no
// script partition. Rows equal in every key keep their loaded
// order.
func SortedOrder(entries []Entry, s Sort) []int {
	return sortedOrder(entries, s, false)
}

// sortedOrder is SortedOrder; flat ranks the rows that are no Subdivision
// in one list and leaves out those that are.
func sortedOrder(entries []Entry, s Sort, flat bool) []int {
	section := map[string]int{}
	sectionOf := make([]int, len(entries))
	for i, e := range entries {
		if flat {
			continue // section 0, the one list; Subdivisions are left out below
		}
		if _, ok := section[e.Section]; !ok {
			section[e.Section] = len(section) + 1
		}
		sectionOf[i] = section[e.Section]
	}
	keys := make([]string, len(entries))
	latin := make([]bool, len(entries))
	for i, e := range entries {
		keys[i] = catalog.SortKey(e.Title)
		latin[i] = latinFirst(keys[i])
	}
	byName := func(a, b int) int {
		return cmp.Or(
			strings.Compare(keys[a], keys[b]),
			strings.Compare(entries[a].Title, entries[b].Title),
			strings.Compare(rowID(entries[a]), rowID(entries[b])),
		)
	}
	latinGroup := func(a, b int) int {
		if latin[a] == latin[b] {
			return 0
		}
		if latin[a] {
			return -1
		}
		return 1
	}
	order := make([]int, len(entries))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int {
		if c := cmp.Compare(sectionOf[a], sectionOf[b]); c != 0 || s == SortNatural {
			return c
		}
		ea, eb := entries[a], entries[b]
		switch s {
		case SortAZ:
			return cmp.Or(latinGroup(a, b), byName(a, b))
		case SortZA:
			return cmp.Or(latinGroup(a, b), byName(b, a))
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
	if flat {
		order = slices.DeleteFunc(order, func(i int) bool { return entries[i].Subdivision })
	}
	return order
}

// latinFirst reports whether a name with sort key key files with the Latin
// names: its first letter is Latin, or it has no letter at all.
func latinFirst(key string) bool {
	for _, r := range key {
		if unicode.IsLetter(r) {
			return unicode.Is(unicode.Latin, r)
		}
	}
	return true
}

// rowID tells apart rows of one name: a station's stream URL, else the
// row's ID.
func rowID(e Entry) string {
	if e.Track != nil {
		return e.Track.Path
	}
	return e.ID
}
