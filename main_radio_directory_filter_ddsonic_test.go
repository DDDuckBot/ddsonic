package main

// ddsonic (#329): the inline filter over the persistent directory's lists:
// the real store, the adapter and the library's levels, offline.

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/external/radio"
	radiodir "github.com/bjarneo/cliamp/external/radio/directory"
	"github.com/bjarneo/cliamp/library"
)

// Each paged directory list narrows to the stations of its own list whose
// name holds the text, every one of them however far down it is, counted
// as listed, in either order; a blank text is the whole list again, and
// none of it asks the network.
func TestRadioDirectoryListsNarrowWhereTheyRead(t *testing.T) {
	net := refuseNetwork(t)
	t.Setenv("HOME", t.TempDir())
	ctx := context.Background()
	store, err := radiodir.Open(ctx, filepath.Join(t.TempDir(), "radio-directory.db"), radiodir.Options{MinStations: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.Replace(ctx, indexedExport(t), radiodir.Source{}); err != nil {
		t.Fatal(err)
	}
	rp := radio.New(radio.Options{Country: radio.CountryDeclined})
	r := openEntry(t, library.Root(library.Sources{Radio: rp, RadioDirectory: radioDirectory{store}}), "Radio")
	browse := openEntry(t, r, "Browse Stations")
	before := net.count()

	jazz := openEntry(t, openEntry(t, openEntry(t, openEntry(t, r, "Discover"), "Genres & Moods"), "Genres"), "Jazz")
	for _, c := range []struct {
		l    library.Level
		text string
		want int
	}{
		{openEntry(t, browse, "All Stations"), "WELLE 2", 50}, // Welle 200…249, beyond the first page
		{openEntry(t, browse, "All Stations"), "e 24", 10},
		{openEntry(t, openEntry(t, browse, "Countries"), "Germany (250)"), "welle 24", 10},
		{openEntry(t, openEntry(t, browse, "Countries"), "Norway (3)"), "welle", 0},
		{openEntry(t, openEntry(t, browse, "Genres & Tags"), "pop (250)"), "9", 43},
		{jazz, "fjord 1", 1},
	} {
		nl, ok := c.l.(library.NarrowableLevel)
		if !ok {
			t.Errorf("%s (%T) does not narrow where it reads", c.l.Title(), c.l)
			continue
		}
		narrowed := nl.Narrowed(c.text)
		if narrowed.Title() != c.l.Title() {
			t.Errorf("narrowed %s is titled %q", c.l.Title(), narrowed.Title())
		}
		for _, s := range []library.Sort{library.SortAZ, library.SortZA} {
			_, _, total, err := narrowed.(library.CountedLevel).LoadFirstPage(ctx, s)
			listed := pageAllRows(t, narrowed, s)
			if err != nil || total != len(listed) || total != c.want {
				t.Errorf("%s ∋ %q in %v: total %d (%v), listed %d, want %d", c.l.Title(), c.text, s, total, err, len(listed), c.want)
			}
			for _, name := range listed {
				if !strings.Contains(strings.ToLower(name), strings.ToLower(c.text)) {
					t.Errorf("%s ∋ %q lists %q", c.l.Title(), c.text, name)
				}
			}
			whole := pageAllRows(t, c.l, s)
			if !slices.Equal(pageAllRows(t, nl.Narrowed(" "), s), whole) {
				t.Errorf("%s: a blank filter is not the whole list", c.l.Title())
			}
			if slices.IsSorted(listed) != (s == library.SortAZ) && len(listed) > 1 {
				t.Errorf("%s ∋ %q in %v lists out of order: %q", c.l.Title(), c.text, s, listed)
			}
		}
	}
	if n := net.count() - before; n != 0 {
		t.Errorf("filtering asked the network %d times", n)
	}
}
