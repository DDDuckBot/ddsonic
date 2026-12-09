package main

// ddsonic: Settings → Music Sources → Spotify → Automatic Refresh (#318),
// applied where the runtime can take it at once.

import (
	"time"

	"github.com/bjarneo/cliamp/applog"
	"github.com/bjarneo/cliamp/catalog"
)

// spotifyRefreshSaver is Automatic Refresh's save: save writes [spotify]
// refresh, and then what of the change applies at once does. Spotify has
// no schedule while ddsonic runs, only the check at launch (setSources),
// so an interval applies from the next launch. Whether the source is
// manual applies now (setSpotifyManual). A failed save applies nothing.
// Nothing here sends a request.
func (rt *catalogRuntime) spotifyRefreshSaver(save func(time.Duration) error) func(time.Duration) error {
	return func(period time.Duration) error {
		if err := save(period); err != nil {
			return err
		}
		rt.setSpotifyManual(period == 0)
		return nil
	}
}

// setSpotifyManual makes Spotify manual only, or not, for the rest of this
// launch. Manual only drops a pending automatic retry, and any later
// failure arms none (scheduleRetryLocked); a sync already running finishes,
// and r, Refresh Now and signing in still sync. Leaving manual only starts
// and arms nothing: a later failure is retried again. Without Spotify in
// the catalog it does nothing.
func (rt *catalogRuntime) setSpotifyManual(manual bool) {
	rt.mu.Lock()
	defer rt.mu.Unlock()
	ps := rt.providers[catalog.Spotify]
	if ps == nil || ps.manual == manual {
		return
	}
	ps.manual = manual
	if manual && ps.retry != nil {
		ps.retry.Stop()
		ps.retry = nil
		applog.Info("catalog sync %s: manual only; automatic retry dropped (press r to sync)", catalog.Spotify)
	}
}
