package library

// ddsonic (#297): the radio directory lists the library opens pass the load's
// context to the provider, so leaving or reloading a level (which cancels
// that context) stops the directory lookup. The station lists use the
// provider's ranked, capped lookups (votes for S, the limit note), so those
// are the ones that must receive it.

import (
	"context"
	"slices"
	"testing"

	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/provider"
)

type loadKey struct{}

// contextRadio records the load each directory lookup was given.
type contextRadio struct {
	shuffledRadio
	seen []string
}

func (r *contextRadio) saw(ctx context.Context, what string) {
	name, _ := ctx.Value(loadKey{}).(string)
	r.seen = append(r.seen, what+"@"+name)
}

func (r *contextRadio) SearchStationsCappedContext(ctx context.Context, _ string) ([]provider.RankedTrack, bool, error) {
	r.saw(ctx, "search")
	return unranked(slices.Clone(r.stations)), false, nil
}

func (r *contextRadio) SearchStationsCapped(string) ([]provider.RankedTrack, bool, error) {
	r.seen = append(r.seen, "search without context")
	return unranked(slices.Clone(r.stations)), false, nil
}

func (r *contextRadio) GenreBrowserFor(id string) provider.GenreBrowser {
	return &contextGenres{shuffledGenres{&r.shuffledRadio, id, unsortedCountries}, r}
}

type contextGenres struct {
	shuffledGenres
	r *contextRadio
}

func (g *contextGenres) GenresContext(ctx context.Context) ([]provider.GenreInfo, error) {
	g.r.saw(ctx, "genres")
	return g.Genres()
}

func (g *contextGenres) GenreTracksContext(ctx context.Context, id, sort string) ([]playlist.Track, error) {
	g.r.saw(ctx, "tracks:"+id)
	return g.GenreTracks(id, sort)
}

func (g *contextGenres) GenreStationsCapped(id, sort string) ([]provider.RankedTrack, bool, error) {
	g.r.seen = append(g.r.seen, "stations without context:"+id)
	tracks, err := g.GenreTracks(id, sort)
	return unranked(tracks), false, err
}

func (g *contextGenres) GenreStationsCappedContext(ctx context.Context, id, sort string) ([]provider.RankedTrack, bool, error) {
	g.r.saw(ctx, "stations:"+id)
	tracks, err := g.GenreTracks(id, sort)
	return unranked(tracks), false, err
}

func TestRadioDirectoryListsPassTheirLoadContext(t *testing.T) {
	prov := &contextRadio{shuffledRadio: shuffledRadio{fakeProvider: fakeProvider{name: "Radio"}, stations: unsortedStations}}
	browse := child(t, radio(prov, nil, nil, nil), "Browse Stations")
	countries := child(t, browse, "Countries")

	entries, err := countries.Load(context.WithValue(context.Background(), loadKey{}, "countries"))
	if err != nil {
		t.Fatal(err)
	}
	var sweden Level
	for _, e := range entries {
		if e.Title == "Sweden" {
			sweden = e.Open
		}
	}
	if sweden == nil {
		t.Fatalf("no Sweden row in %v", titles(entries))
	}
	// The UI loads a station list through LoadCapped (the limit note).
	if _, _, err := sweden.(CappedLevel).LoadCapped(context.WithValue(context.Background(), loadKey{}, "sweden")); err != nil {
		t.Fatal(err)
	}
	if _, _, err := directorySearch(t, prov).(CappedLevel).LoadCapped(context.WithValue(context.Background(), loadKey{}, "search")); err != nil {
		t.Fatal(err)
	}

	want := []string{"genres@countries", "stations:jazz@sweden", "search@search"}
	if !slices.Equal(prov.seen, want) {
		t.Fatalf("lookups = %q, want %q", prov.seen, want)
	}
}
