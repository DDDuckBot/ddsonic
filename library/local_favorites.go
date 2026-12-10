package library

// ddsonic: Local → Favorites (#324), ddsonic's own favorite tracks and albums
// of the local library (favorites.Local). A favorite is the local catalog's
// identity of its track (the file's path) or album (its folder and title),
// so it lasts through rescans, and its rows are the catalog's own: a
// favorite track plays as it does in its album, a favorite album opens as
// it does in Albums. A favorite the library no longer has stays, marked,
// until f removes it; nothing removes one for the listener.

import (
	"context"
	"fmt"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/favorites"
	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/provider"
)

// NotInLibrary is the detail of a favorite the library does not have now:
// its file was deleted, moved or renamed and a rescan saw it go.
const NotInLibrary = "not in library"

// localTrackFavorite is what f favorites on a Local track's row; nil for
// another source's track.
func localTrackFavorite(t catalog.Track) *favorites.LocalItem {
	if t.Ref.Provider != catalog.Local {
		return nil
	}
	return &favorites.LocalItem{Kind: favorites.LocalTrack, ID: t.Ref.ProviderID, Title: CleanText(t.Title), Artist: CleanText(t.Artist)}
}

// localAlbumFavorite is what f favorites on a Local album's row.
func localAlbumFavorite(a catalog.Album) *favorites.LocalItem {
	if a.Ref.Provider != catalog.Local {
		return nil
	}
	return &favorites.LocalItem{Kind: favorites.LocalAlbum, ID: a.Ref.ProviderID, Title: CleanText(a.Title), Artist: CleanText(a.Artist)}
}

// localFavoritesMenu is Local → Favorites: Tracks, then Albums. Both are
// catalog lists of Local, reread when an index lands or f changes them.
func (b *catalogBrowser) localFavoritesMenu(favs *favorites.Local) Level {
	return Menu(FavoritesTitle,
		Entry{ID: DestTracks, Title: "Tracks", Open: b.favoritesList("Tracks", b.localFavoriteTracks(favs))},
		Entry{ID: DestAlbums, Title: "Albums", Open: b.albumsList("Albums", b.localFavoriteAlbums(favs))},
	)
}

// localFavoriteTracks lists the favorite tracks, the newest favorite first,
// as Spotify's Favorites list its liked songs. The store keeps no times:
// its saved order, each new favorite added last, is the order they were
// favorited in, and ranks them for Newest and Oldest First (§11). The
// favorites.toml entries a startup brings in are saved before the rest,
// in that file's own order; one the library finds only at a later startup
// goes before those brought in earlier.
func (b *catalogBrowser) localFavoriteTracks(favs *favorites.Local) func(context.Context) ([]Entry, error) {
	return func(ctx context.Context) ([]Entry, error) {
		items, err := favs.Items(favorites.LocalTrack)
		if err != nil {
			return nil, err
		}
		if len(items) == 0 {
			return []Entry{{Title: "No favorite tracks yet. Press f on a track to add it."}}, nil
		}
		found := map[string]catalog.Track{}
		if finder, ok := b.cat.(catalog.TrackFinder); ok {
			refs := make([]catalog.Ref, len(items))
			for i, it := range items {
				refs[i] = catalog.Ref{Provider: catalog.Local, ProviderID: it.ID}
			}
			tracks, err := finder.TracksByRef(ctx, refs)
			if err != nil {
				return nil, err
			}
			for _, t := range tracks {
				found[t.Ref.ProviderID] = t
			}
		}
		entries := make([]Entry, 0, len(items))
		for i := len(items) - 1; i >= 0; i-- {
			it := items[i]
			e := missingLocalFavorite(it)
			if t, ok := found[it.ID]; ok {
				e = catalogTrackEntries([]catalog.Track{t})[0]
			} else {
				e.SortTitle, e.Artist = it.Title, it.Artist
			}
			e.Rank = provider.Counted(i + 1)
			entries = append(entries, e)
		}
		return favoriteSortKeys(entries), nil
	}
}

// localFavoriteAlbums lists the favorite albums Album A–Z, as Albums opens,
// each the row Albums has for it; S sorts them as it sorts Albums.
func (b *catalogBrowser) localFavoriteAlbums(favs *favorites.Local) func(context.Context) ([]Entry, error) {
	return func(ctx context.Context) ([]Entry, error) {
		items, err := favs.Items(favorites.LocalAlbum)
		if err != nil {
			return nil, err
		}
		if len(items) == 0 {
			return []Entry{{Title: "No favorite albums yet. Press f on an album to add it."}}, nil
		}
		albums, err := b.cat.Albums(ctx, catalog.Local, catalog.ByTitle)
		if err != nil {
			return nil, err
		}
		byID := make(map[string]catalog.Album, len(albums))
		for _, a := range albums {
			byID[a.Ref.ProviderID] = a
		}
		entries := make([]Entry, 0, len(items))
		for _, it := range items {
			if a, ok := byID[it.ID]; ok {
				entries = append(entries, albumSortKeys(b.localAlbumEntry(a), a))
				continue
			}
			e := missingLocalFavorite(it)
			e.Artist = it.Artist
			entries = append(entries, e)
		}
		return sortedByName(entries, func(e Entry) string { return e.Title }, func(e Entry) string { return e.LocalFavorite.ID }), nil
	}
}

// missingLocalFavorite is the row of a favorite the library does not have:
// what it showed when favorited, marked. Enter says it is not in the
// library; f removes it.
func missingLocalFavorite(it favorites.LocalItem) Entry {
	item := it
	return Entry{
		ID: "missing:" + string(it.Kind) + ":" + it.ID, Title: it.Title, Detail: NotInLibrary, LocalFavorite: &item,
		Play: func(context.Context) ([]playlist.Track, error) {
			return nil, notInLibrary(fmt.Errorf("%s %q: %w", it.Kind, it.Title, catalog.ErrNotFound))
		},
	}
}
