package model

// ddsonic: f favorites and unfavorites the Local track or album the library
// has selected (#324): a track or album row of Local's lists, of search's
// results, or of Local → Favorites, which the row names
// (library.Entry.LocalFavorite). The favorites are ddsonic's own store
// (favorites.Local); saving runs as a command, as a station's does
// (library_favorite.go). It is the library's key only: f on a queued track
// stays as it was.

import (
	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/favorites"
)

// SetLocalFavorites shares the Local favorites store that Local → Favorites
// reads.
func (m *Model) SetLocalFavorites(favs *favorites.Local) {
	m.localFavs = favs
}

// libSelectedLocalFavorite is the Local track or album of the library row
// selected in front, or nil: a list that is loading or failed selects none.
func (m Model) libSelectedLocalFavorite() *favorites.LocalItem {
	if m.localFavs == nil || !m.libraryEnabled() || !m.lib.visible {
		return nil
	}
	f := m.libTop()
	if f.loading() || f.err != nil || f.cursor < 0 || f.cursor >= len(f.entries) {
		return nil
	}
	return f.entries[f.cursor].LocalFavorite
}

// libLocalFavoriteKeys is f's row for a selected Local track or album; ok
// is false when none is selected. One whose toggle is still being saved has
// no f until then.
func (m Model) libLocalFavoriteKeys() (keys []libKeyHelp, ok bool) {
	it := m.libSelectedLocalFavorite()
	switch {
	case it == nil:
		return nil, false
	case m.lib.localSaving[localSavingKey(*it)]:
		return nil, true
	case m.localFavs.Contains(it.Kind, it.ID):
		return []libKeyHelp{libUnfavoriteKey}, true
	}
	return []libKeyHelp{libFavoriteKey}, true
}

// localSavingKey is what a save in flight is known by: the kind and the
// identity, whatever the row showed.
func localSavingKey(it favorites.LocalItem) favorites.LocalItem {
	return favorites.LocalItem{Kind: it.Kind, ID: it.ID}
}

// libLocalFavoriteSavedMsg reports the end of a Local favorite's save.
type libLocalFavoriteSavedMsg struct {
	item  favorites.LocalItem
	added bool
	err   error
}

// libToggleLocalFavorite starts the save of the selected track's or
// album's favorite; ok is false when none is selected. A second f before
// the save lands is ignored.
func (m *Model) libToggleLocalFavorite() (cmd tea.Cmd, ok bool) {
	it := m.libSelectedLocalFavorite()
	if it == nil {
		return nil, false
	}
	key := localSavingKey(*it)
	if m.lib.localSaving[key] {
		return nil, true
	}
	if m.lib.localSaving == nil {
		m.lib.localSaving = map[favorites.LocalItem]bool{}
	}
	m.lib.localSaving[key] = true
	favs, item := m.localFavs, *it
	return func() tea.Msg {
		added, err := favs.Toggle(item)
		return libLocalFavoriteSavedMsg{item: item, added: added, err: err}
	}, true
}

// libLocalFavoriteSaved shows the outcome and rereads Local's lists, which
// Local → Favorites is among. A failed save changed nothing.
func (m *Model) libLocalFavoriteSaved(msg libLocalFavoriteSavedMsg) tea.Cmd {
	delete(m.lib.localSaving, localSavingKey(msg.item))
	switch {
	case msg.err != nil:
		m.status.Errorf(statusTTLDefault, "Favorite save failed: %s", msg.err)
		return nil
	case msg.added:
		m.status.Showf(statusTTLMedium, "Favorited %s: %s", msg.item.Kind, msg.item.Title)
	default:
		m.status.Showf(statusTTLMedium, "Removed %s: %s", msg.item.Kind, msg.item.Title)
	}
	return m.libraryCatalogChanged(catalog.Local)
}
