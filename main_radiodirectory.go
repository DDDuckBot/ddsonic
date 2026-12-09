package main

// ddsonic: the Radio Browser directory's synchronization in the catalog
// runtime (#297). The directory is its own database (radio-directory.db),
// apart from the catalog and from radio favorites and custom stations; its
// directory.Syncer keeps it current on a weekly schedule by default. The
// library shows its status beside the other sources' and r refreshes it.
// Before its first import, radio browsing stays online as before.

import (
	"context"
	"path/filepath"
	"time"

	"github.com/bjarneo/cliamp/applog"
	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/config"
	"github.com/bjarneo/cliamp/external/radio/directory"
	"github.com/bjarneo/cliamp/internal/appdir"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/ui/model"
)

// radioDirectoryProvider is the directory's name in the library's sync
// status and in refresh; it is not a catalog provider.
const radioDirectoryProvider = library.RadioDirectorySource

// radioDirectoryOptions and radioDirectoryFetcher are how the runtime
// opens and fetches the directory: the store's defaults and the export's
// Fetcher. Variables for tests, which accept a small export and fetch it
// from memory.
var (
	radioDirectoryOptions directory.Options
	radioDirectoryFetcher *directory.Fetcher
)

// directorySync is the part of *directory.Syncer the runtime uses.
type directorySync interface {
	Start()
	Request()
	SetPeriod(time.Duration)
	Close()
}

// openRadioDirectory opens the directory database and its synchronizer,
// without starting it. A directory that cannot open is logged and left
// out: radio browsing stays online.
func (rt *catalogRuntime) openRadioDirectory(cfg config.Config) {
	path, err := appdir.RadioDirectoryDBPath()
	var store *directory.Store
	var st directory.Status
	if err == nil {
		ctx, cancel := context.WithTimeout(rt.ctx, catalogOpenTimeout)
		store, err = directory.Open(ctx, path, radioDirectoryOptions)
		if err == nil {
			st, err = store.Status(ctx)
			if err != nil {
				store.Close()
			}
		}
		cancel()
	}
	if err != nil {
		applog.Warn("radio directory unavailable, browsing online: %v", err)
		rt.dirStatus = model.CatalogStatus{Unavailable: true} // ddsonic, Omakase V §4
		return
	}
	rt.dirStore = store
	// CheckedAt is set only by an import or a not-modified reply to one:
	// before the first import there is nothing cached to browse.
	rt.dirStatus = model.CatalogStatus{LastSuccess: st.CheckedAt, LastError: st.Failure, EmptyUntilSuccess: true,
		Current: radioDirectoryCurrent(st, cfg.Ddsonic.RadioDirectoryRefresh, time.Now())}
	rt.dir = directory.NewSyncer(store, directory.SyncerOptions{
		Fetcher: radioDirectoryFetcher,
		TempDir: filepath.Dir(path), // the download lands beside the database
		Period:  cfg.Ddsonic.RadioDirectoryRefresh,
		Notify:  rt.notifyDirectory,
	})
}

// radioDirectoryCurrent reports whether the directory in st is current at
// now: imported, not failing, and its automatic refresh every period not
// yet due (directory.NextAttempt). With automatic refresh off it is not:
// it refreshes only when asked (ddsonic, Omakase V §4).
func radioDirectoryCurrent(st directory.Status, period time.Duration, now time.Time) bool {
	return period > 0 && st.Generation > 0 && st.Failure == "" && directory.NextAttempt(st, period).After(now)
}

// radioDirectory is the directory for All Stations: the store the
// runtime opened and keeps current, read through the same handle, so one
// process opens the database once and closes it once (close). nil when
// the directory is not open: Radio then browses online alone.
func (rt *catalogRuntime) radioDirectory() library.StationDirectory {
	if rt.dirStore == nil {
		return nil
	}
	return radioDirectory{rt.dirStore}
}

// refreshesDirectory reports whether r for provider covers the directory:
// every source's r, radio's, and the directory's own.
func refreshesDirectory(provider string) bool {
	return provider == "" || provider == catalog.Radio || provider == radioDirectoryProvider
}

// notifyDirectory forwards the directory's refresh events to the library
// as sync progress, from the refreshing goroutine (notify).
func (rt *catalogRuntime) notifyDirectory(ev directory.SyncEvent) {
	if rt.send == nil {
		return
	}
	phase := model.CatalogSyncFinished
	if ev.Started {
		phase = model.CatalogSyncStarted
	}
	rt.send(model.CatalogSyncMsg{Provider: radioDirectoryProvider, Phase: phase, Err: ev.Err})
}

// radioRefreshSaver is Settings → Automatic Refresh's save: save, then,
// once saved, the running directory schedule's new period (Syncer.SetPeriod,
// which sends nothing). A failed save changes neither; without a directory
// the saved period waits for a launch that has one.
func (rt *catalogRuntime) radioRefreshSaver(save func(time.Duration) error) func(time.Duration) error {
	return func(period time.Duration) error {
		if err := save(period); err != nil {
			return err
		}
		if rt.dir != nil {
			rt.dir.SetPeriod(period)
		}
		return nil
	}
}

// closeRadioDirectory stops the directory's synchronizer, which cancels a
// refresh in progress, and then closes its database. The returned channel
// closes when both are done; it is nil without a directory.
func (rt *catalogRuntime) closeRadioDirectory() <-chan struct{} {
	if rt.dir == nil {
		return nil
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		rt.dir.Close()
		if rt.dirStore != nil {
			if err := rt.dirStore.Close(); err != nil {
				applog.Warn("close radio directory: %v", err)
			}
		}
	}()
	return done
}
