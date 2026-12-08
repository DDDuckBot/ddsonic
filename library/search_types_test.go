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

// Search's sources follow the Library root's curated order: the synced
// sources (Spotify first), then Local, Radio and Sounds, each only when
// set up.
func TestSearchSourcesFollowLibraryOrder(t *testing.T) {
	cat, _, _ := newCatalogFixture()
	sp := &searchable{liveSpotify{fakeProvider: fakeProvider{name: "Spotify"}}}
	beta := SyncedSource{Provider: "beta", Title: "Beta Music", Player: &fakeProvider{name: "Beta Music"},
		Collections: []string{catalog.CollectionLiked}}
	root := Root(Sources{Spotify: sp, Local: &fakeProvider{name: "Local"}, Radio: &directoryRadio{fakeProvider{name: "Radio"}},
		MusicDir: "/m", Catalog: cat, Synced: append(spotifySynced(sp), beta), Sounds: true})
	got := child(t, root, "Search").(SearchLevel).Sources()
	want := []string{catalog.Spotify, "beta", catalog.Local, catalog.Radio, SoundsSource}
	if !slices.Equal(got, want) {
		t.Fatalf("search sources = %v, want %v", got, want)
	}
	var rootOrder []string
	for _, e := range load(t, root) {
		if slices.Contains(want, e.Source) {
			rootOrder = append(rootOrder, e.Source)
		}
	}
	if !slices.Equal(rootOrder, got) {
		t.Errorf("Library root lists %v, search %v: want the same order", rootOrder, got)
	}

	// Spotify searched live, without a sync, keeps its place first.
	live := Root(Sources{Spotify: sp, Local: &fakeProvider{name: "Local"}, MusicDir: "/m", Catalog: cat})
	if got := child(t, live, "Search").(SearchLevel).Sources(); !slices.Equal(got, []string{catalog.Spotify, catalog.Local}) {
		t.Errorf("live Spotify search sources = %v, want Spotify, Local", got)
	}
}
