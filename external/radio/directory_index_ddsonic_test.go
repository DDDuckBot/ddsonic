package radio

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync/atomic"
	"testing"

	"github.com/bjarneo/cliamp/provider"
)

// refuseRequests fails the test on any request to the online directory.
func refuseRequests(t *testing.T) *atomic.Int32 {
	t.Helper()
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		t.Errorf("unexpected directory request %s", r.URL)
		http.Error(w, "offline", http.StatusServiceUnavailable)
	}))
	t.Cleanup(srv.Close)
	installCatalogClient(t, srv.URL)
	return &n
}

func TestDirectoryIndexRoutes(t *testing.T) {
	p := newPlaceProvider(t, "")
	var _ provider.DirectoryIndexer = p
	for id, want := range map[string]provider.DirectoryIndex{
		browseCountriesID: provider.DirectoryCountries,
		browseTagsID:      provider.DirectoryTags,
		"browse:other":    provider.NoDirectoryIndex,
	} {
		if got := p.DirectoryIndexFor(id); got != want {
			t.Errorf("DirectoryIndexFor(%q) = %v, want %v", id, got, want)
		}
	}
}

// The local country index names each country as the online one does, under
// its region, marks pinned countries, and lists only countries: the
// unclassified stations have no row. It asks the online directory nothing.
func TestDirectoryCountryGenres(t *testing.T) {
	requests := refuseRequests(t)
	p := newPlaceProvider(t, "")
	if _, err := p.pins.Toggle(Place{Code: "NO", Name: "Norway"}); err != nil {
		t.Fatal(err)
	}
	got := p.DirectoryGenres(provider.DirectoryCountries, []provider.DirectoryFacet{
		{Value: "-", Stations: 9}, {Value: "DE", Stations: 6233}, {Value: "JP", Stations: 300},
		{Value: "NO", Stations: 247}, {Value: "QZ", Stations: 2},
	})
	want := []provider.GenreInfo{
		{ID: "DE", Name: "Germany (6233)", Group: "Europe", Stations: provider.Counted(6233)},
		{ID: "JP", Name: "Japan (300)", Group: "Asia", Stations: provider.Counted(300)},
		{ID: "NO", Name: "Norway (247)", Group: "Europe", Favorite: true, Stations: provider.Counted(247)},
		{ID: "QZ", Name: "QZ (2)", Stations: provider.Counted(2)},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("DirectoryGenres(countries) =\n%+v\nwant\n%+v", got, want)
	}
	if requests.Load() != 0 {
		t.Errorf("%d online requests", requests.Load())
	}
}

// The local tag index lists every tag by its raw name, labelled as the
// online raw index labels it.
func TestDirectoryTagGenres(t *testing.T) {
	requests := refuseRequests(t)
	p := newPlaceProvider(t, "")
	got := p.DirectoryGenres(provider.DirectoryTags, []provider.DirectoryFacet{
		{Value: "pop", Stations: 400}, {Value: "a\tb", Stations: 1},
	})
	want := []provider.GenreInfo{
		{ID: "pop", Name: "pop (400)", Stations: provider.Counted(400)},
		{ID: "a\tb", Name: `"a\tb" (1)`, Stations: provider.Counted(1)},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("DirectoryGenres(tags) = %+v, want %+v", got, want)
	}
	if got := p.DirectoryGenres(provider.NoDirectoryIndex, []provider.DirectoryFacet{{Value: "pop", Stations: 1}}); got != nil {
		t.Errorf("DirectoryGenres(none) = %+v, want nil", got)
	}
	if requests.Load() != 0 {
		t.Errorf("%d online requests", requests.Load())
	}
}
