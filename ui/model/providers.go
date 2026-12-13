package model

import (
	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/external/radio"
	"github.com/bjarneo/cliamp/playlist"
)

func (m *Model) fetchProviderPlaylists() tea.Cmd {
	if m.provider == nil {
		return nil
	}
	gen := nextRequest(&m.requests.provider)
	if _, ok := m.provider.(*radio.Provider); ok {
		m.refreshRadioLists()
		return nil
	}
	return fetchPlaylistsCmd(m.provider, gen)
}

// refreshRadioLists projects local Radio state on the Update owner; row
// snapshots never cross an asynchronous boundary. ddsonic (#302): it pages
// nothing from the directory: the provider pane's implicit catalog paging is
// retired, and explicit IPC provider.catalog pages on request only.
func (m *Model) refreshRadioLists() {
	m.provLoading = false
	if err := m.refreshProviderListsNow(); err != nil {
		m.err = err
	}
}

// refreshProviderListsNow is only used for providers whose current rows are
// already available locally (or after an asynchronous load has completed).
func (m *Model) refreshProviderListsNow() error {
	lists, err := m.provider.Playlists()
	if err != nil {
		return err
	}
	m.replaceProviderLists(lists)
	return nil
}

// refreshProviderListsAfterMutation updates local rows without starting directory
// work or disturbing an in-flight track load. Pending list refreshes are stale.
func (m *Model) refreshProviderListsAfterMutation() {
	nextRequest(&m.requests.provider)
	if err := m.refreshProviderListsNow(); err != nil {
		m.err = err
	}
}

// replaceProviderLists records the active provider's current lists.
func (m *Model) replaceProviderLists(lists []playlist.PlaylistInfo) {
	m.providerLists = lists
}

// refreshPaneAfterLocalWrite re-pulls Playlists() into the provider pane after
// a local playlist mutation, but only when Local is the active provider: a
// remote provider's pane must not receive an unrelated fetch (or surface an
// unrelated fetch error) because of a local write.
func (m *Model) refreshPaneAfterLocalWrite() tea.Cmd {
	if !m.isActiveProvider("Local") {
		return nil
	}
	return m.fetchProviderPlaylists()
}

func (m Model) isActiveProvider(name string) bool {
	return m.provider != nil && m.provider.Name() == name
}

func (m Model) isCurrentSpotProvider(providerName string) bool {
	return m.spotSearch.visible &&
		m.spotSearch.prov != nil &&
		m.spotSearch.prov.Name() == providerName
}

func (m Model) isCurrentSpotRequest(gen uint64, providerName string) bool {
	return m.isCurrentSpotProvider(providerName) && gen == m.requests.spotSearch
}

func (m Model) isCurrentSpotListRequest(gen uint64, providerName string) bool {
	return m.spotSearch.screen == spotSearchResults &&
		m.isCurrentSpotProvider(providerName) &&
		gen == m.requests.spotLists
}

func (m Model) isCurrentSpotMutation(gen uint64, providerName string) bool {
	return m.isCurrentSpotProvider(providerName) && gen == m.requests.spotMutation
}

// SetPendingURLs stores remote URLs (feeds, M3U) for async resolution after Init.
func (m *Model) SetPendingURLs(urls []string) {
	m.pendingURLs = urls
	m.feedLoading = len(urls) > 0
}

// SetLoadedPlaylist records that the live queue exactly mirrors a local saved
// playlist, allowing path-based write-backs such as bookmarks and removals.
func (m *Model) SetLoadedPlaylist(name string) {
	m.loadedPlaylist = name
}
