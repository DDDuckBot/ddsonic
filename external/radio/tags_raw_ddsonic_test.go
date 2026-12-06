package radio

// ddsonic: the library's Genres & Tags lists the directory's raw tag index
// (#297).

import (
	"reflect"
	"strings"
	"testing"
	"unicode"

	"github.com/bjarneo/cliamp/provider"
)

// libraryTags is the browser the library lists Genres & Tags with.
func libraryTags(t *testing.T, p *Provider) provider.GenreBrowser {
	t.Helper()
	gb := p.LibraryGenreBrowserFor(browseTagsID)
	if gb == nil {
		t.Fatal("no library tag browser")
	}
	return gb
}

// rawDirectoryTags is a tag index with the records a community directory
// holds besides ordinary tags: case and space spellings of one word, a tag
// with no stations, terminal controls, a quoted name, an empty name.
var rawDirectoryTags = []Tag{
	{Name: "jazz", StationCount: 1134},
	{Name: "Jazz", StationCount: 12},
	{Name: " jazz ", StationCount: 3},
	{Name: "jazz\x1b[31m", StationCount: 2},
	{Name: "Ünïcödé 音楽", StationCount: 5},
	{Name: "smooth  jazz", StationCount: 1},
	{Name: `"quoted"`, StationCount: 1},
	{Name: "", StationCount: 1},
	{Name: "zero", StationCount: 0},
}

// The library's tag index is the directory's, record for record, in its
// order (most stations first): no spelling is merged, nothing is trimmed,
// a tag with no stations stays with its real 0. Each tag keeps its raw name
// as its ID; ordinary names show as written, and a name a terminal would
// not show as it is (controls, edge spaces, an empty or a quoted name) shows
// quoted with its controls escaped, so no two tags look alike and none
// writes to the terminal.
func TestLibraryTagIndexIsTheDirectorysRaw(t *testing.T) {
	d := &directory{tags: rawDirectoryTags}
	d.serve(t)
	p := newPlaceProvider(t, "")
	genres, err := libraryTags(t, p).Genres()
	if err != nil {
		t.Fatal(err)
	}
	want := []provider.GenreInfo{
		{ID: "jazz", Name: "jazz (1134)", Stations: provider.Counted(1134)},
		{ID: "Jazz", Name: "Jazz (12)", Stations: provider.Counted(12)},
		{ID: " jazz ", Name: `" jazz " (3)`, Stations: provider.Counted(3)},
		{ID: "jazz\x1b[31m", Name: `"jazz\x1b[31m" (2)`, Stations: provider.Counted(2)},
		{ID: "Ünïcödé 音楽", Name: "Ünïcödé 音楽 (5)", Stations: provider.Counted(5)},
		{ID: "smooth  jazz", Name: "smooth  jazz (1)", Stations: provider.Counted(1)},
		{ID: `"quoted"`, Name: `"\"quoted\"" (1)`, Stations: provider.Counted(1)},
		{ID: "", Name: `"" (1)`, Stations: provider.Counted(1)},
		{ID: "zero", Name: "zero (0)", Stations: provider.Counted(0)},
	}
	if !reflect.DeepEqual(genres, want) {
		t.Errorf("library tags =\n%+v\nwant\n%+v", genres, want)
	}
	for _, g := range genres {
		if strings.ContainsFunc(g.Name, unicode.IsControl) {
			t.Errorf("%q shows a control character", g.Name)
		}
	}
	if got := d.lastQuery; !strings.HasSuffix(d.lastPath, "/tags") || got.Get("order") != "stationcount" || got.Get("reverse") != "true" || got.Get("limit") != "100000" {
		t.Errorf("tag index asked at %s with %v, want the index request as before", d.lastPath, got)
	}
	// The directory's hidebroken (default false) leaves broken stations out
	// of every tag's count, so the raw index asks for the unfiltered counts:
	// no hidebroken, or hidebroken=false.
	if got := d.lastQuery; got.Has("hidebroken") && got.Get("hidebroken") != "false" {
		t.Errorf("tag index asked with hidebroken=%q, want the unfiltered index", got.Get("hidebroken"))
	}
	if _, ok := libraryTags(t, p).(interface{ OpensMostStations() }); !ok {
		t.Error("the library's Genres & Tags does not open Most Stations")
	}
	if gl, ok := libraryTags(t, p).(provider.GenreLabeler); !ok || gl.GenreLabel() != "Genres & Tags" {
		t.Error("the library tag browser is not labelled Genres & Tags")
	}
}

// A raw tag's stations are asked for by exactly that tag, spaces and case
// as the directory wrote them, with the same order, limit and filters as
// before, one request, each station with its votes.
func TestLibraryTagStationsAskForTheRawTag(t *testing.T) {
	d := &directory{tags: rawDirectoryTags, stations: []CatalogStation{{Name: "Seven", URL: "https://seven.example/live", Votes: 7}}}
	d.serve(t)
	p := newPlaceProvider(t, "")
	gb := libraryTags(t, p)
	if _, err := gb.Genres(); err != nil {
		t.Fatal(err)
	}
	rb := rankedGenre(t, gb)
	for _, tag := range []string{" jazz ", "Jazz", "jazz\x1b[31m"} {
		d.queries = nil
		ranked, err := rb.GenreStations(tag, gb.GenreSortTypes()[0].ID)
		if err != nil {
			t.Fatalf("%q: %v", tag, err)
		}
		if len(d.queries) != 1 {
			t.Fatalf("%q: %d requests, want 1", tag, len(d.queries))
		}
		q := d.queries[0]
		if q.Get("tag") != tag || q.Get("tagExact") != "true" || q.Get("order") != SortVotes || q.Get("limit") != "200" || q.Get("hidebroken") != "true" {
			t.Errorf("%q asked with %v", tag, q)
		}
		if len(ranked) != 1 || ranked[0].Votes != provider.Counted(7) {
			t.Errorf("%q stations = %+v", tag, ranked)
		}
	}
	d.queries = nil
	if _, err := rb.GenreStations("", SortVotes); err == nil || len(d.queries) != 0 {
		t.Errorf("the empty tag: err %v after %d requests, want an error and no request (an empty tag would list every station)", err, len(d.queries))
	}
}

// The other views keep the consolidated tag index: one row per spelling
// group, as before.
func TestOtherViewsKeepTheConsolidatedTagIndex(t *testing.T) {
	d := &directory{tags: rawDirectoryTags}
	d.serve(t)
	p := newPlaceProvider(t, "")
	genres, err := p.GenreBrowserFor(browseTagsID).Genres()
	if err != nil {
		t.Fatal(err)
	}
	if got := d.lastQuery; got.Get("hidebroken") != "true" {
		t.Errorf("the consolidated index asked with %v, want hidebroken=true as before", got)
	}
	for _, g := range genres {
		if g.ID == "Jazz" || g.ID == " jazz " || g.ID == "zero" {
			t.Errorf("the consolidated index lists %q", g.ID)
		}
	}
}

// The library's index is read once and read again after Refresh, as the
// consolidated one is.
func TestLibraryTagIndexCachesUntilRefresh(t *testing.T) {
	d := &directory{tags: rawDirectoryTags}
	d.serve(t)
	p := newPlaceProvider(t, "")
	gb := libraryTags(t, p)
	count := func() int {
		n := 0
		for _, q := range d.queries {
			if q.Get("order") == "stationcount" {
				n++
			}
		}
		return n
	}
	for range 2 {
		if _, err := gb.Genres(); err != nil {
			t.Fatal(err)
		}
	}
	if count() != 1 {
		t.Fatalf("two listings asked %d times, want once", count())
	}
	p.Refresh()
	if _, err := gb.Genres(); err != nil {
		t.Fatal(err)
	}
	if count() != 2 {
		t.Errorf("after Refresh asked %d times in all, want twice", count())
	}
}
