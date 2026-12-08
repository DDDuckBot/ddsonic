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

// discover returns Radio → Discover: the trending stations, opening in the
// directory's order (S sorts them as any station list), and Surprise Me, a
// station drawn at random each time it opens. Each is an ordinary station
// list: nothing plays until Enter, and nothing is asked of the directory
// until the list opens. A provider that can say what its directory reports
// for each station's codec adds Lossless and High Quality
// (fidelityEntries); dir, once imported, adds Genres & Moods
// (withDiscoverShelves).
func discover(prov playlist.Provider, d stationDiscovery, dir StationDirectory) Level {
	entries := []Entry{
		{Title: "Trending Stations", Open: &stationsLevel{Level: providerLevel("Trending Stations", prov, func(context.Context) ([]Entry, error) {
			ranked, err := d.TrendingStations()
			if err != nil {
				return nil, err
			}
			return rankedEntries(ranked), nil
		}), natural: "Most Trending"}},
		{Title: "Surprise Me", Open: TrackLevel("Surprise Me", prov, func(context.Context) ([]playlist.Track, error) {
			return d.SurpriseStation()
		})},
	}
	if f, ok := prov.(fidelityDiscovery); ok { // ddsonic: Lossless and High Quality
		entries = append(entries, fidelityEntries(prov, f)...)
	}
	return withDiscoverShelves(entries, dir)
}
