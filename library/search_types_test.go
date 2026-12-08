package library

import (
	"slices"
	"testing"

	"github.com/bjarneo/cliamp/catalog"
)

// Each source offers the result types it can really return, in the order
// its sections show: Local has no playlists, Radio only stations, and
// Sounds, whose sections are its lists, none to choose among. Every
// section a real search shows is one of its source's types.
func TestSearchTypesAreTheSourcesOwn(t *testing.T) {
	_, _, search := newSearchFixture(t)
	st, ok := search.(SearchTyper)
	if !ok {
		t.Fatalf("search %T offers no result types", search)
	}
	want := map[string][]string{
		catalog.Local:   {"Artists", "Albums", "Tracks"},
		catalog.Spotify: {"Artists", "Albums", "Tracks", "Playlists"},
		catalog.Radio:   {"Stations"},
		SoundsSource:    nil,
		"nowhere":       nil,
	}
	for source, types := range want {
		if got := st.SearchTypes(source); !slices.Equal(got, types) {
			t.Errorf("SearchTypes(%q) = %v, want %v", source, got, types)
		}
	}
	for _, e := range searchFor(t, search, "o") {
		if e.Section == "" || SearchBeyond(e) {
			continue
		}
		if !slices.Contains(st.SearchTypes(e.Source), e.Section) {
			t.Errorf("%s row %q is under %q, not one of its source's types %v", e.Source, e.Title, e.Section, st.SearchTypes(e.Source))
		}
	}
}

// A source searched live alone, with nothing in the catalog, offers no
// types: its tab holds only the row that searches it.
func TestSearchTypesOfLiveOnlySource(t *testing.T) {
	sp := &searchable{liveSpotify{fakeProvider: fakeProvider{name: "Spotify"}}}
	cat, _, _ := newCatalogFixture()
	search := child(t, Root(Sources{Spotify: sp, Local: &fakeProvider{name: "Local"}, MusicDir: "/m", Catalog: cat}), "Search")
	if got := search.(SearchTyper).SearchTypes(catalog.Spotify); got != nil {
		t.Errorf("live-only Spotify types = %v, want none", got)
	}
}
