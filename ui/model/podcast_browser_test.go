package model

import (
	"testing"

	"github.com/bjarneo/cliamp/external/podcast"
	"github.com/bjarneo/cliamp/provider"
)

func TestPodcastCategoryRouteDuringSearch(t *testing.T) {
	t.Setenv("DDSONIC_CONFIG_DIR", t.TempDir())
	p := podcast.New("")
	if _, err := p.SearchCatalog(" "); err != nil {
		t.Fatal(err)
	}
	if len(providerListsWithBrowse(p, nil)) != 0 {
		t.Fatal("browse shortcuts should not be shown as search results")
	}
	m := Model{provider: p}
	if cmd := m.openNavBrowserAt(p, provider.BrowseArtistAlbums); cmd == nil || !m.navBrowser.openInPlaylist {
		t.Fatal("search visibility changed the category route's show-opening behavior")
	}
}
