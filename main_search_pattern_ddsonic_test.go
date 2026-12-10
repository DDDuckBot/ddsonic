package main

// ddsonic (#325): a /pattern/ search through the library root main builds,
// over the runtime's real catalog and radio directory stores. The only
// network the runtime has is the recording export transport: a pattern
// adds no request to it, before or after an import.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/catalog/sqlite"
	"github.com/bjarneo/cliamp/config"
	"github.com/bjarneo/cliamp/external/radio"
	"github.com/bjarneo/cliamp/external/radio/directory"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/ui/model"
)

func TestPatternSearchThroughTheRuntime(t *testing.T) {
	export := &fakeExport{t: t}
	useFakeExport(t, export)
	cfgDir := os.Getenv("DDSONIC_CONFIG_DIR")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"radios.toml":          "[[station]]\nname = \"Jazz Custom\"\nurl = \"https://custom.example/live\"\n",
		"radio_favorites.toml": "[[station]]\nname = \"Jazz Favorite\"\nurl = \"https://favorite.example/live\"\n",
	} {
		if err := os.WriteFile(filepath.Join(cfgDir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	rp := radio.New(radio.Options{Country: radio.CountryDeclined})
	rt := openCatalog(nil, rp, config.Config{}) // automatic refresh off
	defer rt.close()
	sent := make(chan tea.Msg, 16)
	rt.send = func(m tea.Msg) { sent <- m }
	rt.startRuns()
	awaitRadioRows(t, sent)
	src := librarySources([]model.ProviderEntry{{Key: "radio", Provider: rp}}, "", rt)
	src.RadioDirectory = rt.radioDirectory() // as main does

	// Before an import: the catalog's stations, favorite first, and no row
	// that would search the directory online.
	before := radioTabOf(t, src, `/^jazz (custom|favorite)$/`)
	if got := titlesOf(before); !slices.Equal(got, []string{"Jazz Favorite", "Jazz Custom"}) {
		t.Errorf("Radio tab before an import = %q, want the favorite, then the radios.toml station", got)
	}
	if n := len(export.sent()); n != 0 {
		t.Fatalf("%d requests before an import", n)
	}
	search := openEntry(t, library.Root(src), "Search").(library.SearchLevel)
	if rows, err := search.WithQuery(`/(5|6/`).Load(context.Background()); err == nil || len(rows) != 0 {
		t.Errorf("a malformed pattern listed %q, %v", titlesOf(rows), err)
	}

	rt.refresh(catalog.Radio)
	for {
		if m := awaitDirectory(t, sent); m.Phase == model.CatalogSyncFinished {
			if m.Err != nil {
				t.Fatalf("import: %v", m.Err)
			}
			break
		}
	}
	after := radioTabOf(t, src, `/^(alpha|charlie)/`)
	row := after[len(after)-1]
	if row.Title != "Search the radio directory for “/^(alpha|charlie)/”" {
		t.Fatalf("last Radio row %q", row.Title)
	}
	pl, ok := row.Open.(library.PagedLevel)
	if !ok {
		t.Fatalf("the directory row opens %T, not the directory", row.Open)
	}
	rows, next, err := pl.LoadPage(context.Background(), library.SortAZ, "")
	if got := titlesOf(rows); err != nil || next != "" || !slices.Equal(got, []string{"alpha radio · Sweden", "Charlie Jazz · Sweden"}) {
		t.Errorf("directory pattern search = %q, %q, %v", got, next, err)
	}
	if n := len(export.sent()); n != 1 {
		t.Errorf("%d export requests, want the one import", n)
	}
}

// directoryStations is the large fixture's station count: about the Radio
// Browser directory's size.
const directoryStations = 58_000

// A pattern search of a directory of Radio Browser's size reads it a page
// at a time: a common pattern stops after a page of matches, a rare one
// reads to the end. It logs how long each takes.
func TestPatternSearchLargeDirectory(t *testing.T) {
	if testing.Short() {
		t.Skip("imports 58,000 stations")
	}
	ctx := context.Background()
	store, err := directory.Open(ctx, filepath.Join(t.TempDir(), "radio-directory.db"), directory.Options{MinStations: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	names := make([]string, directoryStations)
	for i := range names {
		names[i] = fmt.Sprintf("Station %05d %s", i, []string{"Rock", "Jazz", "News", "Classical"}[i%4])
	}
	if _, err := store.Replace(ctx, directoryExport(t, names...), directory.Source{URL: directory.ExportURL}); err != nil {
		t.Fatal(err)
	}
	dir := radioDirectory{store: store}
	cat, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer cat.Close()
	for _, c := range []struct {
		pattern string
		want    int  // matches on the first page
		more    bool // a next page
	}{
		// A station is matched as listed, "Name · Country", and by its tags.
		{`/ classical ·/`, 100, true}, // a page of matches, read from the first pages
		{`/^station 4242\d/`, 10, false},
		{`/zzz/`, 0, false},
		{`jazz /^station 0000\d/`, 10, false}, // jazz: every fixture station's tag
	} {
		search := openEntry(t, library.Root(library.Sources{Radio: radio.New(radio.Options{Country: radio.CountryDeclined}),
			RadioDirectory: dir, Catalog: cat}), "Search").(library.SearchLevel)
		var row library.Entry
		for _, e := range loadEntries(t, ctx, search.WithQuery(c.pattern)) {
			if library.SearchBeyond(e) {
				row = e
			}
		}
		pl, ok := row.Open.(library.PagedLevel)
		if !ok {
			t.Fatalf("%s: no directory row", c.pattern)
		}
		start := time.Now()
		rows, next, err := pl.LoadPage(ctx, library.SortAZ, "")
		took := time.Since(start)
		if err != nil || len(rows) < c.want || len(rows) > c.want+99 || (next != "") != c.more {
			t.Errorf("%s: %d rows, next %q, %v; want %d, more %v", c.pattern, len(rows), next, err, c.want, c.more)
		}
		t.Logf("%s over %d stations: %d matches on the first page in %v", c.pattern, directoryStations, len(rows), took)
	}
}
