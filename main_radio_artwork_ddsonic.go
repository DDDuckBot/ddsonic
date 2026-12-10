package main

// ddsonic: production wiring of practical radio artwork (#38, owner
// direction of 2026-12-10). The image a station names for its song and the
// station's directory favicon are guarded Refs (artwork.GuardedURLRef):
// artworkLoader fetches them only through radioArtworkGuard, from any
// public host, every request, redirect and dial checked, refused when a
// proxy applies. The favicon is the imported Radio Browser directory's, for
// the station whose entry the track is (radioFavicons).

import (
	"context"
	"image"

	"github.com/bjarneo/cliamp/artwork"
	radiodir "github.com/bjarneo/cliamp/external/radio/directory"
	"github.com/bjarneo/cliamp/playlist"
)

// radioArtworkGuard is the identified radio sources' image transport
// policy: any host name, then only public addresses it resolves to, at
// every hop (artwork.Guard with artwork.AnyHost).
func radioArtworkGuard() *artwork.Guard { return &artwork.Guard{Allow: artwork.AnyHost} }

// routeArtwork loads a guarded Ref with guarded and any other with
// ordinary: the two share the disk cache, and only guarded fetches a
// guarded Ref.
func routeArtwork(ordinary, guarded *artwork.Loader) func(context.Context, artwork.Ref) (image.Image, error) {
	return func(ctx context.Context, r artwork.Ref) (image.Image, error) {
		if r.Guarded {
			return guarded.Load(ctx, r)
		}
		return ordinary.Load(ctx, r)
	}
}

// directoryFavicon looks a station's favicon up in store: the favicon of
// the entry whose UUID the track carries (radio.uuid), when that entry's
// stream is the track's; else "". The UUID only finds the entry: the
// favicon is always the directory's own, never the track's.
func directoryFavicon(store *radiodir.Store) func(context.Context, playlist.Track) (string, error) {
	return func(ctx context.Context, t playlist.Track) (string, error) {
		uuid := t.Meta("radio.uuid")
		if uuid == "" || !t.IsLive() {
			return "", nil
		}
		st, ok, err := store.Station(ctx, uuid)
		if err != nil || !ok {
			return "", err
		}
		if st.StreamURL != t.Path && st.StreamURL != t.Meta("radio.url") {
			return "", nil
		}
		return st.Favicon, nil
	}
}

// stationFavicons is Track Info's favicon lookup over the runtime's
// directory, or nil when the directory is not open.
func (rt *catalogRuntime) stationFavicons() func(context.Context, playlist.Track) (string, error) {
	if rt.dirStore == nil {
		return nil
	}
	return directoryFavicon(rt.dirStore)
}
