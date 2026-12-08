package sqlite

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/catalog"
)

// savedAlbum is a saved album as Spotify lists it; a zero added means
// Spotify gave no date.
func savedAlbum(id string, added time.Time) catalog.AlbumRecord {
	return catalog.AlbumRecord{Ref: sref(id), Title: id, AddedAt: added}
}

func uncachedIDs(t *testing.T, s *Store) []string {
	t.Helper()
	albums, err := s.UncachedAlbums(context.Background(), catalog.Spotify)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, a := range albums {
		ids = append(ids, a.Ref.ProviderID)
	}
	return ids
}

func albumsState(t *testing.T, s *Store) catalog.CollectionState {
	t.Helper()
	states, err := s.CollectionStates(context.Background(), catalog.Spotify)
	if err != nil {
		t.Fatal(err)
	}
	return states[catalog.CollectionAlbums]
}

// A catalog written before provider dates were kept apart holds the sync
// time for an album Spotify gave no date. The first snapshot of provider
// dates replaces that filler with unknown: it never ranks as a recent save
// and never stands as the collection's newest.
func TestProviderAddedAtReplacesHistoricalFiller(t *testing.T) {
	s := openTemp(t)
	saved := time.Date(2020, 5, 6, 7, 8, 9, 0, time.UTC)
	albums := []catalog.AlbumRecord{savedAlbum("genuine", saved), savedAlbum("undated", time.Time{})}

	apply(t, s, catalog.Snapshot{Collection: catalog.CollectionAlbums, Albums: albums})
	if got := uncachedIDs(t, s); !slices.Equal(got, []string{"undated", "genuine"}) {
		t.Fatalf("historical order = %q, want the sync-time filler first (the defect being replaced)", got)
	}

	apply(t, s, catalog.Snapshot{Collection: catalog.CollectionAlbums, Albums: albums, ProviderAddedAt: true, Version: 1})
	if got := uncachedIDs(t, s); !slices.Equal(got, []string{"genuine", "undated"}) {
		t.Errorf("order = %q, want the dated album first and the undated one last", got)
	}
	st := albumsState(t, s)
	if !st.NewestAt.Equal(saved) || !slices.Equal(st.Newest, []string{"genuine"}) || st.Count != 2 || st.Version != 1 {
		t.Errorf("state = %+v, want newest genuine at %v of 2, version 1", st, saved)
	}
}

// A collection whose only members have no provider date has no newest time.
func TestProviderAddedAtAllUnknownHasNoNewestTime(t *testing.T) {
	s := openTemp(t)
	apply(t, s, catalog.Snapshot{Collection: catalog.CollectionAlbums, ProviderAddedAt: true, Version: 1,
		Albums: []catalog.AlbumRecord{savedAlbum("b", time.Time{}), savedAlbum("a", time.Time{})}})
	st := albumsState(t, s)
	if !st.NewestAt.IsZero() || st.Count != 2 {
		t.Errorf("state = %+v, want 2 members and no newest time", st)
	}
	slices.Sort(st.Newest)
	if !slices.Equal(st.Newest, []string{"a", "b"}) {
		t.Errorf("newest = %q, want both undated albums", st.Newest)
	}
}
