package library

// ddsonic: the name orders S lists rows in (#297).

import (
	"slices"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/provider"
)

// A–Z files Latin names first, accents folded ("Émile" under e), then the
// names whose first letter is of another script, by code point; a name
// with no letter files with the Latin ones. Z–A reverses each group and
// keeps the Latin names first. A ranking has no script partition: rows of
// one count are in plain name order, a fullwidth Latin name after the
// Greek and Cyrillic ones as its code point puts it.
func TestSortedOrderLatinFirstOnlyAlphabetically(t *testing.T) {
	names := []string{"Радио Rock", "zeta", "Ｊazz", "Ωmega", "Émile", "джаз", "Rock Радио", "123"}
	entries := make([]Entry, len(names))
	for i, n := range names {
		entries[i] = Entry{Title: n, Rank: provider.Counted(1)}
	}
	titles := func(s Sort) []string {
		var out []string
		for _, i := range SortedOrder(entries, s) {
			out = append(out, entries[i].Title)
		}
		return out
	}
	for _, c := range []struct {
		s    Sort
		want []string
	}{
		{SortAZ, []string{"123", "Émile", "Rock Радио", "zeta", "Ｊazz", "Ωmega", "джаз", "Радио Rock"}},
		{SortZA, []string{"Ｊazz", "zeta", "Rock Радио", "Émile", "123", "Радио Rock", "джаз", "Ωmega"}},
		{SortMost, []string{"123", "Émile", "Rock Радио", "zeta", "Ωmega", "джаз", "Радио Rock", "Ｊazz"}},
		{SortLeast, []string{"123", "Émile", "Rock Радио", "zeta", "Ωmega", "джаз", "Радио Rock", "Ｊazz"}},
	} {
		if got := titles(c.s); !slices.Equal(got, c.want) {
			t.Errorf("order %d = %q, want %q", c.s, got, c.want)
		}
	}
}

// The lists open in the orders their purpose gives them, as the header
// names them, and S comes back to that order after the others. The
// directory's search opens Most Popular: the directory ranks a name
// search by votes and has no relevance order, so none is claimed.
func TestRadioListsOpenInTheirOwnOrders(t *testing.T) {
	prov := &shuffledRadio{fakeProvider: fakeProvider{name: "Radio"}, stations: unsortedStations}
	r := radio(prov, nil, nil, nil)
	browse := child(t, r, "Browse Stations")
	for _, c := range []struct {
		name  string
		l     Level
		cycle []string
	}{
		{"Countries", child(t, browse, "Countries"), []string{"A–Z", "Z–A", "Most Stations", "Fewest Stations"}},
		{"a country's stations", child(t, child(t, browse, "Countries"), "Sweden"), []string{"Most Popular", "Least Popular", "A–Z", "Z–A"}},
		{"a tag's stations", child(t, child(t, browse, "Genres & Tags"), "jazz (100)"), []string{"Most Popular", "Least Popular", "A–Z", "Z–A"}},
		{"the directory's search", directorySearch(t, prov), []string{"Most Popular", "Least Popular", "A–Z", "Z–A"}},
		{"Favorites", child(t, r, "Favorites"), []string{"A–Z", "Z–A"}},
	} {
		sl, ok := c.l.(SortableLevel)
		if !ok {
			t.Errorf("%s does not sort", c.name)
			continue
		}
		var got []string
		s := OpeningSort(sl)
		for range len(c.cycle) + 1 {
			got = append(got, SortName(sl, s))
			s = NextSort(sl, s)
		}
		if want := append(slices.Clone(c.cycle), c.cycle[0]); !slices.Equal(got, want) {
			t.Errorf("%s opens and cycles %q, want %q", c.name, got, want)
		}
	}
}

// Artist A–Z and Z–A (#301) put the Latin artists first both ways, each
// artist's albums A–Z, and a tie of titles goes by artist in Album A–Z.
func TestSortedOrderByArtistLatinFirst(t *testing.T) {
	entries := []Entry{
		{ID: "1", Title: "Beta", Artist: "Чайковский"},
		{ID: "2", Title: "Same", Artist: "Ozawa"},
		{ID: "3", Title: "Alpha", Artist: "Ozawa"},
		{ID: "4", Title: "Same", Artist: "Abbado"},
	}
	ids := func(s Sort) []string {
		var out []string
		for _, i := range SortedOrder(entries, s) {
			out = append(out, entries[i].ID)
		}
		return out
	}
	for _, c := range []struct {
		s    Sort
		want []string
	}{
		{SortAZ, []string{"3", "1", "4", "2"}},
		{SortArtistAZ, []string{"4", "3", "2", "1"}},
		{SortArtistZA, []string{"3", "2", "4", "1"}},
	} {
		if got := ids(c.s); !slices.Equal(got, c.want) {
			t.Errorf("order %d = %q, want %q", c.s, got, c.want)
		}
	}
}

// Recently and Oldest Added list rows by their Entry.Added: rows without a
// date last both ways, rows of one date and the undated ones in name order
// both ways. ddsonic: #294.
func TestSortedOrderByAddedDate(t *testing.T) {
	at := func(d int) time.Time { return time.Date(2024, 1, d, 0, 0, 0, 0, time.UTC) }
	entries := []Entry{
		{ID: "1", Title: "Gamma"},
		{ID: "2", Title: "delta", Added: at(5)},
		{ID: "3", Title: "Alpha"},
		{ID: "4", Title: "Beta", Added: at(5)},
		{ID: "5", Title: "Echo", Added: at(2)},
		{ID: "6", Title: "Zulu", Added: time.UnixMilli(0)},
	}
	titlesIn := func(order []int) []string {
		var out []string
		for _, i := range order {
			out = append(out, entries[i].Title)
		}
		return out
	}
	if got, want := titlesIn(SortedOrder(entries, SortRecentlyAdded)), []string{"Beta", "delta", "Echo", "Zulu", "Alpha", "Gamma"}; !slices.Equal(got, want) {
		t.Errorf("Recently Added = %q, want %q", got, want)
	}
	if got, want := titlesIn(SortedOrder(entries, SortOldestAdded)), []string{"Zulu", "Echo", "Beta", "delta", "Alpha", "Gamma"}; !slices.Equal(got, want) {
		t.Errorf("Oldest Added = %q, want %q", got, want)
	}
}
