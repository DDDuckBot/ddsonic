package main

// ddsonic: the persistent Radio Browser directory as the library's All
// Stations (#297). Browsing only: the directory's synchronization opens
// the same database (appdir.RadioDirectoryDBPath) on its own.

import (
	"context"
	"errors"

	"github.com/bjarneo/cliamp/applog"
	"github.com/bjarneo/cliamp/external/radio"
	radiodir "github.com/bjarneo/cliamp/external/radio/directory"
	"github.com/bjarneo/cliamp/internal/appdir"
	"github.com/bjarneo/cliamp/library"
)

// radioDirectoryPage is how many stations one page of All Stations reads.
const radioDirectoryPage = radiodir.DefaultLimit

// openRadioDirectory opens the persistent directory for browsing, and the
// function that closes it. A directory that cannot open is logged and left
// out: nil, and Radio browses online alone, as before an import.
func openRadioDirectory() (library.StationDirectory, func()) {
	path, err := appdir.RadioDirectoryDBPath()
	var store *radiodir.Store
	if err == nil {
		ctx, cancel := context.WithTimeout(context.Background(), catalogOpenTimeout)
		store, err = radiodir.Open(ctx, path, radiodir.Options{})
		cancel()
	}
	if err != nil {
		applog.Warn("radio directory unavailable, browsing online: %v", err)
		return nil, func() {}
	}
	return radioDirectory{store}, func() { store.Close() }
}

// radioDirectory is a radiodir.Store as a library.StationDirectory.
type radioDirectory struct{ store *radiodir.Store }

// Imported implements library.StationDirectory: a generation is committed.
func (d radioDirectory) Imported(ctx context.Context) (bool, error) {
	st, err := d.store.Status(ctx)
	return err == nil && st.Generation > 0, err
}

// Stations implements library.StationDirectory: a bounded page by name,
// each station as the track that plays it (radio.DirectoryTrack) under its
// directory UUID.
func (d radioDirectory) Stations(ctx context.Context, desc bool, after string) (library.DirectoryPage, error) {
	q := radiodir.Query{Limit: radioDirectoryPage, After: radiodir.Cursor(after)}
	if desc {
		q.Order = radiodir.OrderNameDesc
	}
	p, err := d.store.Query(ctx, q)
	if errors.Is(err, radiodir.ErrGenerationChanged) {
		return library.DirectoryPage{}, library.ErrPageExpired
	}
	if err != nil {
		return library.DirectoryPage{}, err
	}
	page := library.DirectoryPage{Stations: make([]library.DirectoryStation, len(p.Stations)), Next: string(p.Next)}
	for i, st := range p.Stations {
		page.Stations[i] = library.DirectoryStation{ID: st.UUID, Track: radio.DirectoryTrack(st)}
	}
	return page, nil
}
