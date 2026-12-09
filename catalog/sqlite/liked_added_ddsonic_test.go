package sqlite

// ddsonic: Spotify's Liked Songs dates (§11, #301), read for Newest and
// Oldest First as the saved albums' are (#294).

import (
	"context"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/catalog"
)

func likedTrack(id string, added time.Time) catalog.TrackRecord {
	return catalog.TrackRecord{Ref: sref(id), Title: id, AddedAt: added}
}

// LikedAdded reads the liked tracks' dates and the rules version they were
// written under together: each track's date by catalog ID, a track whose
// date is unknown left out, and nothing of another collection or provider.
// A liked track Spotify gave no date holds the sync time in a catalog of
// the earlier rules, and unknown once a snapshot of Spotify's dates lands.
func TestLikedAddedReadsDatesWithTheirVersion(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	liked := time.Date(2021, 3, 4, 5, 6, 7, 0, time.UTC)

	if got, err := s.LikedAdded(ctx, catalog.Spotify); err != nil || got.Version != 0 || len(got.At) != 0 {
		t.Fatalf("empty catalog: %+v, %v; want version 0 and no dates", got, err)
	}
	tracks := []catalog.TrackRecord{likedTrack("genuine", liked), likedTrack("undated", time.Time{})}
	apply(t, s, catalog.Snapshot{Collection: catalog.CollectionLiked, Tracks: tracks})
	got, err := s.LikedAdded(ctx, catalog.Spotify)
	if err != nil || got.Version != 0 || len(got.At) != 2 {
		t.Fatalf("earlier rules: %+v, %v; want version 0 with every stored time, sync time included", got, err)
	}

	apply(t, s, catalog.Snapshot{Collection: catalog.CollectionLiked, Tracks: tracks, ProviderAddedAt: true, Version: 1})
	// A saved album is in the catalog too, with its own date.
	apply(t, s, catalog.Snapshot{Collection: catalog.CollectionAlbums, ProviderAddedAt: true, Version: 1,
		Albums: []catalog.AlbumRecord{savedAlbum("album", liked.Add(time.Hour))}})
	got, err = s.LikedAdded(ctx, catalog.Spotify)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]int64{}
	listed, err := s.LikedTracks(ctx, catalog.Spotify)
	if err != nil {
		t.Fatal(err)
	}
	for _, tr := range listed {
		ids[tr.Title] = tr.ID
	}
	if got.Version != 1 || len(got.At) != 1 || !got.At[ids["genuine"]].Equal(liked) {
		t.Errorf("qualified: %+v (ids %v); want version 1 and genuine at %v alone", got, ids, liked)
	}
	if other, err := s.LikedAdded(ctx, catalog.Local); err != nil || other.Version != 0 || len(other.At) != 0 {
		t.Errorf("another provider: %+v, %v; want nothing", other, err)
	}
}
