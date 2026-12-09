package provider

// ddsonic: cancellable directory lookups (#297). A provider whose lookups
// query a remote directory (Radio Browser) implements these beside its plain
// methods, so that whoever asked can stop the request: the listener leaving
// a view, a newer request replacing it, or an IPC client cancelling its job.
// Callers use the plain method when a provider implements none of them.

import (
	"context"

	"github.com/bjarneo/cliamp/playlist"
)

// DirectoryTracksLoader is Tracks bounded by ctx. A provider that implements
// it may answer from a remote directory; callers holding a control loop run
// it off that loop.
type DirectoryTracksLoader interface {
	TracksContext(ctx context.Context, id string) ([]playlist.Track, error)
}

// DirectoryCatalogLoader is CatalogLoader.LoadCatalogPage bounded by ctx.
// A context that has already ended sends no request and adds nothing; a
// cancellation that arrives once the page is in may still leave it added.
type DirectoryCatalogLoader interface {
	LoadCatalogPageContext(ctx context.Context, offset, limit int) (added int, err error)
}

// DirectorySearcher searches the directory and returns one track per
// result, most relevant first, without touching the provider's own search
// results (CatalogSearcher). Each track is the one Tracks would return for
// that result's row.
type DirectorySearcher interface {
	SearchDirectoryContext(ctx context.Context, query string) ([]playlist.Track, error)
}

// DirectoryGenreBrowser is GenreBrowser's lookups bounded by ctx.
type DirectoryGenreBrowser interface {
	GenresContext(ctx context.Context) ([]GenreInfo, error)
	GenreTracksContext(ctx context.Context, genreID, sortType string) ([]playlist.Track, error)
}

// DirectoryCappedGenreBrowser is CappedGenreBrowser bounded by ctx: a
// category's stations, each with its votes, and whether the directory's
// limit cut them.
type DirectoryCappedGenreBrowser interface {
	GenreStationsCappedContext(ctx context.Context, genreID, sortType string) (stations []RankedTrack, cut bool, err error)
}

// DirectoryIndex is a category index the persistent station directory keeps
// locally: once a directory is imported, a provider's category route lists
// it from there instead of asking the directory online.
type DirectoryIndex int

const (
	// NoDirectoryIndex is a route the persistent directory has no index of.
	NoDirectoryIndex DirectoryIndex = iota
	// DirectoryCountries is the stations' countries, by ISO 3166-1 code.
	DirectoryCountries
	// DirectoryTags is the stations' tags, each as the directory stores it.
	DirectoryTags
)

// DirectoryFacet is one category of a DirectoryIndex and how many stations
// of the persistent directory it holds.
type DirectoryFacet struct {
	Value    string
	Stations int
}

// DirectoryIndexer is a provider whose category routes (BrowseEntries) the
// persistent station directory indexes locally. DirectoryIndexFor names
// the index of a browse entry's route; DirectoryGenres is that index's
// facets as the route's categories, named, grouped and marked as the
// route's online categories are, without asking anything online. A
// category's ID is its facet's Value, which selects its stations.
type DirectoryIndexer interface {
	DirectoryIndexFor(entryID string) DirectoryIndex
	DirectoryGenres(index DirectoryIndex, facets []DirectoryFacet) []GenreInfo
}
