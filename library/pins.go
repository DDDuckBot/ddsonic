package library

// ddsonic: #319. Pinned Library destinations. Up to MaxPins of the
// listener's destinations show above the Music root's other rows, under
// PinnedSection, in the order the listener keeps them. A pin is a source's
// root row or one of the approved rows of that source's own menu, each
// named by a stable ID, never by a title or a path: Favorites, Recently
// Played, Albums, Artists and Ambient Sounds. Items (albums, playlists,
// tracks, stations), search results, Settings and deeper levels cannot be
// pinned. A pin whose source or row is not offered now (a disabled source,
// a sync that provides no such list) is hidden and kept.

import (
	"context"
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

// The stable IDs of the source-menu rows a listener can pin. Each is also
// the row's Entry.ID.
const (
	DestFavorites      = "favorites"
	DestRecentlyPlayed = "recently-played"
	DestAlbums         = "albums"
	DestArtists        = "artists"
	DestAmbientSounds  = "ambient-sounds"
)

// pinSources are the sources a pin can belong to: the root rows that carry
// a Source.
var pinSources = []string{catalog.Spotify, catalog.Local, catalog.Radio, SoundsSource}

var pinDests = []string{DestFavorites, DestRecentlyPlayed, DestAlbums, DestArtists, DestAmbientSounds}

// pinIDPrefix starts a pin row's Entry.ID.
const pinIDPrefix = "pin:"

// Pin is one pinned destination: a source's root row (Dest "") or a row of
// that source's menu (Dest, one of the Dest IDs).
type Pin struct {
	Source string
	Dest   string
}

// Key is the pin as config.toml keeps it: "radio", "local/albums".
func (p Pin) Key() string {
	if p.Dest == "" {
		return p.Source
	}
	return p.Source + "/" + p.Dest
}

// ParsePin reads a Key. Anything but a known source, optionally followed by
// one approved destination, is refused.
func ParsePin(s string) (Pin, bool) {
	source, dest, slash := strings.Cut(s, "/")
	p := Pin{Source: source, Dest: dest}
	return p, p.valid() && (!slash || dest != "")
}

func (p Pin) valid() bool {
	return slices.Contains(pinSources, p.Source) && (p.Dest == "" || slices.Contains(pinDests, p.Dest))
}

// PinnableDest reports whether a row of a source's menu with this ID can be
// pinned.
func PinnableDest(id string) bool { return id != "" && slices.Contains(pinDests, id) }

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
// against the root's own rows: its source's row, and that row's menu,
// which is static (Menu), so this does no I/O.
func withPins(ctx context.Context, pins *Pins, rows []Entry) []Entry {
	var out []Entry
	for _, pin := range pins.List() {
		if e, ok := resolvePin(ctx, pin, rows); ok {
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

// resolvePin is pin's root row, or false when its source or its row is not
// offered now.
func resolvePin(ctx context.Context, pin Pin, rows []Entry) (Entry, bool) {
	i := slices.IndexFunc(rows, func(e Entry) bool { return e.Source == pin.Source && e.Open != nil })
	if i < 0 {
		return Entry{}, false
	}
	src := rows[i]
	row := Entry{ID: pinIDPrefix + pin.Key(), Title: src.Title, Section: PinnedSection, Open: src.Open, Source: src.Source}
	if pin.Dest == "" {
		return row, true
	}
	menu, err := src.Open.Load(ctx)
	if err != nil {
		return Entry{}, false
	}
	j := slices.IndexFunc(menu, func(e Entry) bool { return e.ID == pin.Dest && e.Open != nil })
	if j < 0 {
		return Entry{}, false
	}
	row.Title, row.Detail, row.Open = menu[j].Title, src.Title, menu[j].Open
	return row, true
}
