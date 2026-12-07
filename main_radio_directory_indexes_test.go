package main

// ddsonic: Countries and Genres & Tags from the persistent directory's own
// indexes once it is imported, driven through the library with the real
// radio provider and store. Nothing leaves the process: the default
// transport records and refuses every request.

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/external/radio"
	radiodir "github.com/bjarneo/cliamp/external/radio/directory"
	"github.com/bjarneo/cliamp/internal/appdir"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/provider"
)

// refusingTransport records and refuses every request.
type refusingTransport struct {
	mu   sync.Mutex
	urls []string
}

func (r *refusingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	r.mu.Lock()
	r.urls = append(r.urls, req.URL.String())
	r.mu.Unlock()
	return nil, errors.New("offline test")
}

func (r *refusingTransport) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.urls)
}

func refuseNetwork(t *testing.T) *refusingTransport {
	t.Helper()
	rt := &refusingTransport{}
	old := http.DefaultTransport
	http.DefaultTransport = rt
	t.Cleanup(func() { http.DefaultTransport = old })
	return rt
}

// indexedExport is 250 German stations tagged pop, three Norwegian ones,
// two without a country, and 603 more tags ("tag 000"…"tag 599", and
// "tag 50"…"tag 52"), so the directory has 605 tags.
func indexedExport(t *testing.T) *bytes.Reader {
	t.Helper()
	var rows []map[string]any
	add := func(name, country, tags string) {
		rows = append(rows, map[string]any{
			"stationuuid": fmt.Sprintf("00000000-0000-4000-8000-%012x", len(rows)+1), "name": name,
			"url_stream": fmt.Sprintf("https://%d.example/live", len(rows)+1), "url_homepage": "", "url_favicon": "",
			"tags": tags, "iso_3166_1": country, "iso_3166_2": nil, "iso_639": nil, "geo_lat": nil, "geo_long": nil,
		})
	}
	for i := range 250 {
		add(fmt.Sprintf("Welle %03d", i), "DE", fmt.Sprintf("pop,tag %03d,tag %03d", i, i+250))
	}
	for i := range 3 {
		add(fmt.Sprintf("Fjord %d", i), "NO", "jazz,tag 5"+fmt.Sprint(i))
	}
	add("Nowhere 1", "", "")
	add("Nowhere 2", "", "tag 599")
	for i := 500; i < 599; i++ {
		rows[i%250]["tags"] = rows[i%250]["tags"].(string) + fmt.Sprintf(",tag %03d", i)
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

// pageAllRows reads every page of l in order s, failing on a repeated row.
func pageAllRows(t *testing.T, l library.Level, s library.Sort) []string {
	t.Helper()
	pl, ok := l.(library.PagedLevel)
	if !ok {
		t.Fatalf("%s is %T, not paged", l.Title(), l)
	}
	var got []string
	seen := map[string]bool{}
	after := ""
	for {
		rows, next, err := pl.LoadPage(context.Background(), s, after)
		if err != nil {
			t.Fatalf("%s page after %q: %v", l.Title(), after, err)
		}
		if len(rows) > radioDirectoryPage {
			t.Fatalf("%s page of %d rows", l.Title(), len(rows))
		}
		for _, e := range rows {
			if seen[e.ID] {
				t.Fatalf("%s lists %s twice", l.Title(), e.ID)
			}
			seen[e.ID] = true
			got = append(got, e.Title)
		}
		if next == "" {
			return got
		}
		after = next
	}
}

func TestRadioDirectoryLocalIndexes(t *testing.T) {
	net := refuseNetwork(t)
	t.Setenv("HOME", t.TempDir())
	ctx := context.Background()
	store, err := radiodir.Open(ctx, filepath.Join(t.TempDir(), "radio-directory.db"), radiodir.Options{MinStations: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	rp := radio.New(radio.Options{Country: radio.CountryDeclined})
	browse := openEntry(t, openEntry(t, library.Root(library.Sources{Radio: rp, RadioDirectory: radioDirectory{store}}), "Radio"), "Browse Stations")

	// Before the first import the indexes are online: the request is made
	// (and here refused).
	if _, err := openEntry(t, browse, "Countries").Load(ctx); err == nil || net.count() == 0 {
		t.Fatalf("Countries before an import: %v after %d requests, want the online request", err, net.count())
	}
	if _, err := store.Replace(ctx, indexedExport(t), radiodir.Source{}); err != nil {
		t.Fatal(err)
	}
	before := net.count()

	countries := openEntry(t, browse, "Countries")
	rows := loadEntries(t, ctx, countries)
	type row struct {
		title, section string
		stations       int
	}
	var got []row
	for _, e := range rows {
		got = append(got, row{e.Title, e.Section, e.Rank.N})
	}
	if want := []row{{"Germany (250)", "Europe", 250}, {"Norway (3)", "Europe", 3}}; !slices.Equal(got, want) {
		t.Errorf("Countries = %+v, want %+v", got, want)
	}
	germany := openEntry(t, countries, "Germany (250)")
	if _, ok := germany.(library.NotedLevel); ok {
		t.Error("Germany's stations carry a limit note")
	}
	az := pageAllRows(t, germany, library.SortAZ)
	za := pageAllRows(t, germany, library.SortZA)
	slices.Reverse(za)
	if len(az) != 250 || az[0] != "Welle 000 · Germany" || !slices.Equal(az, za) {
		t.Errorf("Germany A–Z %d stations from %q; Z–A %d", len(az), az[0], len(za))
	}

	tags := openEntry(t, browse, "Genres & Tags")
	tagRows := loadEntries(t, ctx, tags)
	if len(tagRows) != 605 {
		t.Fatalf("Genres & Tags has %d tags, want 605", len(tagRows))
	}
	if tagRows[0].Title != "pop (250)" || tagRows[0].Rank.N != 250 {
		t.Errorf("Genres & Tags opens with %q (%d), want pop (250)", tagRows[0].Title, tagRows[0].Rank.N)
	}
	sl := tags.(library.SortableLevel)
	for _, s := range sl.Sorts() {
		if _, arranged := library.Arrange(sl, tagRows, s); len(arranged) != len(tagRows) {
			t.Errorf("Genres & Tags %s lists %d of %d", library.SortName(sl, s), len(arranged), len(tagRows))
		}
	}
	_, fewest := library.Arrange(sl, tagRows, library.SortLeast)
	if fewest[0].Rank.N != 1 {
		t.Errorf("Fewest Stations opens with %q", fewest[0].Title)
	}
	if pop := pageAllRows(t, openEntry(t, tags, "pop (250)"), library.SortZA); len(pop) != 250 || pop[0] != "Welle 249 · Germany" {
		t.Errorf("pop Z–A: %d stations from %q", len(pop), pop[0])
	}
	if n := net.count() - before; n != 0 {
		t.Errorf("%d requests once the directory was imported", n)
	}
}

// On the retained export, Countries and Genres & Tags list every country
// and tag the directory holds, their counts adding up to the directory,
// and the largest country and tag page through all of their stations,
// each once, in both orders. Nothing is asked online.
func TestRadioDirectoryRetainedLocalIndexes(t *testing.T) {
	path := os.Getenv("DDSONIC_RADIO_EXPORT")
	if path == "" {
		t.Skip("DDSONIC_RADIO_EXPORT is not set")
	}
	net := refuseNetwork(t)
	t.Setenv("HOME", t.TempDir())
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
	dir := radioDirectory{store}
	facets, err := dir.Facets(ctx, provider.DirectoryCountries)
	if err != nil {
		t.Fatal(err)
	}
	total, unclassified := 0, 0
	for _, fc := range facets {
		total += fc.Stations
		if fc.Value == radiodir.Unclassified {
			unclassified = fc.Stations
		}
	}
	if total != 70_289 {
		t.Errorf("countries count %d stations, want 70,289", total)
	}

	browse := openEntry(t, openEntry(t, library.Root(library.Sources{Radio: radio.New(radio.Options{Country: radio.CountryDeclined}), RadioDirectory: dir}), "Radio"), "Browse Stations")
	for _, index := range []string{"Countries", "Genres & Tags"} {
		start := time.Now()
		l := openEntry(t, browse, index)
		rows := loadEntries(t, ctx, l)
		sum, largest := 0, rows[0]
		for _, e := range rows {
			sum += e.Rank.N
			if e.Rank.N > largest.Rank.N {
				largest = e
			}
		}
		t.Logf("%s: %d rows, %d station listings, in %v; largest %q", index, len(rows), sum, time.Since(start), largest.Title)
		if index == "Countries" && (len(rows) != len(facets)-min(unclassified, 1) || sum != total-unclassified) {
			t.Errorf("Countries: %d rows of %d stations, want %d countries of %d", len(rows), sum, len(facets)-1, total-unclassified)
		}
		if index == "Genres & Tags" && len(rows) <= 500 {
			t.Errorf("Genres & Tags: %d rows, want every tag (more than 500)", len(rows))
		}
		sl := l.(library.SortableLevel)
		for _, s := range sl.Sorts() {
			if _, arranged := library.Arrange(sl, rows, s); len(arranged) != len(rows) {
				t.Errorf("%s %s lists %d of %d", index, library.SortName(sl, s), len(arranged), len(rows))
			}
		}
		for _, s := range []library.Sort{library.SortAZ, library.SortZA} {
			start := time.Now()
			got := pageAllRows(t, largest.Open, s)
			if len(got) != largest.Rank.N {
				t.Errorf("%s %v: %d stations, want %d", largest.Title, s, len(got), largest.Rank.N)
			}
			t.Logf("%s %v: %d stations paged in %v", largest.Title, s, len(got), time.Since(start))
		}
	}
	if n := net.count(); n != 0 {
		t.Errorf("%d requests", n)
	}
}
