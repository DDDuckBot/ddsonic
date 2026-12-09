package main

// ddsonic: the persistent directory's lists count their whole list where
// they read it (#297): the real store, the adapter and the library's
// levels, offline.

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/bjarneo/cliamp/external/radio"
	radiodir "github.com/bjarneo/cliamp/external/radio/directory"
	"github.com/bjarneo/cliamp/library"
)

// Every local station list says how many stations it holds: the stations
// its pages list, each once, in either order, matching the count its
// index row shows, and counting asks nothing of the network.
func TestRadioDirectoryListsCountWhatTheyList(t *testing.T) {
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
		want int
	}{
		{openEntry(t, browse, "All Stations"), 255},
		{openEntry(t, openEntry(t, browse, "Countries"), "Germany (250)"), 250},
		{openEntry(t, openEntry(t, browse, "Countries"), "Norway (3)"), 3},
		{openEntry(t, openEntry(t, browse, "Genres & Tags"), "pop (250)"), 250},
		{jazz, 3},
	} {
		cl, ok := c.l.(library.CountedLevel)
		if !ok {
			t.Errorf("%s (%T) does not count its stations", c.l.Title(), c.l)
			continue
		}
		for _, s := range []library.Sort{library.SortAZ, library.SortZA} {
			_, _, total, err := cl.LoadFirstPage(ctx, s)
			if listed := len(pageAllRows(t, c.l, s)); err != nil || total != listed || total != c.want {
				t.Errorf("%s in %v: total %d (%v), listed %d, want %d", c.l.Title(), s, total, err, listed, c.want)
			}
		}
	}
	if n := net.count() - before; n != 0 {
		t.Errorf("counting asked the network %d times", n)
	}
}
