package library

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/favorites"
	"github.com/bjarneo/cliamp/internal/ambient"
	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/provider"
)

// Sources are the providers the Music root is built from. A nil provider hides
// its source.
type Sources struct {
	Spotify playlist.Provider
	Local   playlist.Provider
	Radio   playlist.Provider
	// Channels is the built-in "cliamp radio" channel list, shown under
	// Radio → Browse Stations.
	Channels playlist.Provider
	// ChannelFavorites lists the favorite channels, in saved order, for
	// Radio → Favorites and search. ddsonic: issue #135.
	ChannelFavorites func() []ChannelRef
	// RadioDirectory, when set, lists every station of the persistent
	// directory under Radio → Browse Stations → All Stations, once one is
	// imported. ddsonic: #297.
	RadioDirectory StationDirectory
	// MusicDir is the folder the catalog indexes for Local's Albums,
	// Artists and Genres.
	MusicDir string
	// Catalog, when set, backs Spotify browsing with the synced catalog
	// instead of live provider calls, and Local's Albums, Artists and
	// Genres with its index of MusicDir. Without it Local has only Folders
	// and Playlists.
	Catalog catalog.Catalog
	// LocalFavorites, with Catalog and MusicDir, shows Local → Favorites
	// and lets f favorite Local's tracks and albums. ddsonic: #324.
	LocalFavorites *favorites.Local
	// Synced are the providers the catalog syncs, each with its own menu
	// built from what its sync provides. They need Catalog.
	Synced []SyncedSource
	// Sounds shows Sounds: Generated Noise and Ambient Sounds (#47).
	Sounds bool
	// AmbientSounds are the ambient recordings Sounds offers; none while
	// they cannot be downloaded.
	AmbientSounds []ambient.Recording
	// RecentlyPlayed, when set, shows Radio → Recently Played.
	RecentlyPlayed *RecentlyPlayed
	// Settings shows Settings, last (settings.go). ddsonic.
	Settings bool
	// Pins, when set, lists the listener's pinned destinations above the
	// other rows (pins.go). ddsonic: #319.
	Pins *Pins
}

// Root returns the top of the hierarchy: Music.
func Root(src Sources) Level {
	var entries []Entry
	var search *catalogView
	if src.Catalog != nil {
		search = newCatalogView(src.Catalog, src)
	}
	synced := map[string]bool{}
	if src.Catalog != nil {
		for _, s := range src.Synced {
			entries = append(entries, Entry{Title: s.Title, Open: SyncedMenu(src.Catalog, s), Source: s.Provider})
			synced[s.Provider] = true
		}
	}
	// Without a catalog sync, Spotify browses live.
	if src.Spotify != nil && !synced[catalog.Spotify] {
		entries = append(entries, Entry{Title: "Spotify", Open: Spotify(src.Spotify), Source: catalog.Spotify})
	}
	if src.Catalog != nil && src.MusicDir != "" {
		entries = append(entries, Entry{Title: "Local", Open: LocalCatalog(src.Catalog, src.Local, src.MusicDir, src.LocalFavorites), Source: catalog.Local})
	} else if src.Local != nil {
		entries = append(entries, Entry{Title: "Local", Open: local(src.Local), Source: catalog.Local})
	}
	if src.Radio != nil || src.Channels != nil {
		entries = append(entries, Entry{Title: "Radio", Open: radioWithRecent(src.Radio, src.Channels, src.ChannelFavorites, src.RadioDirectory, src.RecentlyPlayed), Source: catalog.Radio})
	}
	if src.Sounds {
		entries = append(entries, Entry{Title: "Sounds", Open: sounds(src.AmbientSounds), Source: SoundsSource})
	}
	// With a catalog, Search is the unified search screen; without, the
	// provider's own search.
	searchEntry := Entry{Title: "Search", Intent: IntentSearch, Provider: src.Spotify}
	if search != nil {
		searchEntry = Entry{Title: "Search", Open: search.level("")}
	} else if searchEntry.Provider == nil {
		searchEntry.Provider = src.Local
	}
	if searchEntry.Open != nil || searchEntry.Provider != nil { // ddsonic: nothing to search with every source off (#318)
		entries = append(entries, searchEntry)
	}
	if src.Settings {
		entries = append(entries, Entry{Title: "Settings", Open: Settings()})
	}
	if src.Pins == nil {
		return Menu("Music", entries...)
	}
	return navMenu("Music", func(context.Context) ([]Entry, error) { // ddsonic: #319, #329
		return withPins(src.Pins, entries), nil
	})
}

// — Spotify —

// The Spotify provider folds Liked Songs and playlists into one Playlists()
// result distinguished by section. These values mirror
// external/spotify/provider_shared.go and are pinned by a test there.
const (
	SpotifyLikedSongsID = "YOUR MUSIC"
	// SpotifyLikedAtMeta is the ProviderMeta key of when a liked track
	// was liked, as Spotify's response gives it (RFC 3339). ddsonic: §11.
	SpotifyLikedAtMeta              = "spotify.liked_at"
	SpotifyOwnPlaylistsSection      = "Your playlists"
	SpotifyFollowedPlaylistsSection = "Followed playlists"
)

// Spotify returns the Spotify source menu, curated (ddsonic, Omakase III):
// Favorites (Spotify's Liked Songs), Playlists, then Albums and Artists
// when the provider advertises them.
func Spotify(prov playlist.Provider) Level {
	entries := []Entry{
		{ID: DestFavorites, Title: FavoritesTitle, Open: favoriteTracksLevel(FavoritesTitle, prov, func(context.Context) ([]playlist.Track, error) {
			return prov.Tracks(SpotifyLikedSongsID)
		}, spotifyLikedAt)},
		{ID: DestPlaylists, Title: "Playlists", Open: playlistsLevel("Playlists", prov, func(info playlist.PlaylistInfo) bool {
			return info.Section == SpotifyOwnPlaylistsSection || info.Section == SpotifyFollowedPlaylistsSection
		}, spotifyPlaylistEntry(prov))},
	}
	if ab, ok := prov.(provider.AlbumBrowser); ok {
		entries = append(entries, Entry{ID: DestAlbums, Title: "Albums", Open: albumsLevel(prov, ab)})
	}
	if ab, ok := prov.(provider.ArtistBrowser); ok {
		entries = append(entries, Entry{ID: DestArtists, Title: "Artists", Open: artistsLevel(prov, ab)})
	}
	return Menu("Spotify", entries...)
}

// spotifyPlaylistEntry is playlistEntry for Spotify → Playlists: the
// listener's own playlists, listed first, have no heading, since the
// breadcrumb already names them; followed playlists keep theirs (#318).
func spotifyPlaylistEntry(prov playlist.Provider) func(playlist.PlaylistInfo) Entry {
	toEntry := playlistEntry(prov)
	return func(info playlist.PlaylistInfo) Entry {
		e := toEntry(info)
		if e.Section == SpotifyOwnPlaylistsSection {
			e.Section = ""
		}
		return e
	}
}

// FavoritesTitle names a source's own liked list in its menu: Spotify's
// Liked Songs, under ddsonic's one name for what the
// listener keeps (Radio has its Favorites too).
const FavoritesTitle = "Favorites"

// playlistsLevel lists prov's playlists that keep accepts (all when keep is
// nil), each turned into a row by toEntry.
func playlistsLevel(title string, prov playlist.Provider, keep func(playlist.PlaylistInfo) bool, toEntry func(playlist.PlaylistInfo) Entry) Level {
	return providerLevel(title, prov, func(context.Context) ([]Entry, error) {
		lists, err := prov.Playlists()
		if err != nil {
			return nil, err
		}
		var entries []Entry
		for _, info := range lists {
			if keep == nil || keep(info) {
				entries = append(entries, toEntry(info))
			}
		}
		return entries, nil
	})
}

// playlistEntry makes a playlist row that opens its tracks.
func playlistEntry(prov playlist.Provider) func(playlist.PlaylistInfo) Entry {
	return func(info playlist.PlaylistInfo) Entry {
		e := Entry{Title: info.Name, Section: info.Section, Open: TrackLevel(info.Name, prov, func(context.Context) ([]playlist.Track, error) {
			return prov.Tracks(info.ID)
		})}
		if info.TrackCount > 0 {
			e.Detail = fmt.Sprintf("%d tracks", info.TrackCount)
		}
		return e
	}
}

// albumPageSize is the page AlbumList is asked for; a shorter page ends it.
const albumPageSize = 50

// albumsLevel lists every album an AlbumBrowser has, by artist then title.
func albumsLevel(prov playlist.Provider, ab provider.AlbumBrowser) Level {
	return providerLevel("Albums", prov, func(ctx context.Context) ([]Entry, error) {
		var albums []provider.AlbumInfo
		// Page until an empty page, advancing by what came back: a provider
		// may clamp the page below albumPageSize.
		for {
			page, err := ab.AlbumList(ab.DefaultAlbumSort(), len(albums), albumPageSize)
			if err != nil {
				return nil, err
			}
			albums = append(albums, page...)
			if len(page) == 0 || ctx.Err() != nil {
				break
			}
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		slices.SortStableFunc(albums, func(x, y provider.AlbumInfo) int {
			return cmp.Or(
				cmp.Compare(strings.ToLower(x.Artist), strings.ToLower(y.Artist)),
				cmp.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)),
			)
		})
		entries := make([]Entry, len(albums))
		for i, a := range albums {
			entries[i] = albumEntry(prov, a, a.Artist)
		}
		return entries, nil
	})
}

// albumEntry makes an album row that opens its tracks when the provider can
// load them.
func albumEntry(prov playlist.Provider, a provider.AlbumInfo, detail string) Entry {
	e := Entry{Title: a.Name, Detail: detail}
	if loader, ok := prov.(provider.AlbumTrackLoader); ok {
		e.Open = TrackLevel(a.Name, prov, func(context.Context) ([]playlist.Track, error) {
			return loader.AlbumTracks(a.ID)
		})
	}
	return e
}

// artistsLevel lists an ArtistBrowser's artists; each opens its albums.
func artistsLevel(prov playlist.Provider, ab provider.ArtistBrowser) Level {
	return providerLevel("Artists", prov, func(context.Context) ([]Entry, error) {
		artists, err := ab.Artists()
		if err != nil {
			return nil, err
		}
		entries := make([]Entry, len(artists))
		for i, a := range artists {
			entries[i] = Entry{Title: a.Name, Open: artistAlbumsLevel(prov, ab, a)}
			if a.AlbumCount > 0 {
				entries[i].Detail = fmt.Sprintf("%d albums", a.AlbumCount)
			}
		}
		return entries, nil
	})
}

func artistAlbumsLevel(prov playlist.Provider, ab provider.ArtistBrowser, artist provider.ArtistInfo) Level {
	return providerLevel(artist.Name, prov, func(context.Context) ([]Entry, error) {
		albums, err := ab.ArtistAlbums(artist.ID)
		if err != nil {
			return nil, err
		}
		return artistAlbumEntries(prov, albums), nil
	})
}

// artistAlbumEntries lists a discography with release years as detail.
func artistAlbumEntries(prov playlist.Provider, albums []provider.AlbumInfo) []Entry {
	entries := make([]Entry, len(albums))
	for i, a := range albums {
		entries[i] = albumEntry(prov, a, yearDetail(a.Year))
	}
	return entries
}

// yearDetail shows a release year, or nothing when it is unknown.
func yearDetail(year int) string {
	if year <= 0 {
		return ""
	}
	return strconv.Itoa(year)
}

// — Radio —

// favoriteStations is implemented by radio providers that keep favorites.
type favoriteStations interface {
	FavoriteTracks() []playlist.Track
}

// StarredStationsLevel is implemented by the list of the starred stations,
// read from the radio provider's favorites. The UI rereads it when a station
// is starred or unstarred, and when radio's catalog sync, which follows
// every such change, has run.
type StarredStationsLevel interface {
	StarredStations()
}

type starredStationsLevel struct{ funcLevel }

func (*starredStationsLevel) StarredStations() {}

// ddsonic: S sorts Favorites (#297), A–Z or Z–A: the starred stations and
// the favorite channels together, by the name each row shows.

// Ranking implements SortableLevel.
func (*starredStationsLevel) Ranking() Ranking { return RankVotes }

// NaturalSort implements SortableLevel.
func (*starredStationsLevel) NaturalSort() string { return "" }

// Sorts implements SortableLevel: Favorites open A–Z, and S turns them Z–A
// and back. They keep no votes to rank by.
func (*starredStationsLevel) Sorts() []Sort { return sortsAlphabetical }

// radio returns the Radio source menu: Favorites when there are favorites
// to keep, then Discover when the directory can discover stations, then
// Browse Stations. dir, when set, adds All Stations to Browse Stations and
// the local shelves to Discover.
func radio(prov, channels playlist.Provider, channelFavs func() []ChannelRef, dir StationDirectory) Level {
	return radioWithRecent(prov, channels, channelFavs, dir, nil)
}

// radioWithRecent is radio with Recently Played, after Favorites, when
// there is a history to list. The order is curated (ddsonic, Omakase III):
// what the listener chose first, then what to discover, then the whole
// directory to browse.
func radioWithRecent(prov, channels playlist.Provider, channelFavs func() []ChannelRef, dir StationDirectory, recent *RecentlyPlayed) Level {
	var entries []Entry
	// ddsonic: Favorites also lists the favorite channels (#135).
	// ddsonic: and the listener's own stations (radios.toml).
	fs, ok := prov.(favoriteStations)
	custom, _ := prov.(customStations)
	if ok || custom != nil || (channels != nil && channelFavs != nil) {
		var favorites Level = &starredStationsLevel{funcLevel{"Favorites", radioFavorites(fs, custom, channels, channelFavs)}}
		if adder, ok := prov.(StationAdder); ok {
			addable := addableStarredStations{favorites.(*starredStationsLevel), adder}
			favorites = addable
			if editor, ok := prov.(StationEditor); ok {
				editable := editableStarredStations{addable, editor}
				favorites = editable
				if importer, ok := prov.(StationImporter); ok {
					favorites = importableStarredStations{editable, importer}
				}
			}
		}
		entries = append(entries, Entry{ID: DestFavorites, Title: "Favorites", Open: favorites})
	}
	if recent != nil && recent.List != nil {
		entries = append(entries, Entry{ID: DestRecentlyPlayed, Title: "Recently Played", Open: recentlyPlayed(recent, channels)})
	}
	if d, ok := prov.(stationDiscovery); ok { // ddsonic: #297
		entries = append(entries, Entry{ID: DestDiscover, Title: "Discover", Open: discover(prov, d, dir)})
	}
	entries = append(entries, Entry{ID: DestBrowseStations, Title: "Browse Stations", Open: browseStations(prov, channels, dir)})
	return Menu("Radio", entries...)
}

// browseStations lists the ways to browse stations: All Stations once dir
// holds a directory (withAllStations), the directory's categories (online
// until a directory is imported, then the directory's own indexes where it
// keeps them, withDirectoryIndex), then the cliamp radio channels.
func browseStations(prov, channels playlist.Provider, dir StationDirectory) Level {
	var entries []Entry
	// The provider advertises its category routes (countries, tags) as
	// browse entries; each resolves to its own GenreBrowser.
	router, _ := prov.(provider.GenreBrowseRouter)
	if bep, ok := prov.(provider.BrowseEntryProvider); ok && router != nil {
		for _, be := range bep.BrowseEntries() {
			if be.Mode != provider.BrowseGenres {
				continue
			}
			gb := router.GenreBrowserFor(be.ID)
			if lr, ok := prov.(libraryGenreRouter); ok { // ddsonic: #297
				gb = lr.LibraryGenreBrowserFor(be.ID)
			}
			if gb != nil {
				title := be.Name
				if gl, ok := gb.(provider.GenreLabeler); ok {
					title = gl.GenreLabel()
				}
				online := genresLevel(prov, gb, title)
				var open Level = online
				if idx, ok := prov.(provider.DirectoryIndexer); ok { // ddsonic: local indexes
					open = withDirectoryIndex(online, prov, idx, idx.DirectoryIndexFor(be.ID), dir)
				}
				entries = append(entries, Entry{ID: be.ID, Title: title, Open: open}) // ddsonic: a pin's ID (#319)
			}
		}
	}
	if channels != nil {
		// The channels list A–Z, as stations do. The startup queue of live
		// channels (main.go, streams.m3u) is a separate list and keeps the
		// server's order. ddsonic (Omakase III): after the directory's
		// categories, titled ChannelsTitle.
		entries = append(entries, Entry{ID: DestChannels, Title: ChannelsTitle, Open: playlistsLevel(ChannelsTitle, sortedPlaylists{channels}, nil, func(info playlist.PlaylistInfo) Entry {
			return channelRow(channels, info) // ddsonic: f favorites it (#135)
		})})
	}
	return withAllStations(entries, dir)
}

// ChannelsTitle is the cliamp radio channels' row under Browse Stations,
// and the heading of the list it opens (ddsonic, Omakase III §6.4, the
// owner's capitalization). The channel provider keeps its own name, and
// the channels' source markers elsewhere (Favorites, Recently Played) are
// unchanged.
const ChannelsTitle = "CLIAMP Radio"

// libraryGenreRouter is a GenreBrowseRouter with browsers of its own for
// the library, where a category route lists its categories differently
// from the provider's other views: radio's Genres & Tags lists the
// directory's raw tag index (#297).
type libraryGenreRouter interface {
	LibraryGenreBrowserFor(entryID string) provider.GenreBrowser
}

// categoriesLevel is a GenreBrowser's categories, which S sorts by their
// stations (SortableLevel). It has Level's methods and the sort's only:
// radio providers do not sign in, so no AuthLevel is hidden.
type categoriesLevel struct {
	Level
	sorts []Sort
	// home, when set, reports whether the browser keeps a home country
	// now: its categories then open Home Country First (homeFirst).
	// ddsonic: Omakase V §17.
	home func() bool
}

// rankedCategories is implemented by a GenreBrowser whose categories open
// ranked by their stations, most first: radio's Genres & Tags (#297).
// Other browsers' categories (Countries) open A–Z under their headings.
type rankedCategories interface {
	OpensMostStations()
}

// FlatRanking implements FlatRankedLevel: ranked by their stations, the
// categories (countries) leave their headings for one list.
func (categoriesLevel) FlatRanking() {}

// Ranking implements SortableLevel.
func (categoriesLevel) Ranking() Ranking { return RankStations }

// NaturalSort implements SortableLevel: Home Country First while the
// browser keeps a home country (home_country_ddsonic.go).
func (l categoriesLevel) NaturalSort() string {
	if l.homeFirst() {
		return homeCountryFirst
	}
	return ""
}

// Sorts implements SortableLevel: Home Country First, then the usual
// orders, while the browser keeps a home country.
func (l categoriesLevel) Sorts() []Sort {
	if l.homeFirst() {
		return sortsHomeFirst
	}
	return l.sorts
}

// genresLevel lists a GenreBrowser's categories, each region's under its
// heading (for radio: the home country's regions, then countries by
// region), each ranked by its stations; the UI shows them A–Z within each
// heading (or, for a rankedCategories browser, most stations first) until
// S sorts them. Each opens its stations, most popular first. The directory
// still picks which stations a category shows (its first sort type, most
// voted for radio); only their order is the library's, and the provider's
// StationLimit says how many they are at most.
func genresLevel(prov playlist.Provider, gb provider.GenreBrowser, title string) categoriesLevel {
	sort := ""
	if types := gb.GenreSortTypes(); len(types) > 0 {
		sort = types[0].ID
	}
	sorts := sortsByName
	if _, ok := gb.(rankedCategories); ok {
		sorts = sortsByRank
	}
	// ddsonic (#297): a directory browser is given the load's context, so
	// leaving or reloading the level stops its lookup.
	dgb, _ := gb.(provider.DirectoryGenreBrowser)
	return categoriesLevel{sorts: sorts, home: homeOf(gb), Level: providerLevel(title, prov, func(ctx context.Context) ([]Entry, error) {
		var genres []provider.GenreInfo
		var err error
		if dgb != nil {
			genres, err = dgb.GenresContext(ctx)
		} else {
			genres, err = gb.Genres()
		}
		if err != nil {
			return nil, err
		}
		entries := make([]Entry, len(genres))
		for i, g := range genres {
			entries[i] = Entry{Title: g.Name, Section: g.Group, Favorite: g.Favorite, Rank: g.Stations, Subdivision: g.Subdivision, Home: g.Home, Open: directoryStationsLevel(g.Name, prov, categoryLoad(gb, g.ID, sort))}
		}
		return groupBySection(entries), nil
	})}
}

// categoryLoad is a category's stations as gb can best list them: stopped
// with the load's context (#297, ddsonic), each with its votes for S, and
// saying whether the directory's limit cut them. A browser that can do
// less is asked for what it can.
func categoryLoad(gb provider.GenreBrowser, id, sort string) stationsLoad {
	if cb, ok := gb.(provider.DirectoryCappedGenreBrowser); ok {
		return func(ctx context.Context) ([]provider.RankedTrack, bool, error) {
			return cb.GenreStationsCappedContext(ctx, id, sort)
		}
	}
	if cb, ok := gb.(provider.CappedGenreBrowser); ok { // ddsonic: the limit note (#297)
		return func(context.Context) ([]provider.RankedTrack, bool, error) { return cb.GenreStationsCapped(id, sort) }
	}
	if rb, ok := gb.(provider.RankedGenreBrowser); ok { // ddsonic: votes for S (#297)
		return rankedLoad(func() ([]provider.RankedTrack, error) { return rb.GenreStations(id, sort) })
	}
	if dgb, ok := gb.(provider.DirectoryGenreBrowser); ok {
		return func(ctx context.Context) ([]provider.RankedTrack, bool, error) {
			tracks, err := dgb.GenreTracksContext(ctx, id, sort)
			return unranked(tracks), false, err
		}
	}
	return rankedLoad(func() ([]provider.RankedTrack, error) {
		tracks, err := gb.GenreTracks(id, sort)
		return unranked(tracks), err
	})
}

// groupBySection gathers rows under one heading per section, sections in
// order of first appearance, keeping row order within a section. Directory
// categories arrive sorted by size, which interleaves their groups.
func groupBySection(entries []Entry) []Entry {
	var order []string
	bySection := map[string][]Entry{}
	for _, e := range entries {
		if _, ok := bySection[e.Section]; !ok {
			order = append(order, e.Section)
		}
		bySection[e.Section] = append(bySection[e.Section], e)
	}
	out := make([]Entry, 0, len(entries))
	for _, s := range order {
		out = append(out, bySection[s]...)
	}
	return out
}

// — Local —

// local returns the Local source menu, curated (ddsonic, Omakase III): the
// local provider's saved playlists, the given catalog levels, then Folders,
// which opens the file browser.
func local(prov playlist.Provider, indexed ...Entry) Level {
	return localWith(prov, nil, indexed...)
}

// localWith is local with favorites, when set, first (ddsonic #324), then
// Recently Played where the provider keeps the history (localPlaylists).
func localWith(prov playlist.Provider, fav *Entry, indexed ...Entry) Level {
	var entries []Entry
	if fav != nil {
		entries = append(entries, *fav)
	}
	if lists, ok := prov.(localPlaylists); ok {
		entries = append(entries,
			Entry{ID: DestRecentlyPlayed, Title: RecentlyPlayedTitle, Open: TrackLevel(RecentlyPlayedTitle, prov, recentlyPlayedTracks(lists))},
			Entry{ID: DestPlaylists, Title: "Playlists", Open: savedPlaylistsLevel(prov, lists)})
	} else if prov != nil {
		entries = append(entries, Entry{ID: DestPlaylists, Title: "Playlists", Open: playlistsLevel("Playlists", prov, nil, playlistEntry(prov))})
	}
	entries = append(entries, indexed...)
	entries = append(entries, Entry{Title: "Folders", Intent: IntentFolders, Provider: prov})
	return Menu("Local", entries...)
}
