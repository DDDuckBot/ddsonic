// ddsonic: Local → Discover (#326): Genres, moved here unchanged, and
// Surprise Me, an album or a track drawn at random from the library or
// from Local's favorites, each read from the catalog in one bounded query
// (Random Album redraws past a placeholder album, #350).
// Recently Added is parked: the catalog forgets an album's first-index time
// when an index stops seeing it, so an album back from storage that was
// briefly not there (a drive mounted inside the music folder) would show
// as newly added. Nothing
// plays and the queue is left alone until Enter on what was drawn; Back
// and opening the same row again draws afresh, as Radio's Surprise Me does.
// Kept in its own file so upstream merges stay conflict-free.

package library

import (
	"context"
	"errors"
	"math/rand/v2"
	"slices"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/favorites"
)

// localDiscover is Local → Discover. Random Favorite Album and Random
// Favorite Track are offered with favs alone.
func (b *catalogBrowser) localDiscover(genres Level, favs *favorites.Local) Level {
	return Menu("Discover",
		Entry{ID: DestGenres, Title: "Genres", Open: genres},
		Entry{ID: DestSurpriseMe, Title: "Surprise Me", Open: b.localSurpriseMe(favs)},
	)
}

// unlessPending is the row of an empty list: the first index's
// placeholder until it has finished, else none.
func (b *catalogBrowser) unlessPending(ctx context.Context, none string) ([]Entry, error) {
	status, err := b.cat.SyncStatus(ctx, b.provider)
	if err != nil {
		return nil, err
	}
	for _, st := range status {
		if !st.LastSuccess.IsZero() {
			return []Entry{{Title: none}}, nil
		}
	}
	return []Entry{{Title: b.pending, Intent: IntentPending, Source: b.provider}}, nil
}

// localSurpriseMe is Local → Discover → Surprise Me. Each row opens a
// list of the one album or track it draws when it opens; a draw is never
// redone while its list is open, not even when an index lands or f
// changes a favorite, so what is shown stays put until Back.
func (b *catalogBrowser) localSurpriseMe(favs *favorites.Local) Level {
	entries := []Entry{
		{Title: "Random Album", Open: NewLevel("Random Album", b.randomAlbum(nil))},
		{Title: "Random Track", Open: NewLevel("Random Track", b.randomTrack(nil))},
	}
	if favs != nil {
		entries = append(entries,
			Entry{Title: "Random Favorite Album", Open: NewLevel("Random Favorite Album", b.randomAlbum(favs))},
			Entry{Title: "Random Favorite Track", Open: NewLevel("Random Favorite Track", b.randomTrack(favs))},
		)
	}
	return Menu("Surprise Me", entries...)
}

// favoriteRefs are the catalog refs of favs' items of kind, or nil
// without favs (any of the library). The bool is false when there are
// none to draw from.
func favoriteRefs(favs *favorites.Local, kind favorites.LocalKind) ([]catalog.Ref, bool, error) {
	if favs == nil {
		return nil, true, nil
	}
	items, err := favs.Items(kind)
	if err != nil {
		return nil, false, err
	}
	refs := make([]catalog.Ref, len(items))
	for i, it := range items {
		refs[i] = catalog.Ref{Provider: catalog.Local, ProviderID: it.ID}
	}
	return refs, len(refs) > 0, nil
}

// randomAlbum draws an album of the library, or of favs' albums the
// library has, as the row Albums has for it: Enter opens its tracks. A
// draw of the library is one Albums lists, never a placeholder (#350);
// favs' albums are drawn as Favorites lists them.
func (b *catalogBrowser) randomAlbum(favs *favorites.Local) func(context.Context) ([]Entry, error) {
	return func(ctx context.Context) ([]Entry, error) {
		refs, ok, err := favoriteRefs(favs, favorites.LocalAlbum)
		if err != nil {
			return nil, err
		}
		if !ok {
			return []Entry{{Title: "No favorite albums yet. Press f on an album to add it."}}, nil
		}
		a, err := b.cat.RandomAlbum(ctx, b.provider, refs)
		if err == nil && favs == nil && placeholderAlbum(a) {
			var found bool
			if a, found, err = b.redrawAlbum(ctx); err == nil && !found {
				return nil, nil // Albums lists none either
			}
		}
		switch {
		case errors.Is(err, catalog.ErrNotFound) && favs != nil:
			return b.unlessPending(ctx, "None of your favorite albums is in the library now.")
		case errors.Is(err, catalog.ErrNotFound):
			return b.unlessPending(ctx, b.none)
		case err != nil:
			return nil, err
		}
		return []Entry{b.localAlbumEntry(a)}, nil
	}
}

// randomTrack draws a track of the library, or of favs' tracks the
// library has, as its album lists it: Enter plays it.
func (b *catalogBrowser) randomTrack(favs *favorites.Local) func(context.Context) ([]Entry, error) {
	return func(ctx context.Context) ([]Entry, error) {
		refs, ok, err := favoriteRefs(favs, favorites.LocalTrack)
		if err != nil {
			return nil, err
		}
		if !ok {
			return []Entry{{Title: "No favorite tracks yet. Press f on a track to add it."}}, nil
		}
		t, err := b.cat.RandomTrack(ctx, b.provider, refs)
		switch {
		case errors.Is(err, catalog.ErrNotFound) && favs != nil:
			return b.unlessPending(ctx, "None of your favorite tracks is in the library now.")
		case errors.Is(err, catalog.ErrNotFound):
			return b.unlessPending(ctx, b.none)
		case err != nil:
			return nil, err
		}
		return catalogTrackEntries([]catalog.Track{t}), nil
	}
}

// albumRedraws is how many more draws randomAlbum makes past a placeholder
// album (#350) before it chooses among Albums' own rows.
const albumRedraws = 4

// redrawAlbum draws again an album of the library that Albums lists, in a
// few bounded draws; past those, it chooses among Albums' rows, so a
// library of mostly placeholders still draws fairly. ok is false when
// Albums lists none.
func (b *catalogBrowser) redrawAlbum(ctx context.Context) (catalog.Album, bool, error) {
	for range albumRedraws {
		a, err := b.cat.RandomAlbum(ctx, b.provider, nil)
		if err != nil || !placeholderAlbum(a) {
			return a, err == nil, err
		}
	}
	albums, err := b.cat.Albums(ctx, b.provider, catalog.ByTitle)
	if err != nil {
		return catalog.Album{}, false, err
	}
	albums = slices.DeleteFunc(albums, placeholderAlbum)
	if len(albums) == 0 {
		return catalog.Album{}, false, nil
	}
	return albums[rand.IntN(len(albums))], true, nil
}
