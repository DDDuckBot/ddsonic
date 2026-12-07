package library

import (
	"context"

	"github.com/bjarneo/cliamp/playlist"
)

// stationDiscovery is implemented by a radio provider whose directory can
// list the stations trending now and draw a station at random. Each call is
// one bounded directory request.
type stationDiscovery interface {
	// TrendingStations lists the directory's trending stations, most
	// trending first.
	TrendingStations() ([]playlist.Track, error)
	// SurpriseStation draws one station at random: one track, or none when
	// the draw found nothing playable.
	SurpriseStation() ([]playlist.Track, error)
}

// discover returns Radio → Discover: the trending stations, in the
// directory's order, and Surprise Me, a station drawn at random each time it
// opens. Each is an ordinary station list: nothing plays until Enter, and
// nothing is asked of the directory until the list opens.
func discover(prov playlist.Provider, d stationDiscovery) Level {
	return Menu("Discover",
		Entry{Title: "Trending Stations", Open: TrackLevel("Trending Stations", prov, func(context.Context) ([]playlist.Track, error) {
			return d.TrendingStations()
		})},
		Entry{Title: "Surprise Me", Open: TrackLevel("Surprise Me", prov, func(context.Context) ([]playlist.Track, error) {
			return d.SurpriseStation()
		})},
	)
}
