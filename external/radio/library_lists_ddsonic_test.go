package radio

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strconv"
	"sync"
	"testing"

	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/provider"
)

// StationSelection is what the library shows above a country's or a tag's
// stations and a directory search: it must say what those queries ask the
// directory for. The library asks with the first sort type.
func TestStationSelectionDescribesTheQueries(t *testing.T) {
	var n int
	if _, err := fmt.Sscanf((&Provider{}).StationSelection(), "Top %d by votes", &n); err != nil {
		t.Fatalf("StationSelection() = %q: %v", (&Provider{}).StationSelection(), err)
	}
	var mu sync.Mutex
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		asked = append(asked, r.URL.Query().Get("order")+" "+r.URL.Query().Get("limit"))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]CatalogStation{})
	}))
	t.Cleanup(srv.Close)
	installCatalogClient(t, srv.URL)

	p := newTestProvider(t)
	first := radioSortTypes()[0].ID
	queries := map[string]func() error{
		"a country": func() error { _, err := p.GenreTracks(Place{Code: "NO"}.ID(), first); return err },
		"a region":  func() error { _, err := p.GenreTracks(Place{Code: "NO", State: "Oslo"}.ID(), first); return err },
		"a tag": func() error {
			_, err := p.GenreBrowserFor(browseTagsID).GenreTracks("jazz", p.GenreBrowserFor(browseTagsID).GenreSortTypes()[0].ID)
			return err
		},
		"a directory search": func() error { _, err := p.SearchStations("jazz"); return err },
	}
	want := SortVotes + " " + strconv.Itoa(n)
	for name, query := range queries {
		mu.Lock()
		asked = nil
		mu.Unlock()
		if err := query(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		mu.Lock()
		if len(asked) != 1 || asked[0] != want {
			t.Errorf("%s asked the directory for %q, want one request for %q", name, asked, want)
		}
		mu.Unlock()
	}
}

// The library's sorts rank what the directory counted (#297): a country's,
// a region's and a tag's stations, and each listed station's votes, a real
// 0 included. A list of stations with votes holds the same tracks, in the
// same order, as the list without them, from the same one request.
func TestLibraryListsCarryTheDirectoryCounts(t *testing.T) {
	d := &directory{
		countries: []Country{{Name: "Norway", Code: "NO", StationCount: 247}},
		states:    []State{{Name: "Oslo", Country: "Norway", StationCount: 11}},
		tags:      []Tag{{Name: "jazz", StationCount: 1134}},
		stations: []CatalogStation{
			{Name: "Seven", URL: "https://seven.example/live", Votes: 7},
			{Name: "Nil", URL: "https://nil.example/live", Votes: 0},
		},
	}
	d.serve(t)
	p := newPlaceProvider(t, "NO")

	genres, err := p.Genres()
	if err != nil {
		t.Fatalf("Genres: %v", err)
	}
	tags, err := p.GenreBrowserFor(browseTagsID).Genres()
	if err != nil {
		t.Fatalf("tag Genres: %v", err)
	}
	counts := map[string]provider.Count{}
	for _, g := range append(genres, tags...) {
		counts[g.ID] = g.Stations
	}
	want := map[string]provider.Count{"NO/Oslo": provider.Counted(11), "NO": provider.Counted(247), "jazz": provider.Counted(1134)}
	if !reflect.DeepEqual(counts, want) {
		t.Errorf("category stations = %+v, want %+v", counts, want)
	}
	// The home country's regions are parts of a listed country, which a
	// ranking by size keeps apart from the countries.
	for _, g := range append(genres, tags...) {
		if want := g.ID == "NO/Oslo"; g.Subdivision != want {
			t.Errorf("%s: Subdivision = %v, want %v", g.ID, g.Subdivision, want)
		}
	}

	searcher, ok := any(p).(interface {
		SearchStations(string) ([]provider.RankedTrack, error)
	})
	if !ok {
		t.Fatal("the provider cannot search stations with their votes")
	}
	first := radioSortTypes()[0].ID
	lists := map[string]struct {
		ranked func() ([]provider.RankedTrack, error)
		plain  func() (any, error)
	}{
		"a country": {func() ([]provider.RankedTrack, error) { return rankedGenre(t, p).GenreStations("NO", first) },
			func() (any, error) { return p.GenreTracks("NO", first) }},
		"a tag": {func() ([]provider.RankedTrack, error) {
			return rankedGenre(t, p.GenreBrowserFor(browseTagsID)).GenreStations("jazz", first)
		}, func() (any, error) { return p.GenreBrowserFor(browseTagsID).GenreTracks("jazz", first) }},
		"a directory search": {func() ([]provider.RankedTrack, error) { return searcher.SearchStations("jazz") },
			func() (any, error) { return p.GenreTracks("NO", first) }}, // the same stations, from the same fixture
	}
	for name, l := range lists {
		ranked, err := l.ranked()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		plain, _ := l.plain()
		var votes []provider.Count
		var tracks []playlist.Track
		for _, r := range ranked {
			votes = append(votes, r.Votes)
			tracks = append(tracks, r.Track)
		}
		if want := []provider.Count{provider.Counted(7), provider.Counted(0)}; !reflect.DeepEqual(votes, want) {
			t.Errorf("%s votes = %+v, want %+v", name, votes, want)
		}
		if !reflect.DeepEqual(any(tracks), plain) {
			t.Errorf("%s tracks = %+v, want those of the list without votes, %+v", name, tracks, plain)
		}
	}
}

func rankedGenre(t *testing.T, b any) provider.RankedGenreBrowser {
	t.Helper()
	rb, ok := b.(provider.RankedGenreBrowser)
	if !ok {
		t.Fatalf("%T cannot list a category's stations with their votes", b)
	}
	return rb
}
