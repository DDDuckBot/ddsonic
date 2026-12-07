package main

// ddsonic (#297): the radio directory's synchronization and All Stations
// share one store, opened and closed by the catalog runtime. These tests
// drive the runtime with a real store and an in-memory export transport;
// nothing leaves the process.

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/config"
	"github.com/bjarneo/cliamp/external/radio"
	"github.com/bjarneo/cliamp/external/radio/directory"
	"github.com/bjarneo/cliamp/internal/appdir"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/ui/model"
)

// fakeExport is an in-memory Radio Browser export server, as a transport:
// 200 with the export and its ETag, 304 without a body when the request
// carries that ETag. When block is set, each request waits for its
// context instead. It records every request.
type fakeExport struct {
	t     *testing.T
	body  []byte
	block bool

	mu       sync.Mutex
	requests []*http.Request
	arrived  chan struct{}
}

const fakeExportETag = `"export-1"`

func (f *fakeExport) RoundTrip(r *http.Request) (*http.Response, error) {
	f.mu.Lock()
	f.requests = append(f.requests, r)
	block := f.block
	f.mu.Unlock()
	if f.arrived != nil {
		f.arrived <- struct{}{}
	}
	if r.URL.String() != directory.ExportURL {
		f.t.Errorf("requested %s, want only the export", r.URL)
	}
	if block {
		<-r.Context().Done()
		return nil, r.Context().Err()
	}
	resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Request: r, Body: http.NoBody}
	if r.Header.Get("If-None-Match") == fakeExportETag {
		resp.StatusCode = http.StatusNotModified // bodyless
		return resp, nil
	}
	resp.Header.Set("ETag", fakeExportETag)
	resp.Header.Set("Content-Type", "application/gzip")
	resp.Body = io.NopCloser(directoryExport(f.t, "Bravo FM", "alpha radio", "Charlie Jazz"))
	return resp, nil
}

func (f *fakeExport) sent() []*http.Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]*http.Request(nil), f.requests...)
}

// useFakeExport points the runtime's directory at f, accepting a small
// export, and gives it a private data folder.
func useFakeExport(t *testing.T, f *fakeExport) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_MUSIC_DIR", filepath.Join(home, "none"))
	t.Setenv("CLIAMP_CONFIG_DIR", filepath.Join(home, "config"))
	oldFetcher, oldOpts := radioDirectoryFetcher, radioDirectoryOptions
	radioDirectoryFetcher = &directory.Fetcher{Client: &http.Client{Transport: f}}
	radioDirectoryOptions = directory.Options{MinStations: 1}
	t.Cleanup(func() { radioDirectoryFetcher, radioDirectoryOptions = oldFetcher, oldOpts })
}

// browseStations opens Radio → Browse Stations from the library root and
// returns its rows.
func browseStationsOf(t *testing.T, src library.Sources) []library.Entry {
	t.Helper()
	ctx := context.Background()
	radioLevel := openEntry(t, library.Root(src), "Radio")
	return loadEntries(t, ctx, openEntry(t, radioLevel, "Browse Stations"))
}

func openEntry(t *testing.T, l library.Level, title string) library.Level {
	t.Helper()
	for _, e := range loadEntries(t, context.Background(), l) {
		if e.Title == title && e.Open != nil {
			return e.Open
		}
	}
	t.Fatalf("%s has no %q", l.Title(), title)
	return nil
}

func loadEntries(t *testing.T, ctx context.Context, l library.Level) []library.Entry {
	t.Helper()
	es, err := l.Load(ctx)
	if err != nil {
		t.Fatalf("load %s: %v", l.Title(), err)
	}
	return es
}

func titlesOf(es []library.Entry) []string {
	var out []string
	for _, e := range es {
		out = append(out, e.Title)
	}
	return out
}

// awaitDirectory returns the directory's next sync message.
func awaitDirectory(t *testing.T, sent <-chan tea.Msg) model.CatalogSyncMsg {
	t.Helper()
	for {
		select {
		case m := <-sent:
			if msg, ok := m.(model.CatalogSyncMsg); ok && msg.Provider == radioDirectoryProvider {
				return msg
			}
		case <-time.After(10 * time.Second):
			t.Fatal("no directory sync message")
		}
	}
}

// A manual r with automatic refresh off imports the export into the one
// store the runtime opened, and All Stations appears in Browse Stations,
// read from that same store; before it, Browse Stations is the online
// lists. A second r is one conditional request answered 304 without a
// body, which keeps the generation. Closing the runtime closes the store
// and stops the synchronizer: r then requests nothing.
func TestRadioDirectoryManualImportThroughAllStations(t *testing.T) {
	export := &fakeExport{t: t}
	useFakeExport(t, export)
	rp := radio.New(radio.Options{Country: radio.CountryDeclined})
	rt := openCatalog(nil, rp, config.Config{}) // automatic refresh off
	closed := false
	t.Cleanup(func() {
		if !closed {
			rt.close()
		}
	})
	sent := make(chan tea.Msg, 16)
	rt.send = func(m tea.Msg) { sent <- m }
	rt.startRuns()

	dir := rt.radioDirectory()
	if dir == nil {
		t.Fatal("no radio directory to browse")
	}
	if d, ok := dir.(radioDirectory); !ok || d.store != rt.dirStore {
		t.Fatalf("All Stations reads %#v, want the runtime's store %p", dir, rt.dirStore)
	}
	src := library.Sources{Radio: rp, RadioDirectory: dir}

	before := browseStationsOf(t, src)
	if len(before) == 0 || before[0].Title == "All Stations" {
		t.Fatalf("Browse Stations before an import = %q, want the online lists alone", titlesOf(before))
	}
	if n := len(export.sent()); n != 0 {
		t.Fatalf("%d requests with automatic refresh off and no r", n)
	}

	rt.refresh(catalog.Radio)
	if m := awaitDirectory(t, sent); m.Phase != model.CatalogSyncStarted {
		t.Fatalf("first message %+v, want Started", m)
	}
	if m := awaitDirectory(t, sent); m.Phase != model.CatalogSyncFinished || m.Err != nil {
		t.Fatalf("import finished %+v", m)
	}
	st, err := rt.dirStore.Status(context.Background())
	if err != nil || st.Generation != 1 || st.Stations != 3 {
		t.Fatalf("after r: %+v, %v; want generation 1 with 3 stations", st, err)
	}

	after := browseStationsOf(t, src)
	if len(after) != len(before)+1 || after[0].Title != "All Stations" {
		t.Fatalf("Browse Stations after the import = %q, want All Stations first, then %q", titlesOf(after), titlesOf(before))
	}
	all, ok := after[0].Open.(library.PagedLevel)
	if !ok {
		t.Fatalf("All Stations is %T, not paged", after[0].Open)
	}
	rows, next, err := all.LoadPage(context.Background(), library.SortAZ, "")
	if err != nil || next != "" {
		t.Fatalf("All Stations page: next %q, %v", next, err)
	}
	if got := titlesOf(rows); len(got) != 3 || got[0] != "alpha radio · Sweden" || got[1] != "Bravo FM · Sweden" || got[2] != "Charlie Jazz · Sweden" {
		t.Errorf("All Stations = %q", got)
	}

	rt.refresh(catalog.Radio)
	awaitDirectory(t, sent) // Started
	if m := awaitDirectory(t, sent); m.Phase != model.CatalogSyncFinished || m.Err != nil {
		t.Fatalf("unchanged check finished %+v", m)
	}
	reqs := export.sent()
	if len(reqs) != 2 || reqs[1].Header.Get("If-None-Match") != fakeExportETag {
		t.Fatalf("%d requests, second If-None-Match %q; want one conditional request", len(reqs), reqs[len(reqs)-1].Header.Get("If-None-Match"))
	}
	if st2, err := rt.dirStore.Status(context.Background()); err != nil || st2.Generation != 1 || st2.CheckedAt.Before(st.CheckedAt) {
		t.Errorf("after 304: %+v, %v; want generation 1, checked again", st2, err)
	}

	rt.close()
	closed = true
	if _, err := dir.Imported(context.Background()); err == nil {
		t.Error("the store All Stations reads is still open after close")
	}
	rt.refresh(catalog.Radio)
	time.Sleep(50 * time.Millisecond)
	if n := len(export.sent()); n != 2 {
		t.Errorf("r after close made %d requests in all, want 2", n)
	}
}

// Quitting during an import cancels its request within the stop bound,
// records no failure and closes the store.
func TestRadioDirectoryCloseCancelsARefresh(t *testing.T) {
	export := &fakeExport{t: t, block: true, arrived: make(chan struct{}, 1)}
	useFakeExport(t, export)
	rt := openCatalog(nil, radio.New(radio.Options{Country: radio.CountryDeclined}), config.Config{})
	sent := make(chan tea.Msg, 16)
	rt.send = func(m tea.Msg) { sent <- m }
	rt.startRuns()
	store := rt.dirStore

	rt.refresh("")
	select {
	case <-export.arrived:
	case <-time.After(10 * time.Second):
		t.Fatal("r made no request")
	}
	began := time.Now()
	rt.close()
	if d := time.Since(began); d > catalogStopTimeout {
		t.Errorf("close took %v", d)
	}
	for len(sent) > 0 {
		if m, ok := (<-sent).(model.CatalogSyncMsg); ok && m.Provider == radioDirectoryProvider && m.Phase == model.CatalogSyncFinished {
			t.Errorf("a cancelled refresh reported %+v", m)
		}
	}
	if _, err := store.Status(context.Background()); err == nil {
		t.Error("the store is still open after close")
	}

	// The failure was not recorded: a new runtime finds nothing to retry.
	export.mu.Lock()
	export.block = false
	export.mu.Unlock()
	rt2 := openCatalog(nil, radio.New(radio.Options{Country: radio.CountryDeclined}), config.Config{})
	defer rt2.close()
	st, err := rt2.dirStore.Status(context.Background())
	if err != nil || st.Failure != "" || st.Failures != 0 {
		t.Errorf("after a cancelled refresh: %+v, %v; want no failure", st, err)
	}
}

// A directory that cannot open leaves Radio browsing online: no store,
// no synchronizer, no All Stations, and r requests nothing.
func TestRadioDirectoryUnavailableBrowsesOnline(t *testing.T) {
	export := &fakeExport{t: t}
	useFakeExport(t, export)
	path, err := appdir.RadioDirectoryDBPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(path, 0o755); err != nil { // a folder where the database belongs
		t.Fatal(err)
	}
	rp := radio.New(radio.Options{Country: radio.CountryDeclined})
	rt := openCatalog(nil, rp, config.Config{})
	defer rt.close()
	if rt.dir != nil || rt.dirStore != nil || rt.radioDirectory() != nil {
		t.Fatal("an unopenable directory was kept")
	}
	rows := browseStationsOf(t, library.Sources{Radio: rp, RadioDirectory: rt.radioDirectory()})
	if len(rows) == 0 || rows[0].Title == "All Stations" {
		t.Errorf("Browse Stations = %q, want the online lists", titlesOf(rows))
	}
	rt.refresh(catalog.Radio)
	if n := len(export.sent()); n != 0 {
		t.Errorf("r made %d requests without a directory", n)
	}
}

// awaitRadioRows waits for the radio catalog's quiet sync of favorites and
// radios.toml to change the rows search reads.
func awaitRadioRows(t *testing.T, sent <-chan tea.Msg) {
	t.Helper()
	for {
		select {
		case m := <-sent:
			if msg, ok := m.(model.CatalogChangedMsg); ok && msg.Provider == catalog.Radio {
				return
			}
		case <-time.After(10 * time.Second):
			t.Fatal("the radio catalog did not sync")
		}
	}
}

// radioTabOf is the Radio tab of search for query, from the library root
// main builds (librarySources with the runtime's directory).
func radioTabOf(t *testing.T, src library.Sources, query string) []library.Entry {
	t.Helper()
	search, ok := openEntry(t, library.Root(src), "Search").(library.SearchLevel)
	if !ok {
		t.Fatal("Search is not a search level")
	}
	var tab []library.Entry
	for _, e := range loadEntries(t, context.Background(), search.WithQuery(query)) {
		if e.Source == catalog.Radio {
			tab = append(tab, e)
		}
	}
	return tab
}

// searchRow is what a search row shows, without what it opens.
type searchRow struct{ section, title, detail string }

func searchRowsOf(es []library.Entry) []searchRow {
	out := make([]searchRow, len(es))
	for i, e := range es {
		out[i] = searchRow{e.Section, e.Title, e.Detail}
	}
	return out
}

// After a manual r imports the export through the runtime's one store,
// search's explicit "Search the radio directory" row reads that store,
// best match first, a page at a time; before it, the row is the online
// search (not opened here: nothing leaves the process). Search's synced
// radio rows, a favorite and a radios.toml station, stay as they were.
func TestRadioDirectoryManualImportThroughSearch(t *testing.T) {
	export := &fakeExport{t: t}
	useFakeExport(t, export)
	cfgDir := os.Getenv("CLIAMP_CONFIG_DIR")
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
	if d, ok := src.RadioDirectory.(radioDirectory); !ok || d.store != rt.dirStore {
		t.Fatalf("search reads %#v, want the runtime's store %p", src.RadioDirectory, rt.dirStore)
	}

	before := radioTabOf(t, src, "jazz")
	joined := fmt.Sprint(titlesOf(before))
	if !strings.Contains(joined, "Jazz Custom") || !strings.Contains(joined, "Jazz Favorite") {
		t.Fatalf("Radio tab before an import = %q, want the favorite and the radios.toml station", titlesOf(before))
	}
	row := before[len(before)-1]
	if row.Title != "Search the radio directory for “jazz”" {
		t.Fatalf("last Radio row %q, want the directory search", row.Title)
	}
	if _, ok := row.Open.(library.PagedLevel); ok {
		t.Fatal("before an import the directory row opens the persistent directory")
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

	after := radioTabOf(t, src, "jazz")
	if got, want := searchRowsOf(after), searchRowsOf(before); !slices.Equal(got, want) {
		t.Fatalf("Radio tab after the import =\n%v\nwant as before\n%v", got, want)
	}
	local, ok := after[len(after)-1].Open.(library.PagedLevel)
	if !ok {
		t.Fatalf("after an import the directory row opens %T, not the persistent directory", after[len(after)-1].Open)
	}
	rows, next, err := local.LoadPage(context.Background(), library.SortNatural, "")
	if err != nil || next != "" {
		t.Fatalf("directory search page: next %q, %v", next, err)
	}
	if got := titlesOf(rows); len(got) != 3 || got[0] != "Charlie Jazz · Sweden" {
		t.Errorf("directory search for jazz = %q, want Charlie Jazz first of all 3 tagged jazz", got)
	}
	if n := len(export.sent()); n != 1 {
		t.Errorf("%d export requests, want the one import", n)
	}
}
