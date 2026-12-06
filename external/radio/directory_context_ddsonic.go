// ddsonic (#297): directory lookups bounded by the caller's context, kept in
// their own file so upstream merges of provider.go stay small.

package radio

import (
	"context"

	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/provider"
)

var (
	_ provider.DirectoryTracksLoader  = (*Provider)(nil)
	_ provider.DirectoryCatalogLoader = (*Provider)(nil)
	_ provider.DirectorySearcher      = (*Provider)(nil)
	_ provider.DirectoryGenreBrowser  = (*Provider)(nil)
	_ provider.DirectoryGenreBrowser  = (*tagBrowser)(nil)
)

// SearchDirectoryContext searches the directory by station name and returns
// the playable results, most voted first, each as the track Tracks returns
// for that row of a catalog search. Unlike SearchCatalog it leaves the
// provider's search results alone, so concurrent callers cannot disturb one
// another or the radio pane.
func (p *Provider) SearchDirectoryContext(ctx context.Context, query string) ([]playlist.Track, error) {
	stations, err := StationsContext(ctx, StationQuery{Name: query, Order: SortVotes, Limit: searchLimit})
	if err != nil {
		return nil, err
	}
	stations = streamableStations(stations)
	tracks := make([]playlist.Track, len(stations))
	for i, s := range stations {
		tracks[i] = stationTrack(s)
	}
	return tracks, nil
}

// SearchStationTracksContext is SearchStationTracks, stopped when ctx ends.
func (p *Provider) SearchStationTracksContext(ctx context.Context, query string) ([]playlist.Track, error) {
	stations, err := StationsContext(ctx, StationQuery{Name: query, Order: SortVotes, Limit: searchLimit})
	if err != nil {
		return nil, err
	}
	return stationTracks(streamableStations(stations)), nil
}
