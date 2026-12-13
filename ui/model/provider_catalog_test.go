package model

import (
	"context"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/playlist"
)

type catalogTestProvider struct {
	commandsTestProvider
	mu             sync.Mutex
	generation     uint64
	results        []playlist.PlaylistInfo
	started        chan struct{}
	release        chan struct{}
	clearCalls     int
	playlistsCalls int
}

func (p *catalogTestProvider) SearchCatalog(string) (int, error) {
	p.mu.Lock()
	gen := p.generation
	p.mu.Unlock()
	if p.started != nil {
		close(p.started)
		<-p.release
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if gen != p.generation {
		return 0, nil
	}
	p.results = []playlist.PlaylistInfo{{ID: "s:late", Name: "Late result"}}
	return len(p.results), nil
}

func (p *catalogTestProvider) ClearSearch() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.generation++
	p.clearCalls++
	p.results = nil
}

func (p *catalogTestProvider) IsSearching() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.results != nil
}

func (p *catalogTestProvider) Playlists() ([]playlist.PlaylistInfo, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.playlistsCalls++
	if p.results != nil {
		return p.results, nil
	}
	return p.commandsTestProvider.Playlists()
}

func (*catalogTestProvider) SearchTracks(context.Context, string, int) ([]playlist.Track, error) {
	return nil, nil
}

func (*catalogTestProvider) LoadCatalogPage(int, int) (int, error) { return 0, nil }

func TestCatalogSearchEmptyResultsAndRestore(t *testing.T) {
	p := &catalogTestProvider{
		commandsTestProvider: commandsTestProvider{name: "Catalog", lists: []playlist.PlaylistInfo{{ID: "c:keep"}}},
		results:              []playlist.PlaylistInfo{},
	}
	m := Model{provider: p, provLoading: true, provSearch: provSearchState{loading: true}}
	updated, _ := m.Update(catalogSearchMsg{providerName: p.Name()})
	m = updated.(Model)
	if m.status.text != "No results found" || m.status.kind != feedbackWarning || m.provLoading || m.provSearch.loading {
		t.Fatalf("empty search state = status:%+v search:%+v", m.status, m.provSearch)
	}
	reads := p.playlistsCalls
	cmd := m.restoreCatalog(p)
	if cmd == nil || p.playlistsCalls != reads || p.IsSearching() || !m.provLoading {
		t.Fatal("restore must clear immediately and fetch playlists asynchronously")
	}
	updated, _ = m.Update(cmd())
	m = updated.(Model)
	if m.provLoading || len(m.providerLists) != 1 || m.providerLists[0].ID != "c:keep" {
		t.Fatalf("restored lists = %+v", m.providerLists)
	}
}

func TestNewCatalogSearchSupersedesRestore(t *testing.T) {
	p := &catalogTestProvider{commandsTestProvider: commandsTestProvider{name: "Catalog"}, results: []playlist.PlaylistInfo{}}
	m := Model{provider: p}
	stale := m.restoreCatalog(p)()
	m.provSearch.query = "science"
	cmd := m.handleCatalogSearchKey(tea.KeyPressMsg{Code: tea.KeyEnter}, p)
	updated, _ := m.Update(cmd())
	m = updated.(Model)
	updated, next := m.Update(stale)
	m = updated.(Model)
	if next != nil || len(m.providerLists) != 1 || m.providerLists[0].ID != "s:late" {
		t.Fatalf("stale restoration overwrote new search results: %+v", m.providerLists)
	}
}

func TestCatalogRefreshDoesNotLoadPagesDuringSearch(t *testing.T) {
	for _, state := range []string{"typing", "pending", "results"} {
		t.Run(state, func(t *testing.T) {
			p := &catalogTestProvider{commandsTestProvider: commandsTestProvider{name: "Catalog"}}
			m := Model{provider: p, provSearch: provSearchState{active: state == "typing", loading: state == "pending"}}
			if state == "results" {
				p.results = []playlist.PlaylistInfo{}
			}
			updated, cmd := m.Update(playlistsLoadedMsg{providerName: p.Name()})
			m = updated.(Model)
			if cmd != nil || m.catalogBatch.loading || m.requests.catalog != 0 {
				t.Fatal("playlist refresh started catalog pagination during search")
			}
			if m.provLoading != m.provSearch.loading {
				t.Fatal("playlist refresh cleared the pending search's loading state")
			}
		})
	}
}
