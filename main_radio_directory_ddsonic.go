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
	"github.com/bjarneo/cliamp/provider"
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

// radioDirectoryOrders are the store's orders of the library's.
var radioDirectoryOrders = map[library.DirectoryOrder]radiodir.Order{
	library.DirectoryByName:      radiodir.OrderName,
	library.DirectoryByNameDesc:  radiodir.OrderNameDesc,
	library.DirectoryByRelevance: radiodir.OrderRelevance,
}

var _ library.DirectoryIndexes = radioDirectory{}

// Stations implements library.StationDirectory: a bounded page of the
// stations q selects, each as the track that plays it
// (radio.DirectoryTrack) under its directory UUID.
func (d radioDirectory) Stations(ctx context.Context, q library.DirectoryQuery) (library.DirectoryPage, error) {
	p, err := d.store.Query(ctx, radiodir.Query{Text: q.Text, AnyTags: q.AnyTags, Country: q.Country, Tag: q.Tag, Contains: q.Contains,
		Order: radioDirectoryOrders[q.Order], Limit: radioDirectoryPage, After: radiodir.Cursor(q.After)})
	if errors.Is(err, radiodir.ErrGenerationChanged) {
		return library.DirectoryPage{}, library.ErrPageExpired
	}
	if err != nil {
		return library.DirectoryPage{}, err
	}
	page := library.DirectoryPage{Stations: make([]library.DirectoryStation, len(p.Stations)), Next: string(p.Next), Total: p.Total}
	for i, st := range p.Stations {
		page.Stations[i] = library.DirectoryStation{ID: st.UUID, Track: radio.DirectoryTrack(st)}
	}
	return page, nil
}

// Facets implements library.DirectoryIndexes: every country of the
// committed directory with its stations (those without one under
// radiodir.Unclassified), or every tag, most stations first. No limit
// cuts either index.
func (d radioDirectory) Facets(ctx context.Context, index provider.DirectoryIndex) ([]provider.DirectoryFacet, error) {
	var facets []radiodir.Facet
	var err error
	switch index {
	case provider.DirectoryCountries:
		facets, err = d.store.Countries(ctx)
	case provider.DirectoryTags:
		facets, err = d.store.AllTags(ctx)
	default:
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := make([]provider.DirectoryFacet, len(facets))
	for i, f := range facets {
		out[i] = provider.DirectoryFacet{Value: f.Value, Stations: f.Count}
	}
	return out, nil
}
