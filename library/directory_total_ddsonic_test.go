package library

import (
	"context"
	"slices"
	"testing"
)

// countedThrough loads l's first page in order s as a CountedLevel and
// checks it against paging through l: the same first rows, and a total
// that is every row the pages list (#297).
func countedThrough(t *testing.T, l Level, s Sort) int {
	t.Helper()
	cl, ok := l.(CountedLevel)
	if !ok {
		t.Fatalf("%s (%T) is not a CountedLevel", l.Title(), l)
	}
	entries, next, total, err := cl.LoadFirstPage(context.Background(), s)
	if err != nil {
		t.Fatalf("%s LoadFirstPage(%v) error = %v", l.Title(), s, err)
	}
	first, firstNext, _ := cl.LoadPage(context.Background(), s, "")
	if !slices.Equal(titles(entries), titles(first)) || next != firstNext {
		t.Errorf("%s LoadFirstPage(%v) = %q, %q; LoadPage's first = %q, %q", l.Title(), s, titles(entries), next, titles(first), firstNext)
	}
	if all := pageThrough(t, l, s); total != len(all) {
		t.Errorf("%s total in %v = %d, want %d, the rows its pages list", l.Title(), s, total, len(all))
	}
	return total
}

// The persistent directory's paged lists say how many stations each holds
// in all, not only the rows loaded: All Stations, a country's and a tag's
// stations, a Genres & Moods shelf, and the directory's word search.
func TestDirectoryListsCountTheirWholeList(t *testing.T) {
	dir := &fakeDirectory{names: []string{"Alpha", "Beta", "Gamma", "Delta Holst", "Holst FM"}, size: 2, imported: true}
	all := child(t, child(t, radio(&fakeProvider{name: "Radio"}, nil, nil, dir), "Browse Stations"), "All Stations")
	for _, s := range []Sort{SortAZ, SortZA} {
		if n := countedThrough(t, all, s); n != 5 {
			t.Errorf("All Stations total in %v = %d, want 5", s, n)
		}
	}
	jazz := child(t, child(t, child(t, discoverWithDirectory(t, dir), "Genres & Moods"), "Genres"), "Jazz")
	countedThrough(t, jazz, SortAZ)

	_, search := directorySearchFixture(t, dir)
	found := directoryRow(t, searchFor(t, search, "holst")).Open
	for _, s := range []Sort{SortNatural, SortAZ, SortZA} {
		if n := countedThrough(t, found, s); n != 2 {
			t.Errorf("directory search total in %v = %d, want 2", s, n)
		}
	}

	_, d, browse := newIndexedFixture(t)
	d.imported = true
	de := child(t, child(t, browse, "Countries"), "local DE")
	if n := countedThrough(t, de, SortZA); n != 250 {
		t.Errorf("a country's total = %d, want its 250 stations", n)
	}
	jazzTag := child(t, child(t, browse, "Genres & Tags"), "local jazz")
	if n := countedThrough(t, jazzTag, SortAZ); n != 7 {
		t.Errorf("a tag's total = %d, want its 7 stations", n)
	}
}

// A /pattern/ search keeps the stations it matches as it reads the
// directory's pages, so it cannot know their number without reading the
// whole directory: it says none, and shows the rows it has.
func TestDirectoryPatternSearchIsNotCounted(t *testing.T) {
	dir := &fakeDirectory{names: []string{"Holst FM", "Radio Holst"}, size: 2, imported: true}
	_, search := directorySearchFixture(t, dir)
	if l := directoryRow(t, searchFor(t, search, `/^holst/`)).Open; isCounted(l) {
		t.Errorf("the /pattern/ search (%T) is a CountedLevel", l)
	}
}

func isCounted(l Level) bool { _, ok := l.(CountedLevel); return ok }
