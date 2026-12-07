// ddsonic: Radio → Discover (#297). Kept in its own file so upstream merges
// of the provider stay conflict-free.

package radio

import (
	"context"
	"strings"

	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/provider"
)

const (
	// trendingLimit bounds Trending Stations to one page of the directory.
	trendingLimit = 50
	// popularLimit bounds Popular Stations: the directory's most-voted
	// stations, in one request (owner-approved at most 1000).
	popularLimit = 1000
	// surpriseDraw is how many random stations one Surprise Me request asks
	// for, so that a draw with an unplayable or nameless station still has
	// one to show.
	surpriseDraw = 10
)

// TrendingStations lists the directory's most trending working stations,
// most trending first, each with its votes, in one request.
func (p *Provider) TrendingStations() ([]provider.RankedTrack, error) {
	stations, err := Stations(StationQuery{Order: SortTrend, Limit: trendingLimit})
	if err != nil {
		return nil, err
	}
	return rankedStations(streamableStations(stations)), nil
}

// SurpriseStation draws working stations at random in one request and
// returns the first playable one with a name, or none.
func (p *Provider) SurpriseStation() ([]playlist.Track, error) {
	stations, err := Stations(StationQuery{Order: SortRandom, Limit: surpriseDraw})
	if err != nil {
		return nil, err
	}
	for _, s := range streamableStations(stations) {
		if strings.TrimSpace(s.Name) != "" {
			return stationTracks([]CatalogStation{s}), nil
		}
	}
	return nil, nil
}

// PopularLimit is how many of the directory's most-voted stations Popular
// Stations holds at most. The library says above the list that it is
// limited to it when the directory's reply was that long.
func (*Provider) PopularLimit() int { return popularLimit }

// PopularStationsContext lists the directory's most-voted working
// stations, most voted first in the directory's order, each with its
// votes, in one request stopped when ctx ends. cut reports that the reply
// reached popularLimit, though a few of its stations may not play.
func (*Provider) PopularStationsContext(ctx context.Context) (_ []provider.RankedTrack, cut bool, _ error) {
	stations, err := StationsContext(ctx, StationQuery{Order: SortVotes, Limit: popularLimit})
	if err != nil {
		return nil, false, err
	}
	return rankedStations(streamableStations(stations)), len(stations) >= popularLimit, nil
}
