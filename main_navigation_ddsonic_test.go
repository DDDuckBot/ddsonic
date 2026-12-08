package main

// ddsonic (#297, Omakase III): the curated library navigation, read through
// the routes main builds: librarySources, the real radio provider and
// cliamp radio channels, the catalog runtime's store and directory. Every
// menu here is opened, not its lists, so nothing is asked of any service:
// the only request is the radio directory's import, answered in memory.

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/catalog/sqlite"
	"github.com/bjarneo/cliamp/config"
	"github.com/bjarneo/cliamp/external/radio"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/ui/model"
)

func wantTitles(t *testing.T, what string, l library.Level, want ...string) {
	t.Helper()
	if got := titlesOf(loadEntries(t, context.Background(), l)); !slices.Equal(got, want) {
		t.Errorf("%s = %q, want %q", what, got, want)
	}
}

// The Music root keeps its order; Spotify opens on its liked songs, named
// Favorites, then Playlists, Albums and Artists; Local on Playlists, then
// its index and Folders, with no Favorites of its own.
func TestCuratedLibraryNavigation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	music := filepath.Join(home, "Music")
	if err := os.MkdirAll(music, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_MUSIC_DIR", music)
	store, err := sqlite.Open(context.Background(), filepath.Join(t.TempDir(), "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	rt := &catalogRuntime{store: store, providers: map[string]*providerSync{}}
	rt.ctx, rt.cancel = context.WithCancel(context.Background())
	defer rt.cancel()
	rt.setSources(source{Source: &listedSource{namedSource{catalog.Spotify},
		[]string{catalog.CollectionAlbums, catalog.CollectionArtists, catalog.CollectionPlaylists, catalog.CollectionLiked}}})
	providers := []model.ProviderEntry{
		{Key: "spotify", Provider: fakePlayer{"Spotify"}},
		{Key: "local", Provider: fakePlayer{"Local"}},
		{Key: "radio", Provider: radio.New(radio.Options{Country: radio.CountryDeclined})},
		{Key: "cliamp", Provider: radio.NewChannels()},
	}
	root := library.Root(librarySources(providers, "", rt))
	wantTitles(t, "Music", root, "Spotify", "Local", "Radio", "Sounds", "Search", "Settings")
	wantTitles(t, "Spotify", openEntry(t, root, "Spotify"), "Favorites", "Playlists", "Albums", "Artists")
	wantTitles(t, "Local", openEntry(t, root, "Local"), "Playlists", "Albums", "Artists", "Discover", "Folders")
	wantTitles(t, "Local → Discover", openEntry(t, openEntry(t, root, "Local"), "Discover"), "Genres", "Recently Added", "Surprise Me")

	// Favorites is Spotify's liked songs, read from the catalog as before.
	fav := openEntry(t, openEntry(t, root, "Spotify"), "Favorites")
	if fav.Title() != "Favorites" {
		t.Errorf("Spotify → Favorites opens %q", fav.Title())
	}
	if _, ok := fav.(library.CatalogLevel); !ok {
		t.Errorf("Spotify → Favorites is %T, want the catalog's liked list", fav)
	}

	// Without a catalog Spotify browses live, in the same order, and Local
	// has its playlists and Folders.
	live := library.Root(library.Sources{Spotify: fakePlayer{"Spotify"}, Local: fakePlayer{"Local"}})
	wantTitles(t, "Spotify, live", openEntry(t, live, "Spotify"), "Favorites", "Playlists")
	wantTitles(t, "Local, uncataloged", openEntry(t, live, "Local"), "Playlists", "Folders")
}

// Radio opens on Favorites and Recently Played, then Discover and Browse
// Stations; the directory's local lists join each where they belong once
// it is imported.
func TestCuratedRadioNavigation(t *testing.T) {
	export := &fakeExport{t: t}
	useFakeExport(t, export)
	rp := radio.New(radio.Options{Country: radio.CountryDeclined})
	rt := openCatalog(nil, rp, config.Config{}) // automatic refresh off
	defer rt.close()
	sent := make(chan tea.Msg, 16)
	rt.send = func(m tea.Msg) { sent <- m }
	rt.startRuns()
	awaitRadioRows(t, sent)

	src := librarySources([]model.ProviderEntry{{Key: "radio", Provider: rp}, {Key: "cliamp", Provider: radio.NewChannels()}}, "", rt)
	src.RadioDirectory = rt.radioDirectory()
	src.ChannelFavorites = func() []library.ChannelRef { return nil }
	src.RecentlyPlayed = &library.RecentlyPlayed{List: func() ([]library.RecentRow, error) { return nil, nil }}
	radioMenu := openEntry(t, library.Root(src), "Radio")

	wantTitles(t, "Radio", radioMenu, "Favorites", "Recently Played", "Discover", "Browse Stations")
	wantTitles(t, "Discover, before an import", openEntry(t, radioMenu, "Discover"),
		"Trending Stations", "Popular Stations", "Lossless", "High Quality", "Surprise Me")
	wantTitles(t, "Browse Stations, before an import", openEntry(t, radioMenu, "Browse Stations"),
		"Countries", "Genres & Tags", "CLIAMP Radio")

	rt.refresh(catalog.Radio)
	for {
		if m := awaitDirectory(t, sent); m.Phase == model.CatalogSyncFinished {
			if m.Err != nil {
				t.Fatalf("import: %v", m.Err)
			}
			break
		}
	}
	wantTitles(t, "Radio, imported", radioMenu, "Favorites", "Recently Played", "Discover", "Browse Stations")
	wantTitles(t, "Discover, imported", openEntry(t, radioMenu, "Discover"),
		"Trending Stations", "Popular Stations", "Genres & Moods", "Lossless", "High Quality", "Surprise Me")
	wantTitles(t, "Browse Stations, imported", openEntry(t, radioMenu, "Browse Stations"),
		"All Stations", "Countries", "Genres & Tags", "CLIAMP Radio")
	if n := len(export.sent()); n != 1 {
		t.Errorf("%d export requests, want the one import", n)
	}
}

var _ playlist.Provider = fakePlayer{}
