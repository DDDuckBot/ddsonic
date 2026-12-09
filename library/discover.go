package library

import (
	"context"

	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/provider"
)

// stationDiscovery is implemented by a radio provider whose directory can
// list the stations trending now and draw a station at random. Each call is
// one bounded directory request.
type stationDiscovery interface {
	// TrendingStations lists the directory's trending stations, most
	// trending first, each with its votes.
	TrendingStations() ([]provider.RankedTrack, error)
	// SurpriseStation draws one station at random: one track, or none when
	// the draw found nothing playable.
	SurpriseStation() ([]playlist.Track, error)
}

// popularStations is implemented by a radio provider whose directory can
// list its most-voted stations in one bounded request (ddsonic): the
// directory's own popularity ranking, which the local copy does not keep.
type popularStations interface {
	// PopularLimit is the most stations the list holds.
	PopularLimit() int
	// PopularStationsContext lists them, most voted first, each with its
	// votes, and whether the limit cut the directory's reply, stopped when
	// ctx ends.
	PopularStationsContext(ctx context.Context) ([]provider.RankedTrack, bool, error)
}

// discover returns Radio → Discover, curated (ddsonic, Omakase III): the
// trending stations, opening in the directory's order (S sorts them as any
// station list), the popular stations where the directory offers them
// (popularStations), Genres & Moods once dir is imported
// (withDiscoverShelves), Lossless and High Quality where the provider can
// say what its directory reports for each station's codec
// (fidelityEntries), and Surprise Me, a station drawn at random each time
// it opens. Each is an ordinary station list: nothing plays until Enter,
// and nothing is asked of the directory until the list opens.
func discover(prov playlist.Provider, d stationDiscovery, dir StationDirectory) Level {
	entries := []Entry{
		{ID: DestTrendingStations, Title: "Trending Stations", Open: &stationsLevel{Level: providerLevel("Trending Stations", prov, func(context.Context) ([]Entry, error) {
			ranked, err := d.TrendingStations()
			if err != nil {
				return nil, err
			}
			return rankedEntries(ranked), nil
		}), natural: "Most Trending", sorts: sortsTrending}},
	}
	// ddsonic: Popular Stations, the directory's most-voted stations, one
	// request each time it opens; it lists them Most Popular alone and says
	// when the limit cut it, as a country's stations do.
	if p, ok := d.(popularStations); ok {
		popular := limitedStationsLevel("Popular Stations", prov, p.PopularLimit(), p.PopularStationsContext).(*stationsLevel)
		popular.sorts = sortsPopular
		entries = append(entries, Entry{ID: DestPopularStations, Title: "Popular Stations", Open: popular})
	}
	var after []Entry
	if f, ok := prov.(fidelityDiscovery); ok { // ddsonic: Lossless and High Quality
		after = append(after, fidelityEntries(prov, f)...)
	}
	after = append(after, Entry{Title: "Surprise Me", Open: TrackLevel("Surprise Me", prov, func(context.Context) ([]playlist.Track, error) {
		return d.SurpriseStation()
	})})
	return withDiscoverShelves(entries, after, dir)
}
