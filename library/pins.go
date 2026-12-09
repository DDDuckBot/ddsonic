package library

// ddsonic: #319, Cover Duck §21. Pinned Library destinations. Up to
// MaxPins of the listener's destinations show above the Music root's other
// rows, under PinnedSection, in the order the listener keeps them. A pin is
// a source's root row or a list its menus lead to, named by the stable IDs
// of the rows on the way (pinDests), never by a title or a path on disk.
// Items (albums, playlists, artists, genres, tracks, stations, sounds),
// search results, Settings, random draws, the file browser and lists the
// root cannot find without I/O cannot be pinned (navigation.md, Pinned
// destinations, says why for each). A pin whose source or row is not
// offered now (a disabled source, a sync that provides no such list) is
// hidden and kept.

import (
	"slices"
	"strings"
	"sync"

	"github.com/bjarneo/cliamp/catalog"
)

// MaxPins is how many destinations the Library pins at most. It is not
// configurable.
const MaxPins = 5

// The root's section headings while pins show; without pins the root has
// no headings.
const (
	PinnedSection  = "Pinned"
	LibrarySection = "Library"
)

// The stable IDs of the menu rows a pin's path is made of. Each is also
// the row's Entry.ID.
const (
	DestFavorites        = "favorites"
	DestRecentlyPlayed   = "recently-played"
	DestPlaylists        = "playlists"
	DestAlbums           = "albums"
	DestArtists          = "artists"
	DestTracks           = "tracks"
	DestDiscover         = "discover"
	DestGenres           = "genres"
	DestSurpriseMe       = "surprise-me"
	DestTrendingStations = "trending-stations"
	DestPopularStations  = "popular-stations"
	DestLossless         = "lossless"
	DestHighQuality      = "high-quality"
	DestBrowseStations   = "browse-stations"
	DestChannels         = "channels"
	DestAmbientSounds    = "ambient-sounds"
	DestGeneratedNoise   = "generated-noise"
	// DestCountries and DestTags are the radio directory's own browse
	// entry IDs (external/radio), which Browse Stations' rows keep.
	DestCountries = "browse:countries"
	DestTags      = "browse:tags"
)

// pinSources are the sources a pin can belong to: the root rows that carry
// a Source.
var pinSources = []string{catalog.Spotify, catalog.Local, catalog.Radio, SoundsSource}

// pinDests are each source's pinnable destinations: the paths of row IDs
// from its menu down. Each row on a path is in a menu the root can read
// without I/O (staticRows).
var pinDests = map[string][]string{
	catalog.Spotify: {DestFavorites, DestPlaylists, DestAlbums, DestArtists},
	catalog.Local: {
		DestFavorites, DestFavorites + "/" + DestTracks, DestFavorites + "/" + DestAlbums,
		DestRecentlyPlayed, DestPlaylists, DestAlbums, DestArtists,
		DestDiscover, DestDiscover + "/" + DestGenres, DestDiscover + "/" + DestSurpriseMe,
	},
	catalog.Radio: {
		DestFavorites, DestRecentlyPlayed,
		DestDiscover, DestDiscover + "/" + DestTrendingStations, DestDiscover + "/" + DestPopularStations,
		DestDiscover + "/" + DestLossless, DestDiscover + "/" + DestHighQuality,
		DestBrowseStations, DestBrowseStations + "/" + DestCountries, DestBrowseStations + "/" + DestTags,
		DestBrowseStations + "/" + DestChannels,
	},
	SoundsSource: {DestAmbientSounds, DestGeneratedNoise},
}

// pinIDPrefix starts a pin row's Entry.ID.
const pinIDPrefix = "pin:"

// Pin is one pinned destination: a source's root row (Dest "") or a list
// its menus lead to (Dest, one of pinDests' paths).
type Pin struct {
	Source string
	Dest   string
}

// Key is the pin as config.toml keeps it: "radio", "local/albums",
// "radio/discover/trending-stations".
func (p Pin) Key() string {
	if p.Dest == "" {
		return p.Source
	}
	return p.Source + "/" + p.Dest
}

// ParsePin reads a Key. Anything but a known source, optionally followed by
// one of its destinations, is refused.
func ParsePin(s string) (Pin, bool) {
	source, dest, slash := strings.Cut(s, "/")
	p := Pin{Source: source, Dest: dest}
	return p, p.valid() && (!slash || dest != "")
}

func (p Pin) valid() bool {
	return slices.Contains(pinSources, p.Source) && (p.Dest == "" || PinnableDest(p.Source, p.Dest))
}

// PinnableDest reports whether the list at path, the row IDs from source's
// menu down joined by "/", can be pinned.
func PinnableDest(source, path string) bool {
	return path != "" && slices.Contains(pinDests[source], path)
}

// PinOf is the pin a root pin row shows.
func PinOf(e Entry) (Pin, bool) {
	key, ok := strings.CutPrefix(e.ID, pinIDPrefix)
	if !ok {
		return Pin{}, false
	}
	return ParsePin(key)
}

// Pins is the listener's pins, in order. The root reads them each time it
// loads, off the UI goroutine too, so they are guarded.
type Pins struct {
	mu   sync.Mutex
	list []Pin
}

// NewPins holds list's valid pins, each once, at most MaxPins of them.
func NewPins(list []Pin) *Pins {
	p := &Pins{}
	p.Set(list)
	return p
}

// List returns a copy of the pins.
func (p *Pins) List() []Pin {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.list)
}

// Set replaces the pins with list's valid ones, each once, at most MaxPins.
func (p *Pins) Set(list []Pin) {
	var kept []Pin
	for _, pin := range list {
		if pin.valid() && !slices.Contains(kept, pin) && len(kept) < MaxPins {
			kept = append(kept, pin)
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.list = kept
}

// withPins puts the pin rows above the root's rows, each part under its
// heading, or returns rows as they are when no pin shows. A pin resolves
// against the root's own rows: its source's row, then the static rows of
// each menu on its path (staticRows), so this does no I/O.
func withPins(pins *Pins, rows []Entry) []Entry {
	var out []Entry
	for _, pin := range pins.List() {
		if e, ok := resolvePin(pin, rows); ok {
			out = append(out, e)
		}
	}
	if len(out) == 0 {
		return rows
	}
	for _, e := range rows {
		e.Section = LibrarySection
		out = append(out, e)
	}
	return out
}

// resolvePin is pin's root row, or false when its source or a row on its
// path is not offered now. A nested pin's detail names the source and the
// menus on the way ("Radio / Discover").
func resolvePin(pin Pin, rows []Entry) (Entry, bool) {
	i := slices.IndexFunc(rows, func(e Entry) bool { return e.Source == pin.Source && e.Open != nil })
	if i < 0 {
		return Entry{}, false
	}
	src := rows[i]
	row := Entry{ID: pinIDPrefix + pin.Key(), Title: src.Title, Section: PinnedSection, Open: src.Open, Source: src.Source}
	if pin.Dest == "" {
		return row, true
	}
	via := []string{src.Title}
	level := src.Open
	ids := strings.Split(pin.Dest, "/")
	for n, id := range ids {
		menu, ok := staticRows(level)
		if !ok {
			return Entry{}, false
		}
		j := slices.IndexFunc(menu, func(e Entry) bool { return e.ID == id && e.Open != nil })
		if j < 0 {
			return Entry{}, false
		}
		if n < len(ids)-1 {
			via = append(via, menu[j].Title)
		}
		row.Title, level = menu[j].Title, menu[j].Open
	}
	row.Detail, row.Open = strings.Join(via, " / "), level
	return row, true
}

// staticLevel is a menu whose rows are known without loading it: a Menu,
// or a menu that adds rows once the station directory is imported, of
// which pins see only the rows it always has (gatedMenu).
type staticLevel interface {
	pinRows() []Entry
}

// staticRows are l's rows when they are known without I/O.
func staticRows(l Level) ([]Entry, bool) {
	if s, ok := l.(staticLevel); ok {
		return s.pinRows(), true
	}
	return nil, false
}

// gatedMenu is a menu whose load adds rows once the station directory is
// imported (Discover's Genres & Moods, Browse Stations' All Stations).
// Whether it is imported takes I/O, which the root does not do, so a pin
// finds only the rows the menu always has.
type gatedMenu struct {
	funcLevel
	always []Entry
}

func (m *gatedMenu) pinRows() []Entry { return m.always }
