// ddsonic: S sorts a source's favorite tracks (§11, #301): Local →
// Favorites → Tracks and Spotify's Favorites (its Liked Songs). They open
// Newest First, and S turns them Oldest First, A–Z and Z–A. Newest and
// Oldest are when each track was favorited, as its source records it, and
// nothing else: never a release date, a file's time or the time a sync read
// it. A row whose time is unknown is last both ways; a list with no known
// time offers A–Z and Z–A alone (LoadedSort). Kept in its own file so
// upstream merges stay conflict-free.

package library

import (
	"context"
	"slices"
	"time"

	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/provider"
)

// favoriteSorts is what makes a list of favorite tracks a SortableLevel.
type favoriteSorts struct{}

// Ranking implements SortableLevel: rows rank by when they were favorited.
func (favoriteSorts) Ranking() Ranking { return RankFavorited }

// Sorts implements SortableLevel: Newest First, Oldest First, A–Z, Z–A.
func (favoriteSorts) Sorts() []Sort { return sortsFavorites }

// NaturalSort implements SortableLevel: Newest First names itself.
func (favoriteSorts) NaturalSort() string { return "" }

// catalogFavoritesLevel is a catalog list of favorite tracks, reread when
// the catalog changes.
type catalogFavoritesLevel struct {
	catalogLevel
	favoriteSorts
}

// favoritesList is a top-level catalog list of favorite tracks.
func (b *catalogBrowser) favoritesList(title string, load func(ctx context.Context) ([]Entry, error)) Level {
	return &catalogFavoritesLevel{catalogLevel: catalogLevel{funcLevel{title, load}, b.provider, nil}}
}

// liveFavoritesLevel is a provider's favorite tracks read live, without a
// catalog; it may sign in, as the provider's other lists do.
type liveFavoritesLevel struct {
	signInLevel
	favoriteSorts
}

// plainFavoritesLevel is liveFavoritesLevel for a provider that does not
// sign in.
type plainFavoritesLevel struct {
	funcLevel
	favoriteSorts
}

// favoriteTracksLevel lists the favorite tracks load returns, each ranked
// by the time favorited returns for it; the zero time is unknown.
func favoriteTracksLevel(title string, prov playlist.Provider, load func(ctx context.Context) ([]playlist.Track, error), favorited func(playlist.Track) time.Time) Level {
	f := funcLevel{title, func(ctx context.Context) ([]Entry, error) {
		tracks, err := load(ctx)
		if err != nil {
			return nil, err
		}
		entries := trackEntries(tracks)
		times := make([]time.Time, len(tracks))
		for i, t := range tracks {
			times[i] = favorited(t)
		}
		rankByTime(entries, times)
		return favoriteSortKeys(entries), nil
	}}
	if a, ok := prov.(playlist.Authenticator); ok {
		return &liveFavoritesLevel{signInLevel: signInLevel{f, a}}
	}
	return &plainFavoritesLevel{funcLevel: f}
}

// favoriteSortKeys sets what A–Z sorts each track row by: its track's
// title, not the "Artist - Title" the row shows, with its artist to break
// a tie. Other rows keep their title.
func favoriteSortKeys(entries []Entry) []Entry {
	for i, e := range entries {
		if e.Track != nil {
			entries[i].SortTitle = e.Track.Title
			entries[i].Artist = e.Track.Artist
		}
	}
	return entries
}

// rankByTime ranks entries[i] by times[i], the latest highest, rows of one
// time alike; a zero time leaves the row's rank unknown. The ranks are the
// times' places among each other, so only their order is kept.
func rankByTime(entries []Entry, times []time.Time) {
	var known []time.Time
	for _, at := range times {
		if !at.IsZero() {
			known = append(known, at)
		}
	}
	slices.SortFunc(known, func(a, b time.Time) int { return a.Compare(b) })
	known = slices.CompactFunc(known, time.Time.Equal)
	for i, at := range times {
		if at.IsZero() {
			continue
		}
		n, _ := slices.BinarySearchFunc(known, at, func(a, b time.Time) int { return a.Compare(b) })
		entries[i].Rank = provider.Counted(n + 1)
	}
}

// spotifyLikedAt is when t was liked, as Spotify's response gave it
// (SpotifyLikedAtMeta); the zero time when it gave none or one that does
// not read.
func spotifyLikedAt(t playlist.Track) time.Time {
	at, err := time.Parse(time.RFC3339, t.Meta(SpotifyLikedAtMeta))
	if err != nil {
		return time.Time{}
	}
	return at
}
