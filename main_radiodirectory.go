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

	"github.com/bjarneo/cliamp/applog"
	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/config"
	"github.com/bjarneo/cliamp/external/radio/directory"
	"github.com/bjarneo/cliamp/internal/appdir"
	"github.com/bjarneo/cliamp/ui/model"
)

// radioDirectoryProvider is the directory's name in the library's sync
// status and in refresh; it is not a catalog provider.
const radioDirectoryProvider = "radio directory"

// directorySync is the part of *directory.Syncer the runtime uses.
type directorySync interface {
	Start()
	Request()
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
		store, err = directory.Open(ctx, path, directory.Options{})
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
		return
	}
	rt.dirStore = store
	rt.dirStatus = model.CatalogStatus{LastSuccess: st.CheckedAt, LastError: st.Failure}
	rt.dir = directory.NewSyncer(store, directory.SyncerOptions{
		TempDir: filepath.Dir(path), // the download lands beside the database
		Period:  cfg.Ddsonic.RadioDirectoryRefresh,
		Notify:  rt.notifyDirectory,
	})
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
