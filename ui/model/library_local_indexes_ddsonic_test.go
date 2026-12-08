package model

// ddsonic: Countries and Genres & Tags from the persistent directory's own
// indexes once it is imported, with the real radio provider. Nothing is
// asked online: the default transport records and refuses every request.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/bjarneo/cliamp/external/radio"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/provider"
)

// indexedPagedDirectory is pagedDirectory with a country and a tag index:
// Germany with n stations, Norway with 2, and tags "tag 000"…, one station
// each, besides "pop" with n. It records each category it is asked for.
type indexedPagedDirectory struct {
	*pagedDirectory
	tags       int
	categories []string
}

func (d *indexedPagedDirectory) Facets(_ context.Context, index provider.DirectoryIndex) ([]provider.DirectoryFacet, error) {
	switch index {
	case provider.DirectoryCountries:
		return []provider.DirectoryFacet{{Value: "DE", Stations: d.n}, {Value: "NO", Stations: 2}}, nil
	case provider.DirectoryTags:
		out := []provider.DirectoryFacet{{Value: "pop", Stations: d.n}}
		for i := range d.tags {
			out = append(out, provider.DirectoryFacet{Value: fmt.Sprintf("tag %03d", i), Stations: 1})
		}
		return out, nil
	}
	return nil, nil
}

func (d *indexedPagedDirectory) Stations(ctx context.Context, q library.DirectoryQuery) (library.DirectoryPage, error) {
	d.mu.Lock()
	d.categories = append(d.categories, q.Country+"|"+q.Tag)
	d.mu.Unlock()
	return d.pagedDirectory.Stations(ctx, q)
}

type offlineTransport struct {
	mu sync.Mutex
	n  int
}

func (o *offlineTransport) RoundTrip(*http.Request) (*http.Response, error) {
	o.mu.Lock()
	o.n++
	o.mu.Unlock()
	return nil, errors.New("offline test")
}

func openIndexedBrowse(t *testing.T, dir *indexedPagedDirectory) (Model, *offlineTransport) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("DDSONIC_CONFIG_DIR", t.TempDir())
	offline := &offlineTransport{}
	old := http.DefaultTransport
	http.DefaultTransport = offline
	t.Cleanup(func() { http.DefaultTransport = old })
	rp := radio.New(radio.Options{Country: radio.CountryDeclined})
	m := newLibraryModel(library.Root(library.Sources{Radio: rp, RadioDirectory: dir}))
	m = resized(t, m, 120, 40)
	for _, title := range []string{"Radio", "Browse Stations"} {
		m = libEnter(t, m, title)
	}
	return m, offline
}

// Countries lists the directory's countries under their regions, A–Z, and
// S cycles Z–A, Most Stations and Fewest Stations over them without
// reading anything again. A country's stations page as the cursor moves,
// say nothing of a limit, play directly, and S turns them Z–A without
// touching playback.
func TestLocalCountriesPageAndSort(t *testing.T) {
	dir := &indexedPagedDirectory{pagedDirectory: &pagedDirectory{n: 300, size: 100, imported: true}}
	m, offline := openIndexedBrowse(t, dir)
	m = libEnter(t, m, "Countries")
	wantInView(t, viewText(m), []string{"Europe", "Germany (300)", "Norway (2)"}, []string{"Limited to"})
	if h := headerOf(m); !strings.Contains(h, "A–Z") {
		t.Errorf("Countries header %q, want A–Z", h)
	}
	for _, want := range []string{"Z–A", "Most Stations", "Fewest Stations", "A–Z"} {
		m = shiftS(t, m)
		if h := headerOf(m); !strings.Contains(h, want) {
			t.Errorf("Countries header %q after S, want %s", h, want)
		}
	}
	m = libEnter(t, m, "Germany (300)")
	f := m.libTop()
	if len(f.entries) != 100 || f.entries[0].Title != "Station 000" {
		t.Fatalf("Germany opened on %d rows from %q, want its first page", len(f.entries), f.entries[0].Title)
	}
	wantInView(t, viewText(m), []string{"Station 000"}, []string{"Limited to"})
	for m.libTop().cursor < 150 {
		m = libPress(t, m, "down")
	}
	rows := m.libTop().entries
	if len(rows) < 200 {
		t.Fatalf("after moving down Germany holds %d rows, want its next pages", len(rows))
	}
	for i, e := range rows {
		if want := fmt.Sprintf("Station %03d", i); e.Title != want {
			t.Fatalf("Germany row %d = %q, want %q: pages appended in order, once each", i, e.Title, want)
		}
	}
	m = libPress(t, m, "enter")
	e := m.player.(*playbackFakeEngine)
	if len(e.playCalls) != 1 || e.playCalls[0] != "https://150.example/live" || m.playlist.Len() != 1 {
		t.Fatalf("Enter played %q with %d queued, want Station 150 alone", e.playCalls, m.playlist.Len())
	}
	plays, stops := slices.Clone(e.playCalls), e.stopCalls
	m = shiftS(t, m)
	if f := m.libTop(); f.entries[0].Title != "Station 299" || f.cursor != 0 {
		t.Errorf("S: first %q, cursor %d; want Z–A from the top", f.entries[0].Title, f.cursor)
	}
	if !slices.Equal(e.playCalls, plays) || e.stopCalls != stops || !e.playing {
		t.Errorf("S changed playback: plays %q, %d stops", e.playCalls, e.stopCalls)
	}
	for _, c := range dir.categories {
		if c != "DE|" {
			t.Errorf("Germany read category %q", c)
		}
	}
	if offline.n != 0 {
		t.Errorf("%d online requests", offline.n)
	}
}

// Genres & Tags lists every tag, Most Stations first, with no cap.
func TestLocalTagsListEveryTag(t *testing.T) {
	dir := &indexedPagedDirectory{pagedDirectory: &pagedDirectory{n: 300, size: 100, imported: true}, tags: 1200}
	m, offline := openIndexedBrowse(t, dir)
	m = libEnter(t, m, "Genres & Tags")
	f := m.libTop()
	if len(f.entries) != 1201 || f.entries[f.order[0]].Title != "pop (300)" {
		t.Fatalf("Genres & Tags: %d rows, want 1201 opening with pop (300)", len(f.entries))
	}
	if h := headerOf(m); !strings.Contains(h, "Most Stations") {
		t.Errorf("header %q, want Most Stations", h)
	}
	m = libEnter(t, m, "pop (300)")
	if got := m.libTop().entries; len(got) != 100 || dir.categories[0] != "|pop" {
		t.Errorf("pop opened on %d rows reading %q", len(got), dir.categories)
	}
	if offline.n != 0 {
		t.Errorf("%d online requests", offline.n)
	}
}
