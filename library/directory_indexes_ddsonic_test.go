package library

// ddsonic: Countries and Genres & Tags read the persistent directory's own
// indexes once it is imported, and each category's stations a page at a
// time; before the first import they browse the directory online.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"testing"

	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/provider"
)

// indexedRadio is shuffledRadio whose category routes the persistent
// directory indexes. It counts every online lookup.
type indexedRadio struct {
	shuffledRadio
	online []string
}

func (r *indexedRadio) GenreBrowserFor(id string) provider.GenreBrowser {
	g := &countingGenres{r.shuffledRadio.GenreBrowserFor(id).(*shuffledGenres), r}
	if id == "Genres & Tags" {
		return countingTags{g}
	}
	return g
}

// countingTags opens most stations first, as radio's raw tag index does.
type countingTags struct{ *countingGenres }

func (countingTags) OpensMostStations() {}

func (*indexedRadio) DirectoryIndexFor(id string) provider.DirectoryIndex {
	return map[string]provider.DirectoryIndex{"Countries": provider.DirectoryCountries, "Genres & Tags": provider.DirectoryTags}[id]
}

// DirectoryGenres names a facet "local <value>", grouped under "Europe" for
// countries.
func (*indexedRadio) DirectoryGenres(index provider.DirectoryIndex, facets []provider.DirectoryFacet) []provider.GenreInfo {
	out := make([]provider.GenreInfo, len(facets))
	for i, f := range facets {
		out[i] = provider.GenreInfo{ID: f.Value, Name: "local " + f.Value, Stations: provider.Counted(f.Stations)}
		if index == provider.DirectoryCountries {
			out[i].Group = "Europe"
		}
	}
	return out
}

type countingGenres struct {
	*shuffledGenres
	r *indexedRadio
}

func (g *countingGenres) Genres() ([]provider.GenreInfo, error) {
	g.r.online = append(g.r.online, "genres:"+g.name)
	return g.shuffledGenres.Genres()
}

func (g *countingGenres) GenreTracks(id, sort string) ([]playlist.Track, error) {
	g.r.online = append(g.r.online, "tracks:"+id)
	return g.shuffledGenres.GenreTracks(id, sort)
}

// indexedDirectory is a persistent directory whose stations each carry a
// country and a tag: country c's are "c 001"…, tagged with the country's
// index tag. Pages hold size stations; the token is the next index.
type indexedDirectory struct {
	imported  bool
	err       error
	facetErr  error
	size      int
	countries map[string]int // stations per country
	tags      map[string]string
	queries   []DirectoryQuery
}

func (d *indexedDirectory) Imported(context.Context) (bool, error) { return d.imported, d.err }

func (d *indexedDirectory) Facets(_ context.Context, index provider.DirectoryIndex) ([]provider.DirectoryFacet, error) {
	if d.facetErr != nil {
		return nil, d.facetErr
	}
	var out []provider.DirectoryFacet
	switch index {
	case provider.DirectoryCountries:
		for c, n := range d.countries {
			out = append(out, provider.DirectoryFacet{Value: c, Stations: n})
		}
	case provider.DirectoryTags:
		for c, tag := range d.tags {
			out = append(out, provider.DirectoryFacet{Value: tag, Stations: d.countries[c]})
		}
	}
	slices.SortFunc(out, func(a, b provider.DirectoryFacet) int { return b.Stations - a.Stations })
	return out, nil
}

func (d *indexedDirectory) Stations(_ context.Context, q DirectoryQuery) (DirectoryPage, error) {
	d.queries = append(d.queries, q)
	country := q.Country
	for c, tag := range d.tags {
		if q.Tag != "" && q.Tag == tag {
			country = c
		}
	}
	var names []string
	for i := range d.countries[country] {
		names = append(names, fmt.Sprintf("%s %03d", country, i+1))
	}
	if q.Order == DirectoryByNameDesc {
		slices.Reverse(names)
	}
	from, _ := strconv.Atoi(q.After)
	to := min(from+d.size, len(names))
	var page DirectoryPage
	for _, n := range names[from:to] {
		page.Stations = append(page.Stations, DirectoryStation{ID: "uuid-" + n,
			Track: playlist.Track{Path: "https://stream.example/" + n, Title: n, Stream: true, Realtime: true}})
	}
	if to < len(names) {
		page.Next = strconv.Itoa(to)
	}
	if q.After == "" {
		page.Total = len(names)
	}
	return page, nil
}

func newIndexedFixture(t *testing.T) (*indexedRadio, *indexedDirectory, Level) {
	r := &indexedRadio{shuffledRadio: shuffledRadio{fakeProvider: fakeProvider{name: "Radio"}, stations: unsortedStations}}
	d := &indexedDirectory{size: 100, countries: map[string]int{"DE": 250, "NO": 7, "AR": 30},
		tags: map[string]string{"DE": "pop", "NO": "jazz", "AR": "tango"}}
	return r, d, child(t, radio(r, nil, nil, d), "Browse Stations")
}

// pageThrough reads every page of l in order s.
func pageThrough(t *testing.T, l Level, s Sort) []string {
	t.Helper()
	pl, ok := l.(PagedLevel)
	if !ok {
		t.Fatalf("%s is not a PagedLevel", l.Title())
	}
	var got []string
	after := ""
	for range 100 {
		entries, next, err := pl.LoadPage(context.Background(), s, after)
		if err != nil {
			t.Fatalf("%s LoadPage(%v, %q) error = %v", l.Title(), s, after, err)
		}
		got = append(got, titles(entries)...)
		if next == "" {
			return got
		}
		after = next
	}
	t.Fatalf("%s pages without end", l.Title())
	return nil
}

// Before the first import, and when the directory cannot say, Countries
// and Genres & Tags are the online lists, their stations the online
// directory's, saying when its limit cut them.
func TestCategoriesBrowseOnlineBeforeAnImport(t *testing.T) {
	for _, tc := range []struct {
		name string
		dir  func(*indexedDirectory)
	}{
		{"not imported", func(*indexedDirectory) {}},
		{"cannot say", func(d *indexedDirectory) { d.imported, d.err = true, errors.New("database is locked") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, d, browse := newIndexedFixture(t)
			tc.dir(d)
			countries := child(t, browse, "Countries")
			norway := child(t, countries, "Norway") // loads the online countries
			if got := titles(load(t, countries)); !slices.Contains(got, "Argentina") {
				t.Errorf("Countries = %q, want the online countries", got)
			}
			if _, ok := norway.(PagedLevel); ok {
				t.Error("an online country's stations page the persistent directory")
			}
			if _, ok := norway.(NotedLevel); !ok {
				t.Error("an online country's stations lost their limit note")
			}
			load(t, norway)
			if got := titles(load(t, child(t, browse, "Genres & Tags"))); !slices.Contains(got, "rock (900)") {
				t.Errorf("Genres & Tags = %q, want the online tags", got)
			}
			if want := []string{"genres:Countries", "genres:Countries", "tracks:NO", "genres:Genres & Tags"}; !slices.Equal(r.online, want) {
				t.Errorf("online lookups = %q, want %q", r.online, want)
			}
			if len(d.queries) != 0 {
				t.Errorf("the persistent directory was queried: %+v", d.queries)
			}
		})
	}
}

// Once a directory is imported, Countries and Genres & Tags list its own
// indexes: every category, with its stations as Rank, in the orders S
// cycles, and each category's stations a page at a time, A–Z or Z–A,
// without a limit note. Nothing is asked online.
func TestCategoriesReadTheImportedDirectory(t *testing.T) {
	r, d, browse := newIndexedFixture(t)
	d.imported = true

	countries := child(t, browse, "Countries")
	rows := load(t, countries)
	if got, want := titles(rows), []string{"local DE", "local AR", "local NO"}; !slices.Equal(got, want) {
		t.Fatalf("Countries = %q, want %q", got, want)
	}
	if rows[0].Section != "Europe" || rows[0].Rank != provider.Counted(250) {
		t.Errorf("Countries[0] = %+v, want Europe with 250 stations", rows[0])
	}
	sl := countries.(SortableLevel)
	if !slices.Equal(sl.Sorts(), sortsByName) || sl.Ranking() != RankStations {
		t.Errorf("Countries sorts = %v by %v, want A–Z first by stations", sl.Sorts(), sl.Ranking())
	}
	if _, ok := countries.(FlatRankedLevel); !ok {
		t.Error("Countries ranked orders keep their headings")
	}
	_, least := Arrange(sl, rows, SortLeast)
	if got := titles(least); !slices.Equal(got, []string{"local NO", "local AR", "local DE"}) {
		t.Errorf("Countries Fewest Stations = %q", got)
	}

	de := child(t, countries, "local DE")
	if _, ok := de.(NotedLevel); ok {
		t.Error("a local country's stations carry a limit note")
	}
	if s, ok := de.(SortableLevel); !ok || !slices.Equal(s.Sorts(), sortsAlphabetical) {
		t.Errorf("a local country's sorts = %v, want A–Z and Z–A", s)
	}
	for _, s := range []Sort{SortAZ, SortZA} {
		got := pageThrough(t, de, s)
		if len(got) != 250 || len(slices.Compact(slices.Sorted(slices.Values(got)))) != 250 {
			t.Errorf("DE pages %v: %d stations, want 250 distinct", s, len(got))
		}
		if first := map[Sort]string{SortAZ: "DE 001", SortZA: "DE 250"}[s]; got[0] != first {
			t.Errorf("DE pages %v start at %q, want %q", s, got[0], first)
		}
	}
	for _, q := range d.queries {
		if q.Country != "DE" || q.Tag != "" {
			t.Fatalf("country query = %+v, want Country DE alone", q)
		}
	}

	tags := child(t, browse, "Genres & Tags")
	tagRows := load(t, tags)
	if got := titles(tagRows); !slices.Equal(got, []string{"local pop", "local tango", "local jazz"}) {
		t.Errorf("Genres & Tags = %q", got)
	}
	if s := tags.(SortableLevel); !slices.Equal(s.Sorts(), sortsByRank) {
		t.Errorf("Genres & Tags sorts = %v, want Most Stations first", s.Sorts())
	}
	_, az := Arrange(tags.(SortableLevel), tagRows, SortAZ)
	if got := titles(az); !slices.Equal(got, []string{"local jazz", "local pop", "local tango"}) {
		t.Errorf("Genres & Tags A–Z = %q", got)
	}
	d.queries = nil
	if got := pageThrough(t, child(t, tags, "local tango"), SortAZ); len(got) != 30 || got[0] != "AR 001" {
		t.Errorf("tango stations = %q", got)
	}
	if len(d.queries) != 1 || d.queries[0].Tag != "tango" || d.queries[0].Country != "" {
		t.Errorf("tag queries = %+v, want Tag tango alone", d.queries)
	}
	if len(r.online) != 0 {
		t.Errorf("online lookups after the import: %q", r.online)
	}
}

// Once imported, a failing local index is an error: the list does not
// quietly fall back to the online one.
func TestImportedCategoriesDoNotFallBackOnline(t *testing.T) {
	r, d, browse := newIndexedFixture(t)
	d.imported = true
	countries := child(t, browse, "Countries")
	d.facetErr = errors.New("disk I/O error")
	if _, err := countries.Load(context.Background()); err == nil {
		t.Error("Countries loaded with the directory failing")
	}
	if len(r.online) != 0 {
		t.Errorf("online lookups: %q", r.online)
	}
}
