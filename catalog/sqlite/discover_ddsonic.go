// ddsonic: the catalog reads of Local → Discover → Surprise Me (#326): one
// album or track at random. Each is one bounded query on the catalog's
// indexes; none loads the library to choose.
// Kept in its own file so upstream merges stay conflict-free.

package sqlite

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/bjarneo/cliamp/catalog"
)

// RandomAlbum implements catalog.Catalog.
func (s *Store) RandomAlbum(ctx context.Context, provider string, among []catalog.Ref) (catalog.Album, error) {
	query, args, err := randomQuery("albums al", "al", albumColumns, catalog.KindAlbum, provider, among)
	if err != nil {
		return catalog.Album{}, err
	}
	albums, err := queryAll(ctx, s.db, scanAlbum, query, args...)
	if err != nil {
		return catalog.Album{}, err
	}
	if len(albums) == 0 {
		return catalog.Album{}, fmt.Errorf("random album: %w", catalog.ErrNotFound)
	}
	return albums[0], nil
}

// RandomTrack implements catalog.Catalog.
func (s *Store) RandomTrack(ctx context.Context, provider string, among []catalog.Ref) (catalog.Track, error) {
	query, args, err := randomQuery("tracks t LEFT JOIN albums al ON al.id = t.album_id", "t", trackColumns, catalog.KindTrack, provider, among)
	if err != nil {
		return catalog.Track{}, err
	}
	tracks, err := queryAll(ctx, s.db, scanTrack, query, args...)
	if err != nil {
		return catalog.Track{}, err
	}
	if len(tracks) == 0 {
		return catalog.Track{}, fmt.Errorf("random track: %w", catalog.ErrNotFound)
	}
	return tracks[0], nil
}

// randomQuery draws one row of from (whose kind table is aliased x) at
// random. Without among, it draws one of provider's members of kind from
// the membership index alone, then reads that row. With among, it draws
// among those refs of provider that are members, each found by its
// provider ID; the refs are bound as one JSON array however many there are.
func randomQuery(from, x, columns string, kind catalog.Kind, provider string, among []catalog.Ref) (string, []any, error) {
	if among == nil {
		return `SELECT ` + columns + ` FROM ` + from + `
			WHERE ` + x + `.id = (SELECT item_id FROM library_items WHERE provider = ? AND kind = ? ORDER BY random() LIMIT 1)`,
			[]any{provider, kind}, nil
	}
	ids := []string{}
	for _, r := range among {
		if r.Provider == provider {
			ids = append(ids, r.ProviderID)
		}
	}
	data, err := json.Marshal(ids)
	if err != nil {
		return "", nil, err
	}
	return `SELECT ` + columns + ` FROM ` + from + `
		WHERE ` + x + `.provider = ? AND ` + x + `.provider_id IN (SELECT value FROM json_each(?))
			AND EXISTS (SELECT 1 FROM library_items li WHERE li.kind = ? AND li.item_id = ` + x + `.id AND li.provider = ?)
		ORDER BY random() LIMIT 1`,
		[]any{provider, string(data), kind, provider}, nil
}
