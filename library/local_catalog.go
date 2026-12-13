package library

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/favorites"
	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/provider"
)

// LocalCatalog returns the Local menu. Albums, Artists and Discover's lists
// come from the catalog's index of dir, so they open instantly; Folders
// opens the file browser; Playlists are the local provider's saved
// playlists. Every catalog level reloads when an index of the folder lands.
//
// With favs, Local opens on Favorites (ddsonic #324): the favorite tracks
// and albums, read through the same catalog. Without, it has none.
//
// Discover (ddsonic #326) holds Genres, the same list Local's menu had,
// then Surprise Me (local_discover_ddsonic.go).
func LocalCatalog(cat catalog.Catalog, prov playlist.Provider, dir string, favs *favorites.Local) Level {
	b := localBrowser(cat, prov, dir)
	var favorite *Entry
	if favs != nil {
		favorite = &Entry{ID: DestFavorites, Title: FavoritesTitle, Open: b.localFavoritesMenu(favs)}
	}
	genres := b.sortedList("Genres", sortsByName, b.localGenres)
	return localWith(prov, favorite,
		Entry{ID: DestAlbums, Title: "Albums", Open: b.albumsList("Albums", b.localAlbums)},
		Entry{ID: DestArtists, Title: "Artists", Open: b.sortedList("Artists", sortsAlphabetical, b.localArtists)},
		Entry{ID: DestDiscover, Title: "Discover", Open: b.localDiscover(genres, favs)},
	)
}

func localBrowser(cat catalog.Catalog, prov playlist.Provider, dir string) *catalogBrowser {
	return &catalogBrowser{cat: cat, prov: prov, provider: catalog.Local,
		pending: "Indexing your music… (press r to retry if this persists)",
		none:    "No music found in " + dir}
}

func (b *catalogBrowser) localAlbums(ctx context.Context) ([]Entry, error) {
	albums, err := b.cat.Albums(ctx, b.provider, catalog.ByTitle)
	if err != nil {
		return nil, err
	}
	indexed := len(albums) > 0
	albums = slices.DeleteFunc(albums, placeholderAlbum)
	entries := b.localAlbumEntries(albums)
	for i, a := range albums {
		entries[i] = albumSortKeys(entries[i], a)
	}
	if indexed {
		return entries, nil // music indexed, even when no album is listed
	}
	return b.syncingPlaceholder(ctx, entries)
}

// placeholderAlbum reports whether a's title stands for no album: a lone
// "-", as some taggers write (ddsonic #350). Albums and Random Album leave
// it out. It is still a catalog album, listed under its artists and genres
// and found by Search, so its tracks stay reachable there, in Folders, and
// play as before. Blank tags never reach a title: localsrc names those
// albums by their folder.
func placeholderAlbum(a catalog.Album) bool {
	return strings.TrimSpace(a.Title) == "-"
}

func (b *catalogBrowser) localAlbumEntries(albums []catalog.Album) []Entry {
	entries := make([]Entry, len(albums))
	for i, a := range albums {
		entries[i] = b.localAlbumEntry(a)
	}
	return entries
}

func (b *catalogBrowser) localAlbumEntry(a catalog.Album) Entry {
	detail := a.Artist
	if a.Year > 0 {
		detail = fmt.Sprintf("%s · %d", detail, a.Year)
	}
	return Entry{ID: catalogID(a.ID), Title: a.Title, Detail: detail, LocalFavorite: localAlbumFavorite(a), Open: b.list(a.Title, func(ctx context.Context) ([]Entry, error) {
		tracks, _, err := b.cat.AlbumTracksByRef(ctx, a.Ref)
		if err != nil {
			return nil, notInLibrary(err)
		}
		entries := catalogTrackEntries(tracks)
		fillLocalAlbumDurations(ctx, entries)
		return entries, nil
	})}
}

func (b *catalogBrowser) localArtists(ctx context.Context) ([]Entry, error) {
	artists, err := b.cat.Artists(ctx, b.provider)
	if err != nil {
		return nil, err
	}
	entries := make([]Entry, len(artists))
	for i, a := range artists {
		entries[i] = b.localArtistEntry(a)
	}
	return b.syncingPlaceholder(ctx, entries)
}

func (b *catalogBrowser) localArtistEntry(a catalog.Artist) Entry {
	return Entry{ID: catalogID(a.ID), Title: a.Name, Open: b.list(a.Name, func(ctx context.Context) ([]Entry, error) {
		albums, err := b.cat.ArtistAlbumsByRef(ctx, a.Ref)
		if err != nil {
			return nil, notInLibrary(err)
		}
		return b.localAlbumEntries(albums), nil
	})}
}

func (b *catalogBrowser) localGenres(ctx context.Context) ([]Entry, error) {
	genres, err := b.cat.Genres(ctx, b.provider)
	if err != nil {
		return nil, err
	}
	entries := make([]Entry, len(genres))
	for i, g := range genres {
		// Rank is the albums the catalog counts in the genre, which the row
		// shows and S ranks by (#301).
		entries[i] = Entry{ID: g.Name, Title: g.Name, Detail: albumCount(g.AlbumCount), Rank: provider.Counted(g.AlbumCount), Open: b.list(g.Name, func(ctx context.Context) ([]Entry, error) {
			albums, err := b.cat.GenreAlbums(ctx, b.provider, g.Name)
			if err != nil {
				return nil, err
			}
			return b.localAlbumEntries(albums), nil
		})}
	}
	return b.syncingPlaceholder(ctx, entries)
}

func albumCount(n int) string {
	if n == 1 {
		return "1 album"
	}
	return fmt.Sprintf("%d albums", n)
}

// trackCount is a playlist row's count, "1 track" or "n tracks".
func trackCount(n int) string {
	if n == 1 {
		return "1 track"
	}
	return fmt.Sprintf("%d tracks", n)
}
