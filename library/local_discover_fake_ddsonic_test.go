package library

// ddsonic (#326): fakeCatalog has no Discover data; Local → Discover is
// tested over the real catalog (local_discover_ddsonic_test.go).

import (
	"context"

	"github.com/bjarneo/cliamp/catalog"
)

func (f *fakeCatalog) RecentAlbums(context.Context, string, int) ([]catalog.Album, error) {
	return nil, nil
}
func (f *fakeCatalog) RandomAlbum(context.Context, string, []catalog.Ref) (catalog.Album, error) {
	return catalog.Album{}, catalog.ErrNotFound
}
func (f *fakeCatalog) RandomTrack(context.Context, string, []catalog.Ref) (catalog.Track, error) {
	return catalog.Track{}, catalog.ErrNotFound
}
