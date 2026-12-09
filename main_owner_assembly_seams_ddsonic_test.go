package main

// ddsonic (Omakase V owner assembly): a seam between two independently
// reviewed changes, Home Country First in Countries (§17) and the station
// count of a paged directory list (§6). Driven through the library with
// the real radio provider and store; nothing leaves the process.

import (
	"context"
	"testing"

	"github.com/bjarneo/cliamp/external/radio"
	"github.com/bjarneo/cliamp/library"
)

// The country Home Country First puts on top opens the local copy's
// station list, which counts every station it holds, as every other
// country's does.
func TestHomeCountryRowOpensACountedList(t *testing.T) {
	net := refuseNetwork(t)
	t.Setenv("HOME", t.TempDir())
	countries := openEntry(t, homeCountryBrowse(t, radio.New(radio.Options{Country: "US"})), "Countries")
	sl := countries.(library.SortableLevel)
	_, rows := library.Arrange(sl, loadEntries(t, context.Background(), countries), library.OpeningSort(sl))
	if len(rows) == 0 || rows[0].Title != "United States (1)" {
		var titles []string
		for _, e := range rows {
			titles = append(titles, e.Title)
		}
		t.Fatalf("Home Country First leads with %q, want the United States", titles)
	}
	cl, ok := rows[0].Open.(library.CountedLevel)
	if !ok {
		t.Fatalf("the home country opens %T, not a counted list", rows[0].Open)
	}
	entries, _, total, err := cl.LoadFirstPage(context.Background(), library.SortAZ)
	if err != nil || len(entries) != 1 || total != 1 {
		t.Errorf("home country's stations = %d rows, total %d, %v; want 1 of 1", len(entries), total, err)
	}
	if n := net.count(); n != 0 {
		t.Errorf("%d requests", n)
	}
}
