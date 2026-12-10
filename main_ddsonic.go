package main

// ddsonic: wiring for the library navigation. Kept out of main.go so
// upstream merges there stay conflict-free.

import (
	"context"
	"image"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/bjarneo/cliamp/applog"
	"github.com/bjarneo/cliamp/artwork"
	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/catalogsync/spotifysrc"
	"github.com/bjarneo/cliamp/config"
	"github.com/bjarneo/cliamp/external/local"
	"github.com/bjarneo/cliamp/external/radio"
	"github.com/bjarneo/cliamp/favorites"
	"github.com/bjarneo/cliamp/internal/ambient"
	"github.com/bjarneo/cliamp/internal/appdir"
	"github.com/bjarneo/cliamp/internal/httpclient"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/ui/kittyimg"
	"github.com/bjarneo/cliamp/ui/model"
)

// librarySources picks the providers the Music root shows. Other configured
// providers stay constructed (playback, resume and IPC still use them) but
// have no root entry until each gets its own release.
func librarySources(providers []model.ProviderEntry, initialDir string, rt *catalogRuntime) library.Sources {
	src := library.Sources{MusicDir: local.MusicDir(initialDir), Catalog: rt.catalog(), Sounds: true, AmbientSounds: offeredAmbientSounds(ambient.Endpoint), Settings: true}
	for _, p := range providers {
		switch p.Key {
		case "spotify":
			src.Spotify = p.Provider
		case "local":
			src.Local = p.Provider
		case "radio":
			src.Radio = p.Provider
		case "cliamp":
			src.Channels = p.Provider
		}
	}
	// A synced provider's menu offers the lists its sync provides; it
	// needs the provider that plays its tracks. Spotify's saved albums
	// offer their added dates once its sync qualifies them (#294), and its
	// Favorites the dates its liked tracks were liked (§11).
	if cols := rt.collections(catalog.Spotify); len(cols) > 0 && src.Spotify != nil {
		src.Synced = append(src.Synced, library.SyncedSource{
			Provider: catalog.Spotify, Title: "Spotify", Player: src.Spotify, Collections: cols,
			AlbumDates: spotifysrc.AlbumDates(rt.store), LikedDates: spotifysrc.LikedDates(rt.store)})
	}
	return src
}

// librarySignIn lets the library sign in to Spotify when its synced library
// asks for it: with the lists read from the catalog, no list fails with
// "sign-in required" for the library to answer, so a Spotify that was never
// signed in, or whose sign-in was revoked, could not be signed in at all.
//
// It is the only provider registered, and only a registered provider is ever
// signed in to from the library, with or without a catalog.
func librarySignIn(m *model.Model, spotify playlist.Authenticator) {
	m.SetLibrarySignIn(catalog.Spotify, spotify)
}

// artworkLoader loads album artwork for the track info view, or is nil when
// artwork is off or the terminal cannot draw images (ui/kittyimg). A
// guarded Ref, a station's own image, is fetched only through
// radioArtworkGuard (main_radio_artwork_ddsonic.go); any other remote
// image through artworkClient.
func artworkLoader(enabled bool) func(context.Context, artwork.Ref) (image.Image, error) {
	if !enabled || !kittyimg.Supported(os.Getenv) {
		return nil
	}
	dir, err := appdir.CacheDir()
	if err != nil {
		return nil
	}
	dir = filepath.Join(dir, "artwork")
	return routeArtwork(
		&artwork.Loader{Dir: dir, Client: artworkClient()},
		&artwork.Loader{Dir: dir, Guard: radioArtworkGuard()},
	)
}

// artworkClient fetches Track Info's ordinary remote artwork, within
// artworkFetchTimeout, never from https down to http, through the
// environment's proxy as the MusicBrainz lookup is
// (httpclient.NewEnvProxyTransport): ALL_PROXY honoured, an unreadable
// setting refusing rather than going direct. Streaming's transport, built
// for audio, is not used.
func artworkClient() *http.Client {
	return &http.Client{Timeout: artworkFetchTimeout, Transport: httpclient.NewEnvProxyTransport(), CheckRedirect: artwork.NoDowngrade}
}

// ambientStore keeps Sounds' ambient recordings (#47) in the cache
// directory, downloaded from ambient.Endpoint on first play.
func ambientStore() *ambient.Store {
	s := &ambient.Store{
		Endpoint: ambient.Endpoint,
		Client:   &http.Client{Transport: httpclient.Streaming.Transport, CheckRedirect: artwork.NoDowngrade},
	}
	if dir, err := appdir.CacheDir(); err == nil {
		s.Dir = filepath.Join(dir, "sounds")
	}
	return s
}

// offeredAmbientSounds are the ambient recordings the library lists: none
// while there is no endpoint to download them from.
func offeredAmbientSounds(endpoint string) []ambient.Recording {
	if endpoint == "" {
		return nil
	}
	return ambient.Recordings
}

// artworkFetchTimeout bounds one artwork download.
const artworkFetchTimeout = 20 * time.Second

// localFavorites loads Local Music's favorite tracks and albums (#324),
// adds the inherited favorites.toml's Local tracks to them
// (importLegacyFavorites), shares the store with the library's f, and lists
// them in Local → Favorites.
func localFavorites(m *model.Model, rt *catalogRuntime) *favorites.Local {
	favs := favorites.LoadLocal()
	if dir, err := appdir.Dir(); err == nil {
		importLegacyFavorites(favs, rt, dir)
	}
	m.SetLocalFavorites(favs)
	return favs
}

// legacyImportTimeout bounds the catalog read of importLegacyFavorites.
const legacyImportTimeout = 5 * time.Second

// importLegacyFavorites adds the entries of the config directory's
// favorites.toml, which the retired virtual Favorites playlist listed, that
// are tracks of the local library's catalog, once each
// (favorites.Local.ImportLegacy). Without a catalog it adds none. The log
// says how many it added and how many stay in favorites.toml alone.
func importLegacyFavorites(favs *favorites.Local, rt *catalogRuntime, dir string) {
	if rt == nil || rt.store == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), legacyImportTimeout)
	defer cancel()
	res, err := favs.ImportLegacy(favorites.NewAt(filepath.Join(dir, "favorites.toml")), filepath.Join(dir, favorites.LegacyImportedFile),
		func(paths []string) (map[string]favorites.LocalItem, error) {
			refs := make([]catalog.Ref, len(paths))
			for i, p := range paths {
				refs[i] = catalog.Ref{Provider: catalog.Local, ProviderID: p}
			}
			tracks, err := rt.store.TracksByRef(ctx, refs)
			if err != nil {
				return nil, err
			}
			found := make(map[string]favorites.LocalItem, len(tracks))
			for _, t := range tracks {
				found[t.Ref.ProviderID] = favorites.LocalItem{Kind: favorites.LocalTrack, ID: t.Ref.ProviderID,
					Title: library.CleanText(t.Title), Artist: library.CleanText(t.Artist)}
			}
			return found, nil
		})
	switch {
	case err != nil:
		applog.Warn("favorites.toml: Local tracks not added to Local favorites: %v", err)
	case res.Added > 0 || res.Unmapped > 0:
		applog.Info("favorites.toml: %d Local tracks added to Local favorites, %d already there; %d entries kept in favorites.toml alone", res.Added, res.Present, res.Unmapped)
	}
}

// channelFavorites loads the favorite cliamp radio channels (issue #135),
// shares the store with the library's f, and lists them for its Favorites
// and search.
func channelFavorites(m *model.Model) func() []library.ChannelRef {
	favs := radio.LoadChannelFavorites()
	m.SetChannelFavorites(favs)
	return func() []library.ChannelRef {
		var refs []library.ChannelRef
		for _, c := range favs.Channels() {
			refs = append(refs, library.ChannelRef{ID: c.ID, Name: c.Name})
		}
		return refs
	}
}

// libraryPins are the Library's pins as config.toml's library_pins lists
// them, each valid one once, at most library.MaxPins (#319).
func libraryPins(keys []string) *library.Pins {
	var list []library.Pin
	for _, k := range keys {
		if p, ok := library.ParsePin(k); ok {
			list = append(list, p)
		}
	}
	return library.NewPins(list)
}

// saveLibraryPins writes the Library's pins to config.toml's library_pins.
func saveLibraryPins(list []library.Pin) error {
	keys := make([]string, len(list))
	for i, p := range list {
		keys[i] = p.Key()
	}
	return config.SaveLibraryPins(keys)
}
