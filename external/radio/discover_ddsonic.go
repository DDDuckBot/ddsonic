// ddsonic: Radio → Discover (#297). Kept in its own file so upstream merges
// of the provider stay conflict-free.

package radio

import (
	"strings"

	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/provider"
)

const (
	// trendingLimit bounds Trending Stations to one page of the directory.
	trendingLimit = 50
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
