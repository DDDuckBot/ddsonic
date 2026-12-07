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

// StationEditor is implemented by Radio → Favorites when its provider can
// edit and remove the listener's own stations, the rows CustomStation
// names: e edits one, x removes one. Both wait for the disk: call them off
// the UI goroutine.
type StationEditor interface {
	// EditStation gives the station playing the stream at url the name
	// name and the stream at newURL, and returns it.
	EditStation(url, name, newURL string) (playlist.Track, error)
	// RemoveStation removes the station playing the stream at url.
	RemoveStation(url string) error
}

// editableStarredStations is Favorites over a provider that adds, edits
// and removes the listener's own stations.
type editableStarredStations struct {
	addableStarredStations
	StationEditor
}

// CustomStation reports whether e is one of the listener's own stations
// in Favorites, and the stream that is its identity there. A starred
// station is not one, even when radios.toml has its stream too.
func CustomStation(e Entry) (url string, ok bool) {
	if e.Track == nil || e.Detail != customStationMarker || e.ID != customStationID(e.Track.Path) {
		return "", false
	}
	return e.Track.Path, true
}

func customStationID(url string) string { return "custom:" + url }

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
			ID: customStationID(tracks[i].Path), Title: tracks[i].DisplayName(),
			Detail: customStationMarker, Track: &tracks[i],
		})
	}
	return entries
}

// StationImporter is implemented by Radio → Favorites when its provider
// imports stations as the listener's own: I in the list imports a file's,
// and E exports the list's stations.
type StationImporter interface {
	// ImportStations adds stations, each a Title and a stream Path, and
	// says how many it added, already had and left out as invalid. Either
	// all the new ones are saved or, with an error, none. It waits for
	// the disk: call it off the UI goroutine.
	ImportStations(stations []playlist.Track) (added, duplicate, invalid int, err error)
}

// importableStarredStations is Favorites over a provider that adds, edits,
// removes and imports the listener's own stations.
type importableStarredStations struct {
	editableStarredStations
	StationImporter
}
