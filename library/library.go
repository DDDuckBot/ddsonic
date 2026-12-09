// Package library is ddsonic' application-owned navigation model: the
// Music → source → concept → item hierarchy the UI walks. It knows nothing
// about Bubbletea; ui/model renders Levels and acts on Entries.
//
// Providers own content and capabilities; adapters in this package translate
// those capabilities (provider/interfaces.go) into Levels. From Milestone 2 the
// adapters read the catalog instead of calling providers, and the UI does not
// change — Level is that seam.
package library

import (
	"context"
	"time"

	"github.com/bjarneo/cliamp/favorites"
	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/provider"
)

// Level is one screen of the navigation hierarchy.
type Level interface {
	// Title names the level in the breadcrumb, e.g. "Albums".
	Title() string
	// Load returns the level's rows. It may block on the network and is
	// always called off the UI goroutine. Cancelling ctx is best-effort until
	// Milestone 2: provider interfaces take no context, so an abandoned
	// provider call runs to its own timeout and its result is discarded.
	Load(ctx context.Context) ([]Entry, error)
}

// AuthLevel is implemented by levels whose Load can fail with
// playlist.ErrNeedsAuth; the UI uses the authenticator to sign in and retry.
type AuthLevel interface {
	Authenticator() playlist.Authenticator
}

// SourceMenu is implemented by a synced source's own menu (Spotify's
// Favorites, Playlists, Albums, Artists). The UI offers sign-in there when
// the source needs it, whatever the catalog holds.
type SourceMenu interface {
	SourceProvider() string
}

// CatalogLevel is implemented by levels read from the catalog. The UI
// reloads them when a sync of CatalogProvider changes the catalog; an empty
// CatalogProvider lists every source and reloads after any sync.
type CatalogLevel interface {
	CatalogProvider() string
}

// CachedLevel is implemented by levels beneath the catalog lists whose rows
// the catalog backs but whose Load may also reach the provider: an album not
// cached yet, a playlist the sync could not read. When a sync of
// CachedProvider changes the catalog, the UI rereads them with LoadCached,
// which reads the catalog alone, so a sync never sets off live calls. ok
// false means the rows did not come from the catalog (a live fallback), and
// they stay as they are.
type CachedLevel interface {
	CachedProvider() string
	LoadCached(ctx context.Context) (entries []Entry, ok bool, err error)
}

// NotedLevel is implemented by levels whose title alone could mislead about
// what their rows are. The UI shows the note above the rows, in a populated
// list and an empty one alike, each line wrapped to the panel. No lines
// means no note. cut is what the load whose rows the list shows said about
// a limit cutting them (CappedLevel; false before any load, and for a
// level that cannot say): a note about the rows depends on it alone; a
// fixed note ignores it.
type NotedLevel interface {
	Note(cut bool) []string
}

// CappedLevel is implemented by levels whose rows a provider's limit can
// cut. LoadCapped is Load, also saying whether the limit cut this load's
// rows, which the provider may know when the rows alone cannot show it
// (stations it dropped after the directory's reply). The UI loads such a
// level with LoadCapped and keeps cut with the rows it accepts, for Note.
type CappedLevel interface {
	LoadCapped(ctx context.Context) (entries []Entry, cut bool, err error)
}

// Intent is a UI action an entry requests instead of navigating.
type Intent int

const (
	IntentNone Intent = iota
	// IntentSearch opens the provider's own live search: with Query set,
	// already run for it (search's "Search Spotify for …" row); without, the
	// search screen of a library that has no catalog.
	IntentSearch
	// IntentFolders opens the file browser.
	IntentFolders
	// IntentSignIn signs in to the entry's Source, a synced source whose
	// player can sign in from the library (SourceMenu).
	IntentSignIn
	// IntentPending marks the row that stands in for a synced list with
	// nothing cached yet. Its Source is the list's catalog provider; the UI
	// says why the list is empty (still syncing, sign-in required, the sync
	// failed) where it knows.
	IntentPending
	// IntentSetting turns the entry's Setting on or off (Settings).
	// ddsonic.
	IntentSetting
)

// Entry is one row of a Level. Exactly one action field is set, except that
// a Track row may also have PlayFrom.
type Entry struct {
	// ID identifies the row across reloads, so a refreshed list keeps the
	// cursor on the same item. Empty for rows without a stable identity.
	ID    string
	Title string
	// Detail is secondary text shown right-aligned (artist, count, year).
	Detail string
	// Section groups consecutive rows under a heading. Empty means none.
	Section string
	// Favorite marks a pinned or starred row; the UI draws the marker.
	Favorite bool
	// Rank, in a SortableLevel, is the number the row ranks by: a
	// station's votes, a category's stations, an album's release year.
	// Unknown where the source gave none. ddsonic: #297, #301.
	Rank provider.Count
	// Added, in a SortableLevel, is when the row joined the library: a
	// saved album's date as its provider gave it, the zero time when
	// unknown or not genuine. ddsonic: #294.
	Added time.Time
	// Artist, in a SortableLevel, is the name the artist orders sort the
	// row by: an album's artist; for a favorite track, its artist, which
	// breaks a tie of titles. ddsonic: #301.
	Artist string
	// SortTitle, in a SortableLevel, is the name A–Z and Z–A sort the row
	// by when it is not Title: a favorite track's title, where the row
	// shows "Artist - Title". ddsonic: §11.
	SortTitle string
	// Bitrate, in a SortableLevel, is a station's bitrate in kbps as its
	// directory reports it, which Highest Bitrate ranks by; unknown where
	// it reported none. ddsonic: Omakase V.
	Bitrate provider.Count
	// Subdivision marks a category that is part of another one listed
	// beside it (the home country's regions, beside the countries). A
	// FlatRankedLevel's ranked orders leave it out; its alphabetical ones
	// list it under its heading. ddsonic: #297.
	Subdivision bool
	// Home marks the category that is the listener's home country, which
	// a list opened Home Country First leads with, its heading first.
	// ddsonic: Omakase V §17.
	Home bool

	// Open drills into a child level.
	Open Level
	// Track plays this track, with the level's other tracks as context.
	Track *playlist.Track
	// PlayFrom, set on a Track row, replaces that context: Enter plays the
	// tracks it returns from index (a searched track plays its album).
	PlayFrom func(ctx context.Context) (tracks []playlist.Track, index int, err error)
	// Play resolves tracks and plays them from the first, replacing the
	// queue. Used for rows that are playable but not browsable (stations).
	Play func(ctx context.Context) ([]playlist.Track, error)
	// Intent asks the UI to do something outside the hierarchy.
	Intent Intent
	// Provider owns the entry's content; set for Intent rows that need one.
	Provider playlist.Provider
	// Query is the text an IntentSearch row searches for.
	Query string
	// Setting names the preference an IntentSetting row turns on and off
	// (SettingArtwork). ddsonic.
	Setting string
	// Channel, set on a cliamp radio channel row that can be a favorite,
	// names the channel for f. ddsonic: issue #135.
	Channel *ChannelRef
	// LocalFavorite, set on a Local track or album row, names what f
	// favorites in Local → Favorites. ddsonic: #324.
	LocalFavorite *favorites.LocalItem
	// Source is the catalog provider (catalog.Spotify, catalog.Radio, …)
	// whose content the row holds. Rows beneath inherit it, so it is set
	// only where the source is decided: a source's menu entry, and the rows
	// of lists that mix sources (search).
	Source string
}

// Tracks returns the tracks of the Track entries in entries, in order, and the
// index in that slice of entries[i] (or -1 when entries[i] is not a track).
func Tracks(entries []Entry, i int) ([]playlist.Track, int) {
	var tracks []playlist.Track
	at := -1
	for j, e := range entries {
		if e.Track == nil {
			continue
		}
		if j == i {
			at = len(tracks)
		}
		tracks = append(tracks, *e.Track)
	}
	return tracks, at
}

// funcLevel is a Level backed by a load function.
type funcLevel struct {
	title string
	load  func(ctx context.Context) ([]Entry, error)
}

func (l *funcLevel) Title() string { return l.title }

func (l *funcLevel) Load(ctx context.Context) ([]Entry, error) { return l.load(ctx) }

// signInLevel is a funcLevel whose provider can sign in interactively.
type signInLevel struct {
	funcLevel
	auth playlist.Authenticator
}

func (l *signInLevel) Authenticator() playlist.Authenticator { return l.auth }

// NewLevel returns a Level whose rows come from load.
func NewLevel(title string, load func(ctx context.Context) ([]Entry, error)) Level {
	return &funcLevel{title: title, load: load}
}

// providerLevel is NewLevel for provider-backed levels: it implements
// AuthLevel when prov can sign in interactively.
func providerLevel(title string, prov playlist.Provider, load func(ctx context.Context) ([]Entry, error)) Level {
	if a, ok := prov.(playlist.Authenticator); ok {
		return &signInLevel{funcLevel{title, load}, a}
	}
	return NewLevel(title, load)
}

// Menu returns a navigation menu (IsMenu) with fixed rows. ddsonic
// (#329): a long list of fixed rows to choose from is a List instead.
func Menu(title string, entries ...Entry) Level {
	return &menuLevel{funcLevel{title, func(context.Context) ([]Entry, error) { return entries, nil }}, entries}
}

// menuLevel is a Menu: its rows are known without loading it, so a pin can
// find its destination in them (pins.go). ddsonic: #319.
type menuLevel struct {
	funcLevel
	rows []Entry
}

func (m *menuLevel) pinRows() []Entry { return m.rows }

// TrackLevel returns a Level listing tracks, each playable in context.
func TrackLevel(title string, prov playlist.Provider, load func(ctx context.Context) ([]playlist.Track, error)) Level {
	return providerLevel(title, prov, func(ctx context.Context) ([]Entry, error) {
		tracks, err := load(ctx)
		if err != nil {
			return nil, err
		}
		return trackEntries(tracks), nil
	})
}

func trackEntries(tracks []playlist.Track) []Entry {
	entries := make([]Entry, len(tracks))
	for i := range tracks {
		entries[i] = Entry{Title: tracks[i].DisplayName(), Track: &tracks[i]}
	}
	return entries
}
