package spotifysrc

// ddsonic: Spotify's Liked Songs dates (§11, #301) qualify as the saved
// albums' do (#294): only once an ordinary full read has written Spotify's
// own dates under likedVersion.

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/catalog/sqlite"
	"github.com/bjarneo/cliamp/catalogsync"
)

// The liked-tracks snapshot declares Spotify's dates, so a track without
// one is unknown rather than stamped with the sync time.
func TestLikedSnapshotCarriesProviderDates(t *testing.T) {
	client := &fakeClient{liked: []catalog.TrackRecord{{Ref: ref("t"), Title: "t"}}}
	snap, err := New(client).Fetch(context.Background(), Liked, catalogsync.Known{})
	if err != nil {
		t.Fatal(err)
	}
	if !snap.ProviderAddedAt || !GenuineLikedDates(catalog.CollectionState{Version: snap.Version}) {
		t.Errorf("snapshot ProviderAddedAt=%v Version=%d, want provider dates under the qualifying version",
			snap.ProviderAddedAt, snap.Version)
	}
}

// A catalog from before keeps its Favorites, undated: LikedDates offers no
// dates until an ordinary full read rewrites them, and no extra request is
// made to qualify them sooner. Then it reads each track's own date; a
// track liked later that Spotify gives no date is left out, never dated by
// the sync.
func TestLikedDatesQualifyOnOrdinaryFullRead(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	day := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	client := &fakeClient{liked: []catalog.TrackRecord{
		{Ref: ref("t2"), Title: "t2", AddedAt: day.Add(time.Hour)},
		{Ref: ref("t1"), Title: "t1", AddedAt: day},
	}}
	dates := func() map[int64]time.Time {
		t.Helper()
		got, err := LikedDates(store)(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	// A catalog written by an earlier build: same tracks, no contract.
	if err := store.ApplySnapshot(ctx, catalog.Snapshot{Provider: catalog.Spotify, Collection: Liked, Tracks: client.liked}); err != nil {
		t.Fatal(err)
	}
	if got := dates(); got != nil {
		t.Fatalf("earlier catalog's dates = %v, want none", got)
	}
	if tracks, err := store.LikedTracks(ctx, catalog.Spotify); err != nil || len(tracks) != 2 {
		t.Fatalf("earlier catalog's Favorites = %d tracks, %v; want both", len(tracks), err)
	}

	src := New(client)
	now := time.Now()
	src.now = func() time.Time { return now }
	eng := catalogsync.New(store, nil, src)
	sync := func() []string {
		t.Helper()
		client.reads = nil
		if err := eng.Sync(ctx, catalog.Spotify); err != nil {
			t.Fatal(err)
		}
		return client.reads
	}
	if got := sync(); !slices.Equal(got, []string{"albums", "liked head"}) {
		t.Errorf("unchanged sync read %q, want the liked head only", got)
	}
	if got := dates(); got != nil {
		t.Errorf("dates without a full read = %v", got)
	}

	now = now.Add(fullReadEvery + time.Minute)
	if got := sync(); !slices.Equal(got, []string{"albums", "liked"}) {
		t.Errorf("daily sync read %q", got)
	}
	if got := dates(); len(got) != 2 {
		t.Errorf("dates after the full read = %v, want t2 and t1", got)
	}

	client.liked = append(client.liked, catalog.TrackRecord{Ref: ref("t0"), Title: "t0"})
	if got := sync(); !slices.Contains(got, "liked") {
		t.Errorf("sync after a like read %q, want the liked tracks in full", got)
	}
	got := dates()
	tracks, err := store.LikedTracks(ctx, catalog.Spotify)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]time.Time{"t2": day.Add(time.Hour), "t1": day}
	if len(got) != len(want) || len(tracks) != 3 {
		t.Errorf("dates = %v of %d tracks, want t2 and t1 alone of 3", got, len(tracks))
	}
	for _, tr := range tracks {
		if at, ok := got[tr.ID]; ok != !want[tr.Title].IsZero() || !at.Equal(want[tr.Title]) {
			t.Errorf("%s dated %v (%v), want %v", tr.Title, at, ok, want[tr.Title])
		}
	}
}
