package main

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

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
