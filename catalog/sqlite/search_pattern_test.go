package sqlite

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/catalog"
)

// A /pattern/ query finds what the catalog holds by Go's regexp, over the
// columns the full-text index holds for each kind, a field term on its own
// column. Ordinary terms beside it keep their full-text meaning. Results
// come A–Z, stations' favorites first.
func TestSearchPatterns(t *testing.T) {
	s := seedSearch(t)
	for _, c := range []struct {
		query string
		want  map[catalog.SearchKind][]string
	}{
		{`/^the planets$/`, map[catalog.SearchKind][]string{
			catalog.SearchAlbum: {"The Planets", "The Planets"},
			// Tracks by their album.
			catalog.SearchTrack: {"Jupiter", "Mars, the Bringer of War"}}},
		{`/no\. [5-9]\b/`, map[catalog.SearchKind][]string{
			catalog.SearchAlbum: {"Symphony No. 9 \"From the New World\""}}},
		{`/^(holst|gustav)/`, map[catalog.SearchKind][]string{
			catalog.SearchArtist: {"Gustav Holst", "Gustav Mahler", "Holst"},
			// Albums and tracks by their artist credit.
			catalog.SearchAlbum: {"Greatest Hits", "The Planets", "The Planets"},
			catalog.SearchTrack: {"Adagietto", "Jupiter", "Mars, the Bringer of War"}}},
		{`artist:/mars volta$/ /^help/`, map[catalog.SearchKind][]string{
			catalog.SearchTrack: {"Help", "Help Me Rhonda"}}},
		{`title:/^help$/`, map[catalog.SearchKind][]string{
			catalog.SearchTrack: {"Help"}}},
		{`genre:/^class/`, map[catalog.SearchKind][]string{
			catalog.SearchTrack: {"Jupiter"}}},
		// An ordinary word narrows by the index: accents fold as ever.
		{`dvorak /new world/`, map[catalog.SearchKind][]string{
			catalog.SearchAlbum: {"Symphony No. 9 \"From the New World\""}}},
		{`/(?-i)^jupiter/`, map[catalog.SearchKind][]string{}},
		{`/zzz/`, map[catalog.SearchKind][]string{}},
	} {
		got := search(t, s, c.query)
		for kind, want := range c.want {
			if !slices.Equal(got[kind], want) {
				t.Errorf("%q %ss = %q, want %q", c.query, kind, got[kind], want)
			}
		}
		for kind := range got {
			if _, ok := c.want[kind]; !ok {
				t.Errorf("%q found %ss %q", c.query, kind, got[kind])
			}
		}
	}
}

// A pattern search keeps to the providers and kinds asked for, each
// provider's own limit when by source, and the limit.
func TestSearchPatternLimits(t *testing.T) {
	s := seedSearch(t)
	q := catalog.ParseQuery(`/./`)
	q.Providers, q.Kinds = []string{catalog.Local}, []catalog.SearchKind{catalog.SearchArtist, catalog.SearchTrack}
	res, err := s.Search(context.Background(), q, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 2 || len(res[catalog.SearchArtist]) != 1 || res[catalog.SearchTrack][0].Track.Title != "Jupiter" {
		t.Errorf("local artists and tracks = %+v", res)
	}
	q = catalog.ParseQuery(`/a/`)
	res, err = s.Search(context.Background(), q, 2)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(res[catalog.SearchTrack]); got != 2 {
		t.Errorf("limit 2: %d tracks", got)
	}
	q.BySource = true
	q.Providers = []string{catalog.Local, catalog.Spotify}
	res, err = s.Search(context.Background(), q, 2)
	if err != nil {
		t.Fatal(err)
	}
	per := map[string]int{}
	for _, r := range res[catalog.SearchTrack] {
		per[r.Provider]++
	}
	if per[catalog.Local] != 1 || per[catalog.Spotify] != 2 {
		t.Errorf("by source, limit 2: %v", per)
	}
}

// Stations: favorites first, then A–Z; tracks never include them.
func TestSearchPatternStations(t *testing.T) {
	s := openTemp(t)
	station := func(id, name, tags string) catalog.TrackRecord {
		return catalog.TrackRecord{Ref: ref(catalog.Radio, id), Title: name, Genre: tags, PlayableURI: "https://stream/" + id}
	}
	apply(t, s, catalog.Snapshot{Provider: catalog.Radio, Collection: "custom", Tracks: []catalog.TrackRecord{station("a", "Afro Jazz", "jazz"), station("c", "Jazz Jazz", "jazz")}})
	apply(t, s, catalog.Snapshot{Provider: catalog.Radio, Collection: "favorites", Tracks: []catalog.TrackRecord{station("f", "WBGO Newark", "jazz")}})
	got := search(t, s, `genre:/^jazz$/`)
	if !slices.Equal(got[catalog.SearchStation], []string{"WBGO Newark", "Afro Jazz", "Jazz Jazz"}) || len(got[catalog.SearchTrack]) != 0 {
		t.Errorf("stations %q", got)
	}
}

// A cancelled search stops: a pattern search's scan is the load's, and
// leaving or retyping the query cancels it.
func TestSearchPatternCancels(t *testing.T) {
	s := seedSearch(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.Search(ctx, catalog.ParseQuery(`/a/`), 10); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled search: %v, want context.Canceled", err)
	}
}

// BenchmarkSearchPattern times pattern searches of BenchmarkSearch's 100k
// local tracks, as the search screen asks (by source, 21 of each kind).
// Run with go test ./catalog/sqlite -run '^$' -bench SearchPattern.
func BenchmarkSearchPattern(b *testing.B) {
	s := benchStore(b)
	for _, query := range []string{`/^symphony/`, `/sonata .* 4242\b/`, `/(Mahler|Bruckner)/`, `artist:/^br/`, `/a/`, `/zzz/`, `mahler /no\. 4/`} {
		b.Run(query, func(b *testing.B) {
			q := catalog.ParseQuery(query)
			q.BySource, q.Providers = true, []string{catalog.Local}
			var worst time.Duration
			for i := 0; i < b.N; i++ {
				start := time.Now()
				if _, err := s.Search(context.Background(), q, 21); err != nil {
					b.Fatal(err)
				}
				worst = max(worst, time.Since(start))
			}
			b.ReportMetric(float64(worst.Microseconds())/1000, "worst-ms")
		})
	}
}
