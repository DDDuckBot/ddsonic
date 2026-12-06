// ddsonic: the numbers the library's popularity sorts rank by (#297). Kept
// in its own file so upstream merges stay conflict-free.

package provider

import "github.com/bjarneo/cliamp/playlist"

// Count is a number a source reported, such as a station's votes or a
// category's stations. Known false means the source gave none, which is not
// zero: a list ranks no row by a count it was never told.
type Count struct {
	N     int
	Known bool
}

// Counted is the Count of a number the source reported.
func Counted(n int) Count { return Count{N: n, Known: true} }

// RankedTrack is a station as a directory lists it, with the directory's
// vote count for it. The votes stay beside the track, never in its
// ProviderMeta, so they are not saved with a favorite or a queued track.
type RankedTrack struct {
	Track playlist.Track
	Votes Count
}

// RankedGenreBrowser is a GenreBrowser that can list a category's stations
// with each one's votes. GenreStations makes the same request GenreTracks
// does.
type RankedGenreBrowser interface {
	GenreStations(genreID, sortType string) ([]RankedTrack, error)
}
