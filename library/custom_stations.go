package library

// ddsonic: the listener's own stations, from radios.toml, in Radio →
// Favorites. Favorites is the one list of the stations the listener keeps:
// the directory stations they starred, the channels they favorited and the
// stations they added themselves. An added station is no directory
// station: f does not apply to it, and its row says it is the listener's.

import "github.com/bjarneo/cliamp/playlist"

// customStations is implemented by radio providers that keep the
// listener's own stations.
type customStations interface {
	CustomStationTracks() []playlist.Track
}

// StationAdder is implemented by Radio → Favorites when its provider can
// add a station of the listener's own: a in the list adds one.
type StationAdder interface {
	// AddStation saves the station named name, playing the stream at url,
	// and returns it. It waits for the disk: call it off the UI goroutine.
	AddStation(name, url string) (playlist.Track, error)
}

// addableStarredStations is Favorites over a provider that adds stations.
type addableStarredStations struct {
	*starredStationsLevel
	StationAdder
}

// customStationMarker is an added station's Detail, which tells it apart
// from a starred one in Favorites.
const customStationMarker = "custom station"

// customStationEntries is the rows of the listener's own stations, leaving
// out a stream that listed already has, so a station both starred and added
// is listed once, as the starred station.
func customStationEntries(tracks []playlist.Track, listed []Entry) []Entry {
	seen := make(map[string]bool, len(listed)+len(tracks))
	for _, e := range listed {
		if e.Track != nil {
			seen[e.Track.Path] = true
		}
	}
	var entries []Entry
	for i := range tracks {
		if tracks[i].Path == "" || seen[tracks[i].Path] {
			continue
		}
		seen[tracks[i].Path] = true
		entries = append(entries, Entry{
			ID: "custom:" + tracks[i].Path, Title: tracks[i].DisplayName(),
			Detail: customStationMarker, Track: &tracks[i],
		})
	}
	return entries
}
