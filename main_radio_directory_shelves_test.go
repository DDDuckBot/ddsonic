package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/bjarneo/cliamp/external/radio"
	radiodir "github.com/bjarneo/cliamp/external/radio/directory"
	"github.com/bjarneo/cliamp/library"
)

// A Discover shelf's tags reach the persistent directory: its stations are
// those carrying one of them, and a shelf none carries is empty, not the
// whole directory.
func TestRadioDirectoryAdapterShelfTags(t *testing.T) {
	ctx := context.Background()
	store, err := radiodir.Open(ctx, filepath.Join(t.TempDir(), "radio-directory.db"), radiodir.Options{MinStations: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.Replace(ctx, directoryExport(t, "Beta", "Alpha"), radiodir.Source{}); err != nil {
		t.Fatal(err)
	}
	dir := radioDirectory{store}

	jazz, err := dir.Stations(ctx, library.DirectoryQuery{AnyTags: []string{"flac", "jazz"}})
	if got := pageTitles(jazz); err != nil || !slices.Equal(got, []string{"Alpha · Sweden", "Beta · Sweden"}) {
		t.Errorf("jazz shelf = %q, %v; want both stations A–Z", got, err)
	}
	flac, err := dir.Stations(ctx, library.DirectoryQuery{AnyTags: []string{"flac"}})
	if err != nil || len(flac.Stations) != 0 {
		t.Errorf("flac shelf = %q, %v; want none", pageTitles(flac), err)
	}
}

// TestDiscoverShelvesRetainedExport walks Radio → Discover → Genres & Moods
// on the retained production export (Ducklab Report 9d956375fc7c) when
// DDSONIC_RADIO_EXPORT names it, and counts every shelf to its last page.
// Each mood lists exactly the stations carrying one of its approved tags,
// case-folded; no curated shelf is empty. It skips without the export.
func TestDiscoverShelvesRetainedExport(t *testing.T) {
	path := os.Getenv("DDSONIC_RADIO_EXPORT")
	if path == "" {
		t.Skip("DDSONIC_RADIO_EXPORT is not set")
	}
	ctx := context.Background()
	store, err := radiodir.Open(ctx, filepath.Join(t.TempDir(), "radio-directory.db"), radiodir.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Replace(ctx, f, radiodir.Source{}); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if st, err := store.Status(ctx); err != nil || st.SHA256 != "4426121c8a91ed01bbcdda0969308211f6d51d45dcf001b4711d3d0f9523e105" {
		t.Fatalf("export SHA-256 = %s, %v; want the retained export", st.SHA256, err)
	}

	open := func(l library.Level, title string) library.Level {
		t.Helper()
		entries, err := l.Load(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if e.Title == title {
				return e.Open
			}
		}
		t.Fatalf("no %q in %s", title, l.Title())
		return nil
	}
	count := func(l library.Level) int {
		t.Helper()
		pl := l.(library.PagedLevel)
		seen, ids, next := 0, map[string]bool{}, ""
		for {
			rows, n, err := pl.LoadPage(ctx, library.SortAZ, next)
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range rows {
				if ids[e.ID] {
					t.Fatalf("%s lists %s twice", l.Title(), e.ID)
				}
				ids[e.ID] = true
			}
			if seen += len(rows); n == "" {
				return seen
			}
			next = n
		}
	}

	l := library.Root(library.Sources{Radio: radio.New(radio.Options{}), RadioDirectory: radioDirectory{store}})
	for _, title := range []string{"Radio", "Discover", "Genres & Moods"} {
		l = open(l, title)
	}
	moods := open(l, "Moods")
	// The approved counts (Omakase moods scope), exact case-folded tags in
	// the raw export, less one: the station whose relax tag is its 67th
	// distinct tag, past the 64 the import keeps per station, is not
	// Relaxation's (282 in the raw export).
	want := map[string]int{"Chill": 551, "Focus": 41, "Meditation": 66, "Relaxation": 281, "Sleep": 49}
	shelves, err := moods.Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(shelves) != len(want) {
		t.Errorf("Moods = %d shelves, want %d", len(shelves), len(want))
	}
	for _, e := range shelves {
		if got := count(e.Open); got != want[e.Title] {
			t.Errorf("Moods → %s = %d stations, want %d", e.Title, got, want[e.Title])
		}
	}

	genres, err := open(l, "Genres").Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range genres {
		n := count(e.Open)
		if n == 0 {
			t.Errorf("Genres → %s is empty", e.Title)
		}
		t.Logf("Genres → %s: %d stations", e.Title, n)
	}
}
