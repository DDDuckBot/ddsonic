package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/external/radio"
	radiodir "github.com/bjarneo/cliamp/external/radio/directory"
	"github.com/bjarneo/cliamp/internal/appdir"
	"github.com/bjarneo/cliamp/library"
)

// directoryExport is a gzip Radio Browser export of the named stations.
func directoryExport(t *testing.T, names ...string) *bytes.Reader {
	t.Helper()
	var rows []map[string]any
	for i, name := range names {
		rows = append(rows, map[string]any{
			"stationuuid": fmt.Sprintf("00000000-0000-4000-8000-%012x", i+1), "name": name,
			"url_stream": fmt.Sprintf("https://%d.example/live", i+1), "url_homepage": "", "url_favicon": "",
			"tags": "jazz", "iso_3166_1": "SE", "iso_3166_2": nil, "iso_639": nil, "geo_lat": nil, "geo_long": nil,
		})
	}
	raw, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	w.Write(raw)
	w.Close()
	return bytes.NewReader(b.Bytes())
}

func pageTitles(p library.DirectoryPage) []string {
	var out []string
	for _, st := range p.Stations {
		out = append(out, st.Track.Title)
	}
	return out
}

// All Stations reads the persistent directory: nothing until an import,
// then bounded pages A–Z or Z–A, each station a playable track under its
// UUID; a page token from a replaced directory has expired.
func TestRadioDirectoryAdapter(t *testing.T) {
	ctx := context.Background()
	store, err := radiodir.Open(ctx, filepath.Join(t.TempDir(), "radio-directory.db"), radiodir.Options{MinStations: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	var dir library.StationDirectory = radioDirectory{store}

	if ok, err := dir.Imported(ctx); ok || err != nil {
		t.Fatalf("Imported() before an import = %v, %v", ok, err)
	}
	names := make([]string, radioDirectoryPage+5)
	for i := range names {
		names[i] = fmt.Sprintf("Station %03d", i)
	}
	if _, err := store.Replace(ctx, directoryExport(t, names...), radiodir.Source{}); err != nil {
		t.Fatal(err)
	}
	if ok, err := dir.Imported(ctx); !ok || err != nil {
		t.Fatalf("Imported() after an import = %v, %v", ok, err)
	}

	first, err := dir.Stations(ctx, library.DirectoryQuery{})
	if err != nil || len(first.Stations) != radioDirectoryPage || first.Next == "" {
		t.Fatalf("first page = %d stations, next %q, %v", len(first.Stations), first.Next, err)
	}
	st := first.Stations[0]
	if st.ID != "00000000-0000-4000-8000-000000000001" || st.Track.Title != "Station 000 · Sweden" ||
		st.Track.Path != "https://1.example/live" || st.Track.Meta("radio.uuid") != st.ID {
		t.Errorf("first station = %+v", st)
	}
	rest, err := dir.Stations(ctx, library.DirectoryQuery{After: first.Next})
	if err != nil || len(rest.Stations) != 5 || rest.Next != "" || rest.Stations[0].Track.Title != "Station 100 · Sweden" {
		t.Fatalf("last page = %q, next %q, %v", pageTitles(rest), rest.Next, err)
	}
	za, err := dir.Stations(ctx, library.DirectoryQuery{Order: library.DirectoryByNameDesc})
	if err != nil || !slices.Equal(pageTitles(za)[:2], []string{"Station 104 · Sweden", "Station 103 · Sweden"}) {
		t.Fatalf("Z–A = %q, %v", pageTitles(za)[:2], err)
	}

	if _, err := store.Replace(ctx, directoryExport(t, names...), radiodir.Source{}); err != nil {
		t.Fatal(err)
	}
	if _, err := dir.Stations(ctx, library.DirectoryQuery{After: first.Next}); !errors.Is(err, library.ErrPageExpired) {
		t.Errorf("token from a replaced directory: error = %v, want library.ErrPageExpired", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := dir.Stations(cancelled, library.DirectoryQuery{}); err == nil {
		t.Error("a cancelled read succeeded")
	}
}

// The search's radio directory row reads the persistent directory: every
// word a prefix of a word of the name (or tags), best match first or by
// name, a bounded page at a time with each match once; a text with no
// words matches nothing rather than the whole directory.
func TestRadioDirectoryAdapterSearch(t *testing.T) {
	ctx := context.Background()
	store, err := radiodir.Open(ctx, filepath.Join(t.TempDir(), "radio-directory.db"), radiodir.Options{MinStations: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	var dir library.StationDirectory = radioDirectory{store}
	names := []string{"Rock FM", "Marsala Hits", "Mars", "Old Mars Radio", "Planets Mars Mars"}
	for i := range radioDirectoryPage {
		names = append(names, fmt.Sprintf("Mars Station %03d", i))
	}
	if _, err := store.Replace(ctx, directoryExport(t, names...), radiodir.Source{}); err != nil {
		t.Fatal(err)
	}
	all := func(q library.DirectoryQuery) []string {
		t.Helper()
		var out []string
		for pages := 0; ; pages++ {
			p, err := dir.Stations(ctx, q)
			if err != nil || len(p.Stations) > radioDirectoryPage || pages > 10 {
				t.Fatalf("%+v: %d stations, %v", q, len(p.Stations), err)
			}
			out = append(out, pageTitles(p)...)
			if q.After = p.Next; q.After == "" {
				return out
			}
		}
	}

	best := all(library.DirectoryQuery{Text: "mars", Order: library.DirectoryByRelevance})
	if len(best) != len(names)-1 || slices.Contains(best, "Rock FM · Sweden") {
		t.Errorf("best match for mars = %d stations, want every station but Rock FM", len(best))
	}
	if seen := slices.Compact(slices.Sorted(slices.Values(best))); len(seen) != len(best) {
		t.Errorf("best match lists %d stations %d times", len(seen), len(best))
	}
	if best[0] != "Planets Mars Mars · Sweden" {
		t.Errorf("best match first = %q, want the name with the word twice", best[0])
	}
	az := all(library.DirectoryQuery{Text: "MARS stat"})
	if len(az) != radioDirectoryPage || az[0] != "Mars Station 000 · Sweden" {
		t.Errorf("A–Z for every word = %d stations from %q", len(az), az[0])
	}
	za, err := dir.Stations(ctx, library.DirectoryQuery{Text: "mars", Order: library.DirectoryByNameDesc})
	if err != nil || !slices.Equal(pageTitles(za)[:2], []string{"Planets Mars Mars · Sweden", "Old Mars Radio · Sweden"}) {
		t.Errorf("Z–A for mars = %q, %v", pageTitles(za)[:2], err)
	}
	if p, err := dir.Stations(ctx, library.DirectoryQuery{Text: "“…”", Order: library.DirectoryByRelevance}); err != nil || len(p.Stations) != 0 {
		t.Errorf("a text without words = %q, %v, want no stations", pageTitles(p), err)
	}
}

// TestRadioDirectoryRetainedExport reads All Stations from the retained
// production export (Ducklab Report 9d956375fc7c) when DDSONIC_RADIO_EXPORT
// names it: the first page, A–Z and Z–A, and every page to the end. It is
// not in the repository; the test skips without it.
func TestRadioDirectoryRetainedExport(t *testing.T) {
	path := os.Getenv("DDSONIC_RADIO_EXPORT")
	if path == "" {
		t.Skip("DDSONIC_RADIO_EXPORT is not set")
	}
	ctx := context.Background()
	store, err := radiodir.Open(ctx, filepath.Join(t.TempDir(), appdir.RadioDirectoryFile), radiodir.Options{})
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

	all := allStationsOf(t, radioDirectory{store})
	pl := all.(library.PagedLevel)
	for _, s := range []library.Sort{library.SortAZ, library.SortZA} {
		start := time.Now()
		rows, next, err := pl.LoadPage(ctx, s, "")
		if err != nil || len(rows) != radioDirectoryPage || next == "" {
			t.Fatalf("first page = %d rows, %v", len(rows), err)
		}
		t.Logf("order %d: first page in %v, from %q", s, time.Since(start), rows[0].Title)
		start = time.Now()
		seen, ids := len(rows), map[string]bool{}
		for next != "" {
			if rows, next, err = pl.LoadPage(ctx, s, next); err != nil {
				t.Fatal(err)
			}
			for _, e := range rows {
				if ids[e.ID] {
					t.Fatalf("%s listed twice", e.ID)
				}
				ids[e.ID] = true
			}
			seen += len(rows)
		}
		if seen != 70_289 {
			t.Errorf("order %d listed %d stations, want 70,289", s, seen)
		}
		t.Logf("order %d: every page in %v", s, time.Since(start))
	}

	// The search's directory row: the first two pages of common and rare
	// words, in each order, and the matches each lists.
	dir := radioDirectory{store}
	orders := map[library.DirectoryOrder]string{library.DirectoryByRelevance: "best match",
		library.DirectoryByName: "A–Z", library.DirectoryByNameDesc: "Z–A"}
	for _, text := range []string{"radio", "fm", "jazz", "classical", "bbc radio", "mozart"} {
		for _, o := range []library.DirectoryOrder{library.DirectoryByRelevance, library.DirectoryByName, library.DirectoryByNameDesc} {
			q := library.DirectoryQuery{Text: text, Order: o}
			start := time.Now()
			first, err := dir.Stations(ctx, q)
			if err != nil {
				t.Fatal(err)
			}
			firstTook, nextTook := time.Since(start), time.Duration(0)
			if q.After = first.Next; q.After != "" {
				start = time.Now()
				if _, err := dir.Stations(ctx, q); err != nil {
					t.Fatal(err)
				}
				nextTook = time.Since(start)
			}
			top := ""
			if len(first.Stations) > 0 {
				top = first.Stations[0].Track.Title
			}
			t.Logf("search %q %s: first page %d in %v, next in %v, from %q", text, orders[o], len(first.Stations), firstTook, nextTook, top)
		}
	}
}

// allStationsOf opens Radio → Browse Stations → All Stations on dir.
func allStationsOf(t *testing.T, dir library.StationDirectory) library.Level {
	t.Helper()
	open := func(l library.Level, title string) library.Level {
		entries, err := l.Load(context.Background())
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
	l := library.Root(library.Sources{Radio: radio.NewChannels(), RadioDirectory: dir})
	for _, title := range []string{"Radio", "Browse Stations", "All Stations"} {
		l = open(l, title)
	}
	return l
}
