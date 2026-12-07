package main

// ddsonic: the persistent Radio Browser directory as the library's All
// Stations (#297). Browsing only: the catalog runtime opens the database,
// keeps it current and closes it (main_radiodirectory.go), and All
// Stations reads that same store (catalogRuntime.radioDirectory).

import (
	"context"
	"errors"

	"github.com/bjarneo/cliamp/external/radio"
	radiodir "github.com/bjarneo/cliamp/external/radio/directory"
	"github.com/bjarneo/cliamp/library"
)

// radioDirectoryPage is how many stations one page of All Stations reads.
const radioDirectoryPage = radiodir.DefaultLimit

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
