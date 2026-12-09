package library

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/provider"
)

// catalogLevel is a top-level list read from the catalog, so it loads
// instantly and offline. The UI reloads it when a sync of its provider
// lands. Levels beneath it (album tracks, discographies) are ordinary levels:
// some read the network, and a sync must not re-run those.
type catalogLevel struct {
	funcLevel
	provider string
	note     []string // what the list holds, when its title could mislead
}

func (l *catalogLevel) CatalogProvider() string { return l.provider }

// Note implements NotedLevel; most lists have none.
func (l *catalogLevel) Note(bool) []string { return l.note }

// catalogAlbumsLevel is a catalog Albums list. S sorts it (SortableLevel):
// it opens Album A–Z, and its order is the open list's alone. ddsonic: #301.
type catalogAlbumsLevel struct {
	catalogLevel
}

// Ranking implements SortableLevel: albums rank by release year.
func (*catalogAlbumsLevel) Ranking() Ranking { return RankRelease }

// Sorts implements SortableLevel.
func (*catalogAlbumsLevel) Sorts() []Sort { return sortsAlbums }

// NaturalSort implements SortableLevel: the catalog's own order is Album
// A–Z, which S names itself.
func (*catalogAlbumsLevel) NaturalSort() string { return "" }

// catalogSortedLevel is a catalog list of categories S sorts: Artists
// (A–Z and Z–A) and Local Genres (by name and by how many albums). It opens
// A–Z. ddsonic: #301.
type catalogSortedLevel struct {
	catalogLevel
	sorts []Sort
}

// Ranking implements SortableLevel: categories rank by their albums.
func (*catalogSortedLevel) Ranking() Ranking { return RankAlbums }

// Sorts implements SortableLevel.
func (l *catalogSortedLevel) Sorts() []Sort { return l.sorts }

// NaturalSort implements SortableLevel: the list opens A–Z.
func (*catalogSortedLevel) NaturalSort() string { return "" }

// albumSortKeys sets what S sorts album row e by: its artist and the
// release year its source gave, unknown when none.
func albumSortKeys(e Entry, a catalog.Album) Entry {
	e.Artist = a.Artist
	if a.Year > 0 {
		e.Rank = provider.Counted(a.Year)
	}
	return e
}

// SyncedSource is a provider the catalog syncs, as its menu needs it.
// Collections are what its sync provides (catalog.Collection*): the menu
// offers a list for each, so a source that has no albums shows none.
type SyncedSource struct {
	Provider    string // catalog provider name, e.g. catalog.Spotify
	Title       string // menu title, e.g. "Spotify"
	Collections []string
	// Player plays the source's tracks and fills gaps the catalog cannot:
	// an album whose tracks are not cached (when the catalog is no
	// catalog.AlbumTrackFetcher), a playlist whose items could not be
	// synced, and an artist's full discography, which only its live API has.
	Player playlist.Provider
	// LikedTitle names the liked list; FavoritesTitle when empty.
	LikedTitle string
	// AlbumDates reads when each saved album joined the library, by
	// catalog album ID, from the catalog alone; nil dates when they are
	// not the provider's own. A nil AlbumDates offers no date orders.
	// ddsonic: #294.
	AlbumDates func(ctx context.Context) (map[int64]time.Time, error)
	// LikedDates reads when each liked track was liked, by catalog track
	// ID, from the catalog alone; nil dates when they are not the
	// provider's own. A nil LikedDates offers no date orders: the liked
	// list then sorts A–Z and Z–A only. ddsonic: §11, #301.
	LikedDates func(ctx context.Context) (map[int64]time.Time, error)
}

// SyncedMenu returns a synced source's menu, backed by the catalog. It
// offers, in this order (ddsonic, Omakase III), the liked list (Favorites),
// Playlists, Albums and Artists, each only if the source syncs that
// collection.
func SyncedMenu(cat catalog.Catalog, src SyncedSource) Level {
	b := syncedBrowser(cat, src)
	liked := cmp.Or(src.LikedTitle, FavoritesTitle)
	lists := []struct {
		collection string
		entry      Entry
	}{
		{catalog.CollectionLiked, Entry{ID: DestFavorites, Title: liked, Open: b.favoritesList(liked, b.liked)}},
		{catalog.CollectionPlaylists, Entry{ID: DestPlaylists, Title: "Playlists", Open: b.list("Playlists", b.playlists)}},
		{catalog.CollectionAlbums, Entry{ID: DestAlbums, Title: "Albums", Open: b.albumsList("Albums", b.albums)}},
		{catalog.CollectionArtists, Entry{ID: DestArtists, Title: "Artists", Open: b.sortedList("Artists", sortsAlphabetical, b.artists)}},
	}
	var entries []Entry
	for _, l := range lists {
		if slices.Contains(src.Collections, l.collection) {
			entries = append(entries, l.entry)
		}
	}
	return &sourceMenu{Menu(src.Title, entries...), src.Provider}
}

// sourceMenu is a synced source's menu (SourceMenu).
type sourceMenu struct {
	Level
	provider string
}

func (m *sourceMenu) SourceProvider() string { return m.provider }

// pinRows implements staticLevel: a synced source's menu is a Menu.
func (m *sourceMenu) pinRows() []Entry {
	rows, _ := staticRows(m.Level)
	return rows
}

func syncedBrowser(cat catalog.Catalog, src SyncedSource) *catalogBrowser {
	return &catalogBrowser{cat: cat, prov: src.Player, provider: src.Provider, albumDates: src.AlbumDates, likedDates: src.LikedDates,
		pending: "Syncing your library… (press r to retry if this persists)"}
}

// catalogBrowser builds one provider's catalog-backed levels and entries,
// for its browse menu and for search results.
type catalogBrowser struct {
	cat      catalog.Catalog
	prov     playlist.Provider
	provider string
	pending  string // shown in an empty list before the first sync
	none     string // shown in an empty list after it; "" shows nothing
	// albumDates reads the saved albums' added dates (SyncedSource).
	albumDates func(ctx context.Context) (map[int64]time.Time, error)
	// likedDates reads the liked tracks' dates (SyncedSource).
	likedDates func(ctx context.Context) (map[int64]time.Time, error)
}

// albumsList is the albums list, which S sorts.
func (b *catalogBrowser) albumsList(title string, load func(ctx context.Context) ([]Entry, error)) Level {
	return &catalogAlbumsLevel{catalogLevel{funcLevel{title, load}, b.provider, nil}}
}

// sortedList is a top-level catalog list S sorts in sorts, refreshed after
// syncs. ddsonic: #301.
func (b *catalogBrowser) sortedList(title string, sorts []Sort, load func(ctx context.Context) ([]Entry, error)) Level {
	return &catalogSortedLevel{catalogLevel{funcLevel{title, load}, b.provider, nil}, sorts}
}

// list is a top-level catalog list, refreshed after syncs.
func (b *catalogBrowser) list(title string, load func(ctx context.Context) ([]Entry, error)) Level {
	return b.notedList(title, nil, load)
}

// notedList is a list with a note saying what it holds.
func (b *catalogBrowser) notedList(title string, note []string, load func(ctx context.Context) ([]Entry, error)) Level {
	return &catalogLevel{funcLevel{title, load}, b.provider, note}
}

// level is a level beneath the lists. It may fall back to the provider, so
// it offers sign-in and is not reloaded by syncs.
func (b *catalogBrowser) level(title string, load func(ctx context.Context) ([]Entry, error)) Level {
	return providerLevel(title, b.prov, load)
}

// cachedLevel is a level beneath the lists that a sync rereads from the
// catalog alone (library.CachedLevel); like level, it may fall back to the
// provider and offers sign-in.
func (b *catalogBrowser) cachedLevel(title string, load func(ctx context.Context) ([]Entry, error),
	cached func(ctx context.Context) ([]Entry, bool, error)) Level {
	l := cachedFuncLevel{funcLevel{title, load}, b.provider, cached}
	if a, ok := b.prov.(playlist.Authenticator); ok {
		return &cachedSignInLevel{l, a}
	}
	return &l
}

type cachedFuncLevel struct {
	funcLevel
	provider string
	cached   func(ctx context.Context) ([]Entry, bool, error)
}

func (l *cachedFuncLevel) CachedProvider() string { return l.provider }
func (l *cachedFuncLevel) LoadCached(ctx context.Context) ([]Entry, bool, error) {
	return l.cached(ctx)
}

type cachedSignInLevel struct {
	cachedFuncLevel
	auth playlist.Authenticator
}

func (l *cachedSignInLevel) Authenticator() playlist.Authenticator { return l.auth }

// cachedRows turns a catalog reread's error into its result: an entity a
// sync removed reports so in place of its rows; any other failure leaves the
// rows shown.
func cachedRows(err error) ([]Entry, bool, error) {
	if errors.Is(err, catalog.ErrNotFound) {
		return nil, true, notInLibrary(err)
	}
	return nil, false, nil
}

// syncingPlaceholder stands in for an empty list: before the first sync has
// finished, so an empty cache reads as "coming" rather than "you have none",
// and after it when the browser names what is missing.
func (b *catalogBrowser) syncingPlaceholder(ctx context.Context, entries []Entry) ([]Entry, error) {
	if len(entries) > 0 {
		return entries, nil
	}
	status, err := b.cat.SyncStatus(ctx, b.provider)
	if err != nil {
		return nil, err
	}
	for _, st := range status {
		if !st.LastSuccess.IsZero() {
			if b.none != "" {
				return []Entry{{Title: b.none}}, nil
			}
			return entries, nil
		}
	}
	return []Entry{{Title: b.pending, Intent: IntentPending, Source: b.provider}}, nil
}

func (b *catalogBrowser) albums(ctx context.Context) ([]Entry, error) {
	albums, err := b.cat.Albums(ctx, b.provider, catalog.ByTitle)
	if err != nil {
		return nil, err
	}
	// The dates are read after the albums, with the version that wrote
	// them (spotifysrc.AlbumDates): a sync landing between the two reads
	// can only bring dates of this build's rules, and an album it added is
	// undated until the reload that sync brings.
	var added map[int64]time.Time
	if b.albumDates != nil {
		if added, err = b.albumDates(ctx); err != nil {
			return nil, err
		}
	}
	entries := make([]Entry, len(albums))
	for i, a := range albums {
		entries[i] = albumSortKeys(b.albumEntry(a, a.Artist), a)
		entries[i].Added = added[a.ID]
	}
	return b.syncingPlaceholder(ctx, entries)
}

func (b *catalogBrowser) albumEntry(a catalog.Album, detail string) Entry {
	cached := func(ctx context.Context) ([]Entry, bool, error) {
		tracks, cached, err := b.cat.AlbumTracksByRef(ctx, a.Ref)
		if err != nil {
			return cachedRows(err)
		}
		if !cached {
			return nil, false, nil // the rows were fetched live
		}
		return catalogTrackEntries(tracks), true, nil
	}
	return Entry{ID: catalogID(a.ID), Title: a.Title, Detail: detail, Open: b.cachedLevel(a.Title, func(ctx context.Context) ([]Entry, error) {
		tracks, cached, err := b.cat.AlbumTracksByRef(ctx, a.Ref)
		if err != nil {
			return nil, notInLibrary(err)
		}
		if cached {
			return catalogTrackEntries(tracks), nil
		}
		// Not cached yet: fetch and cache it, or at least show it live.
		if f, ok := b.cat.(catalog.AlbumTrackFetcher); ok {
			fetched, err := f.FetchAlbumTracks(ctx, a)
			if err != nil {
				return nil, err
			}
			return catalogTrackEntries(fetched), nil
		}
		loader, ok := b.prov.(provider.AlbumTrackLoader)
		if !ok {
			return catalogTrackEntries(tracks), nil
		}
		live, err := loader.AlbumTracks(a.Ref.ProviderID)
		if err != nil {
			return nil, err
		}
		return trackEntries(live), nil
	}, cached)}
}

func (b *catalogBrowser) artists(ctx context.Context) ([]Entry, error) {
	artists, err := b.cat.Artists(ctx, b.provider)
	if err != nil {
		return nil, err
	}
	entries := make([]Entry, len(artists))
	for i, a := range artists {
		entries[i] = b.artistEntry(a)
	}
	return b.syncingPlaceholder(ctx, entries)
}

func (b *catalogBrowser) artistEntry(a catalog.Artist) Entry {
	ab, live := b.prov.(provider.ArtistBrowser)
	// The page is the albums the catalog knows, at once, and for a provider
	// with a live discography a row that loads it when chosen. When the
	// catalog has none of the artist's albums the page is the provider's
	// list itself (fromProvider), which a sync leaves alone.
	var fromProvider atomic.Bool
	page := func(albums []catalog.Album) []Entry {
		entries := b.catalogArtistAlbums(albums)
		if live {
			entries = append(entries, b.discographyRow(ab, a))
		}
		return entries
	}
	load := func(ctx context.Context) ([]Entry, error) {
		albums, err := b.cat.ArtistAlbumsByRef(ctx, a.Ref)
		if live && (errors.Is(err, catalog.ErrNotFound) || err == nil && len(albums) == 0) {
			fromProvider.Store(true)
			return liveDiscography(b.prov, ab, a)
		}
		if err != nil {
			return nil, notInLibrary(err)
		}
		fromProvider.Store(false)
		return page(albums), nil
	}
	cached := func(ctx context.Context) ([]Entry, bool, error) {
		// The provider's full list stays, even once the catalog has some
		// of the albums: reopening the page shows the catalog first.
		if fromProvider.Load() {
			return nil, false, nil
		}
		albums, err := b.cat.ArtistAlbumsByRef(ctx, a.Ref)
		if err != nil {
			return cachedRows(err)
		}
		return page(albums), true, nil
	}
	return Entry{ID: catalogID(a.ID), Title: a.Name, Open: b.cachedLevel(a.Name, load, cached)}
}

// discographyRow opens the artist's full discography, loaded from the
// provider when chosen.
func (b *catalogBrowser) discographyRow(ab provider.ArtistBrowser, a catalog.Artist) Entry {
	return Entry{ID: "discography:" + a.Ref.ProviderID, Title: "Full discography…",
		Open: b.level("Full discography", func(context.Context) ([]Entry, error) {
			return liveDiscography(b.prov, ab, a)
		})}
}

// liveDiscography is the artist's albums and singles as the provider lists
// them.
func liveDiscography(prov playlist.Provider, ab provider.ArtistBrowser, a catalog.Artist) ([]Entry, error) {
	albums, err := ab.ArtistAlbums(a.Ref.ProviderID)
	if err != nil {
		return nil, err
	}
	return artistAlbumEntries(prov, albums), nil
}

// notInLibrary explains an entity a listed action can no longer find. The
// actions read their entity by ref, never by the ID it was listed with: a
// sync may have removed it since, and SQLite may have given its old ID to
// another entity, which the action must not open in its place.
func notInLibrary(err error) error {
	if errors.Is(err, catalog.ErrNotFound) {
		return fmt.Errorf("no longer in the library: %w", err)
	}
	return err
}

func (b *catalogBrowser) catalogArtistAlbums(albums []catalog.Album) []Entry {
	entries := make([]Entry, len(albums))
	for i, al := range albums {
		entries[i] = b.albumEntry(al, yearDetail(al.Year))
	}
	return entries
}

func (b *catalogBrowser) playlists(ctx context.Context) ([]Entry, error) {
	pls, err := b.cat.Playlists(ctx, b.provider)
	if err != nil {
		return nil, err
	}
	entries := make([]Entry, len(pls))
	for i, p := range pls {
		entries[i] = b.playlistEntry(p)
	}
	return b.syncingPlaceholder(ctx, entries)
}

func (b *catalogBrowser) playlistEntry(p catalog.Playlist) Entry {
	// The listener's own playlists, listed first, have no heading: the
	// breadcrumb already names them; followed playlists keep theirs (#318).
	section := SpotifyFollowedPlaylistsSection
	if p.Own {
		section = ""
	}
	// fetchedLive records whether the rows shown came from the provider: an
	// empty catalog list then means the sync could not read the playlist,
	// and the live rows stay; otherwise empty is the playlist now.
	var fetchedLive atomic.Bool
	cached := func(ctx context.Context) ([]Entry, bool, error) {
		tracks, err := b.cat.PlaylistTracksByRef(ctx, p.Ref)
		if err != nil {
			return cachedRows(err)
		}
		if len(tracks) == 0 && fetchedLive.Load() {
			return nil, false, nil
		}
		fetchedLive.Store(false)
		return catalogTrackEntries(tracks), true, nil
	}
	e := Entry{ID: catalogID(p.ID), Title: p.Name, Section: section, Open: b.cachedLevel(p.Name, func(ctx context.Context) ([]Entry, error) {
		tracks, err := b.cat.PlaylistTracksByRef(ctx, p.Ref)
		if err != nil {
			return nil, notInLibrary(err)
		}
		// Items the sync could not read (Spotify refuses some followed
		// playlists) are fetched live instead.
		if len(tracks) == 0 && p.TrackCount > 0 {
			live, err := b.prov.Tracks(p.Ref.ProviderID)
			if err != nil {
				return nil, err
			}
			fetchedLive.Store(true)
			return trackEntries(live), nil
		}
		fetchedLive.Store(false)
		return catalogTrackEntries(tracks), nil
	}, cached)}
	if p.TrackCount > 0 {
		e.Detail = fmt.Sprintf("%d tracks", p.TrackCount)
	}
	return e
}

func (b *catalogBrowser) liked(ctx context.Context) ([]Entry, error) {
	tracks, err := b.cat.LikedTracks(ctx, b.provider)
	if err != nil {
		return nil, err
	}
	// The dates are read after the tracks, as the albums' are: a track a
	// sync adds between the two reads is undated until that sync's reload.
	var liked map[int64]time.Time
	if b.likedDates != nil {
		if liked, err = b.likedDates(ctx); err != nil {
			return nil, err
		}
	}
	entries := catalogTrackEntries(tracks)
	times := make([]time.Time, len(tracks))
	for i, t := range tracks {
		times[i] = liked[t.ID]
	}
	rankByTime(entries, times)
	return b.syncingPlaceholder(ctx, favoriteSortKeys(entries))
}

func catalogID(id int64) string { return strconv.FormatInt(id, 10) }

// PlayableTrack converts a catalog track into what the player plays. The
// path is the provider's playable URI, so playback routes through the
// provider exactly as it does for live browsing.
func PlayableTrack(t catalog.Track) playlist.Track {
	return playlist.Track{
		Path:         t.PlayableURI,
		Title:        CleanText(t.Title),
		Artist:       CleanText(t.Artist),
		Album:        CleanText(t.AlbumTitle),
		AlbumArtURL:  t.ArtworkURL,
		Year:         t.Year,
		Genre:        CleanText(t.Genre),
		TrackNumber:  t.TrackNo,
		DurationSecs: int(t.Duration.Seconds()),
	}
}

func catalogTrackEntries(tracks []catalog.Track) []Entry {
	out := make([]playlist.Track, len(tracks))
	for i, t := range tracks {
		out[i] = PlayableTrack(t)
	}
	entries := trackEntries(out)
	for i, t := range tracks {
		entries[i].ID = catalogID(t.ID)
		entries[i].LocalFavorite = localTrackFavorite(t)
	}
	return entries
}
