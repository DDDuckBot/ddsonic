// ddsonic: the orders S lists a radio list's (#297), a catalog Albums,
// Artists or Local Genres list's (#301), or a source's favorite tracks'
// (§11) loaded rows in. Kept in its own
// file so upstream merges stay conflict-free.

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
	// SortArtistAZ and SortArtistZA list rows by their Entry.Artist, each
	// artist's rows A–Z by name. ddsonic: #301.
	SortArtistAZ
	SortArtistZA
	// SortRecentlyAdded and SortOldestAdded list rows by their
	// Entry.Added. ddsonic: #294.
	SortRecentlyAdded
	SortOldestAdded
	// SortHighestBitrate ranks stations by their Entry.Bitrate, highest
	// first: High Quality's. ddsonic: Omakase V.
	SortHighestBitrate
)

// Ranking is what a sortable list's rows rank by, their Entry.Rank.
type Ranking int

const (
	// RankVotes ranks stations by the directory's votes for them.
	RankVotes Ranking = iota
	// RankStations ranks categories (countries, tags) by how many
	// stations the directory lists in them.
	RankStations
	// RankRelease ranks albums by the release year their source gave.
	// Its alphabetical orders name what they sort ("Album A–Z"). ddsonic:
	// #301.
	RankRelease
	// RankAlbums ranks a catalog's categories (Local Genres) by how many
	// library albums they hold. ddsonic: #301.
	RankAlbums
	// RankFavorited ranks favorite tracks by when they were favorited,
	// the latest highest; unknown where the source recorded no such time.
	// Its ranked orders are Newest and Oldest First. ddsonic: §11, #301.
	RankFavorited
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
	// sortsByName opens A–Z: Countries, under their headings, and Local
	// Genres (#301).
	sortsByName = []Sort{SortAZ, SortZA, SortMost, SortLeast}
	// sortsByRank opens ranked, largest first: directory station lists
	// (Most Popular), Genres & Tags (Most Stations).
	sortsByRank = []Sort{SortMost, SortLeast, SortAZ, SortZA}
	// Radio → Discover's own lists (Omakase V §11): Trending and Popular
	// keep the directory's ranking alone, Trending as the directory sends
	// it, Popular by votes; Lossless opens Most Popular, then A–Z and Z–A;
	// High Quality adds the bitrate the directory reports.
	sortsTrending    = []Sort{SortNatural}
	sortsPopular     = []Sort{SortMost}
	sortsLossless    = []Sort{SortMost, SortAZ, SortZA}
	sortsHighQuality = []Sort{SortMost, SortAZ, SortZA, SortHighestBitrate}
	// sortsAlphabetical is A–Z and Z–A only: Favorites, which keep no
	// numbers to rank by, and a catalog's Artists (#301).
	sortsAlphabetical = []Sort{SortAZ, SortZA}
	// sortsAlbums opens Album A–Z: a catalog Albums list (#301). Newest and
	// Oldest Release are offered only where a row has a year, Recently and
	// Oldest Added only where a row has an added date (#294; NextLoadedSort).
	sortsAlbums = []Sort{SortAZ, SortZA, SortArtistAZ, SortArtistZA, SortMost, SortLeast,
		SortRecentlyAdded, SortOldestAdded}
	// sortsFavorites opens Newest First: a source's favorite tracks (§11).
	// Newest and Oldest First are offered only where a row's chronology is
	// known (NextLoadedSort, LoadedSort).
	sortsFavorites = []Sort{SortMost, SortLeast, SortAZ, SortZA}
)

// OpeningSort is the order l opens in.
func OpeningSort(l SortableLevel) Sort {
	if sorts := l.Sorts(); len(sorts) > 0 {
		return sorts[0]
	}
	return SortAZ
}

// AlbumSorts are the orders an Albums list offers, in S's cycle:
// Settings → Sorting → Albums lists them. ddsonic: Homeward §16.
func AlbumSorts() []Sort { return slices.Clone(sortsAlbums) }

// AlbumSortName names album order s as an Albums list's header does
// ("Album A–Z"); "" for an order Albums do not offer.
func AlbumSortName(s Sort) string { return albumSortNames[s] }

// DefaultSort is the order l opens in when albums is Albums' default
// order (Settings → Sorting → Albums): albums for an Albums list that
// offers it, else l's own opening order. Only Albums lists have a
// default; every other list opens as it always has. ddsonic: Homeward
// §16.
func DefaultSort(l SortableLevel, albums Sort) Sort {
	if l.Ranking() == RankRelease && slices.Contains(l.Sorts(), albums) {
		return albums
	}
	return OpeningSort(l)
}

// FirstLoadedSort is the order l's first loaded rows, entries, show in
// when the list opened in s: s itself when the rows offer it, else the
// list's own opening order as LoadedSort gives it. A default the rows give
// nothing to sort by (Newest Release without a year) so opens Album A–Z,
// not the next order of S's cycle. Later loads keep the list's order
// (LoadedSort). ddsonic: Homeward §16.
func FirstLoadedSort(l SortableLevel, s Sort, entries []Entry) Sort {
	if offered(l, s, entries) {
		return s
	}
	return LoadedSort(l, OpeningSort(l), entries)
}

// SortName names order s of l, as the header shows it.
func SortName(l SortableLevel, s Sort) string {
	if l.Ranking() == RankRelease {
		return albumSortNames[s]
	}
	votes := l.Ranking() == RankVotes
	albums := l.Ranking() == RankAlbums
	favorited := l.Ranking() == RankFavorited
	switch s {
	case SortNatural:
		return l.NaturalSort()
	case SortZA:
		return "Z–A"
	case SortHighestBitrate:
		return "Highest Bitrate"
	case SortMost:
		if favorited {
			return "Newest First"
		}
		if votes {
			return "Most Popular"
		}
		if albums {
			return "Most Albums"
		}
		return "Most Stations"
	case SortLeast:
		if favorited {
			return "Oldest First"
		}
		if votes {
			return "Least Popular"
		}
		if albums {
			return "Fewest Albums"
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

// albumSortNames names an Albums list's orders (#301).
var albumSortNames = map[Sort]string{
	SortAZ: "Album A–Z", SortZA: "Album Z–A",
	SortArtistAZ: "Artist A–Z", SortArtistZA: "Artist Z–A",
	SortMost: "Newest Release", SortLeast: "Oldest Release",
	SortRecentlyAdded: "Recently Added", SortOldestAdded: "Oldest Added",
}

// NextLoadedSort is NextSort for l's loaded rows, entries: it skips the
// orders the rows give nothing to sort by (offered). Other lists keep every
// order.
func NextLoadedSort(l SortableLevel, s Sort, entries []Entry) Sort {
	next := NextSort(l, s)
	for range l.Sorts() {
		if offered(l, next, entries) {
			break
		}
		next = NextSort(l, next)
	}
	return next
}

// LoadedSort is the order l's loaded rows, entries, show in when the list
// is in order s: s itself when the rows offer it, else the next order they
// do. A list of favorites whose chronology is unknown opens A–Z, as no
// row has a time to be Newest First by. ddsonic: §11.
func LoadedSort(l SortableLevel, s Sort, entries []Entry) Sort {
	if offered(l, s, entries) {
		return s
	}
	return NextLoadedSort(l, s, entries)
}

// offered reports whether order s of l has something to sort entries by:
// a list ranked by release (Albums) offers Newest and Oldest Release only
// where a row has a year, and Recently and Oldest Added only where a row
// has an added date (#294); favorites offer Newest and Oldest First only
// where a row's chronology is known (§11). The source gave nothing else.
func offered(l SortableLevel, s Sort, entries []Entry) bool {
	ranked := func() bool { return slices.ContainsFunc(entries, func(e Entry) bool { return e.Rank.Known }) }
	switch l.Ranking() {
	case RankRelease:
		switch s {
		case SortMost, SortLeast:
			return ranked()
		case SortRecentlyAdded, SortOldestAdded:
			return slices.ContainsFunc(entries, func(e Entry) bool { return !e.Added.IsZero() })
		}
	case RankFavorited:
		if s == SortMost || s == SortLeast {
			return ranked()
		}
	}
	return true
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
// s (SortedOrder). Every row takes part, whatever its source: in
// Favorites, stations and favorite channels sort together. A
// FlatRankedLevel's ranked orders rank its rows in one list, without its
// Subdivision rows (FlatRankedLevel).
func LevelOrder(l SortableLevel, entries []Entry, s Sort) []int {
	if s == SortNatural && l.NaturalSort() == homeCountryFirst { // ddsonic: home_country_ddsonic.go
		return homeFirstOrder(entries)
	}
	return sortedOrder(entries, s, flatRanked(l, s))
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
// script partition. Artist A–Z and Z–A order rows by their Entry.Artist,
// Latin artists first both ways, each artist's rows A–Z. Name order breaks
// a tie of titles by artist (#301). Recently and Oldest Added rank rows by
// their Entry.Added as the ranked orders do by rank: rows without a date
// last both ways, ties and the undated rows in name order (#294). Highest
// Bitrate ranks rows by their Entry.Bitrate, highest first, rows without
// one last, ties in name order. Rows equal in every key keep their loaded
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
	artistKeys := make([]string, len(entries))
	artistLatin := make([]bool, len(entries))
	for i, e := range entries {
		keys[i] = catalog.SortKey(cmp.Or(e.SortTitle, e.Title))
		latin[i] = latinFirst(keys[i])
		artistKeys[i] = catalog.SortKey(e.Artist)
		artistLatin[i] = latinFirst(artistKeys[i])
	}
	byName := func(a, b int) int {
		return cmp.Or(
			strings.Compare(keys[a], keys[b]),
			strings.Compare(artistKeys[a], artistKeys[b]),
			strings.Compare(entries[a].Title, entries[b].Title),
			strings.Compare(rowID(entries[a]), rowID(entries[b])),
		)
	}
	group := func(latin []bool, a, b int) int {
		if latin[a] == latin[b] {
			return 0
		}
		if latin[a] {
			return -1
		}
		return 1
	}
	latinGroup := func(a, b int) int { return group(latin, a, b) }
	// byArtist is artist name order, reversed for Z–A; Latin names come
	// first both ways.
	byArtist := func(a, b int, reverse bool) int {
		x, y := a, b
		if reverse {
			x, y = b, a
		}
		return cmp.Or(group(artistLatin, a, b), strings.Compare(artistKeys[x], artistKeys[y]),
			strings.Compare(entries[x].Artist, entries[y].Artist))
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
		case SortArtistAZ:
			return cmp.Or(byArtist(a, b, false), latinGroup(a, b), byName(a, b))
		case SortArtistZA:
			return cmp.Or(byArtist(a, b, true), latinGroup(a, b), byName(a, b))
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
		case SortHighestBitrate:
			if ea.Bitrate.Known != eb.Bitrate.Known {
				if ea.Bitrate.Known {
					return -1
				}
				return 1
			}
			if c := cmp.Compare(eb.Bitrate.N, ea.Bitrate.N); ea.Bitrate.Known && c != 0 {
				return c
			}
		case SortRecentlyAdded, SortOldestAdded:
			if ka, kb := !ea.Added.IsZero(), !eb.Added.IsZero(); ka != kb {
				if ka {
					return -1
				}
				return 1
			}
			if c := ea.Added.Compare(eb.Added); c != 0 {
				if s == SortRecentlyAdded {
					return -c
				}
				return c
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
