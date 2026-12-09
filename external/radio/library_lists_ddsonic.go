// ddsonic: what the library needs to know about the radio lists it shows.
// Kept in its own file so upstream merges of the provider stay
// conflict-free.

package radio

import (
	"context"

	"github.com/bjarneo/cliamp/provider"
)

// StationLimit is how many of the directory's stations a country's or a
// tag's list and a directory search hold at most: the limit each query asks
// for (countryTrackLimit, tagTrackLimit, searchLimit, all the same). The
// library says above such a list that it is limited to it when the list
// came back that long (GenreStationsCapped, SearchStationsCapped). When the library lists the full directory, this
// goes, and so does the note.
func (*Provider) StationLimit() int {
	return countryTrackLimit
}

// rankedStations is stationTracks with each station's votes beside its
// track, for the library's popularity sorts (#297). Votes is the
// directory's "votes" field, the listeners' votes for the station over its
// life (not its clicks, nor its trend). The directory always sends it; a
// station listed without it would read as 0. The votes are not put in the
// track's ProviderMeta, which a favorite or a queued track saves.
func rankedStations(stations []CatalogStation) []provider.RankedTrack {
	tracks := stationTracks(stations)
	ranked := make([]provider.RankedTrack, len(tracks))
	for i := range tracks {
		ranked[i] = provider.RankedTrack{Track: tracks[i], Votes: provider.Counted(stations[i].Votes)}
		if stations[i].Bitrate > 0 { // 0 is the directory's "not reported"
			ranked[i].Bitrate = provider.Counted(stations[i].Bitrate)
		}
	}
	return ranked
}

// GenreStations is GenreTracks with each station's votes (#297).
// Implements provider.RankedGenreBrowser.
func (p *Provider) GenreStations(genreID, sortType string) ([]provider.RankedTrack, error) {
	stations, _, err := p.GenreStationsCapped(genreID, sortType)
	return stations, err
}

// GenreStationsCapped is GenreStations, saying too whether the limit cut
// the directory's reply. Implements provider.CappedGenreBrowser.
func (p *Provider) GenreStationsCapped(genreID, sortType string) ([]provider.RankedTrack, bool, error) {
	return p.GenreStationsCappedContext(context.Background(), genreID, sortType)
}

// GenreStationsCappedContext is GenreStationsCapped, stopped when ctx ends.
// Implements provider.DirectoryCappedGenreBrowser.
func (*Provider) GenreStationsCappedContext(ctx context.Context, genreID, sortType string) ([]provider.RankedTrack, bool, error) {
	stations, cut, err := placeStations(ctx, genreID, sortType)
	if err != nil {
		return nil, false, err
	}
	return rankedStations(stations), cut, nil
}

// GenreStations is GenreTracks with each station's votes (#297).
// Implements provider.RankedGenreBrowser.
func (b *tagBrowser) GenreStations(tag, sortType string) ([]provider.RankedTrack, error) {
	stations, _, err := b.GenreStationsCapped(tag, sortType)
	return stations, err
}

// GenreStationsCapped is GenreStations, saying too whether the limit cut
// a reply of the directory's. Implements provider.CappedGenreBrowser.
func (b *tagBrowser) GenreStationsCapped(tag, sortType string) ([]provider.RankedTrack, bool, error) {
	return b.GenreStationsCappedContext(context.Background(), tag, sortType)
}

// GenreStationsCappedContext is GenreStationsCapped, stopped when ctx
// ends. Implements provider.DirectoryCappedGenreBrowser.
func (b *tagBrowser) GenreStationsCappedContext(ctx context.Context, tag, sortType string) ([]provider.RankedTrack, bool, error) {
	stations, cut, err := b.tagStations(ctx, tag, sortType)
	if err != nil {
		return nil, false, err
	}
	return rankedStations(stations), cut, nil
}
