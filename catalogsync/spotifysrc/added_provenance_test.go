package spotifysrc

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

// Saved-album dates qualify only once an ordinary full read has written
// Spotify's own dates; a catalog from before then may mix in sync times,
// and no extra request is made to qualify it sooner.
func TestSavedAlbumDatesQualifyOnOrdinaryFullRead(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	day := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	client := &fakeClient{albums: []catalog.AlbumRecord{
		{Ref: ref("a2"), Title: "a2", AddedAt: day.Add(time.Hour)},
		{Ref: ref("a1"), Title: "a1", AddedAt: day},
	}}
	qualified := func() bool {
		t.Helper()
		states, err := store.CollectionStates(ctx, catalog.Spotify)
		if err != nil {
			t.Fatal(err)
		}
		return GenuineAlbumDates(states[Albums])
	}

	// A catalog written by an earlier build: same albums, no contract.
	if err := store.ApplySnapshot(ctx, catalog.Snapshot{Provider: catalog.Spotify, Collection: Albums, Albums: client.albums}); err != nil {
		t.Fatal(err)
	}
	if qualified() {
		t.Fatal("pre-contract catalog qualified")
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

	// Within a day the head still matches: no full read is forced, and the
	// stored dates stay unqualified.
	if got := sync(); !slices.Equal(got, []string{"albums head", "liked"}) {
		t.Errorf("unchanged sync read %q, want the albums head only", got)
	}
	if qualified() {
		t.Error("qualified without a full read")
	}

	// The ordinary daily full read writes Spotify's dates.
	now = now.Add(fullReadEvery + time.Minute)
	if got := sync(); !slices.Equal(got, []string{"albums", "liked"}) {
		t.Errorf("daily sync read %q", got)
	}
	if !qualified() {
		t.Error("not qualified after an ordinary full read")
	}
}

// The saved-albums snapshot declares Spotify's dates, so an album without
// one is unknown rather than stamped with the sync time.
func TestSavedAlbumsSnapshotCarriesProviderDates(t *testing.T) {
	client := &fakeClient{albums: []catalog.AlbumRecord{{Ref: ref("a"), Title: "a"}}}
	snap, err := New(client).Fetch(context.Background(), Albums, catalogsync.Known{})
	if err != nil {
		t.Fatal(err)
	}
	if !snap.ProviderAddedAt || !GenuineAlbumDates(catalog.CollectionState{Version: snap.Version}) {
		t.Errorf("snapshot ProviderAddedAt=%v Version=%d, want provider dates under the qualifying version",
			snap.ProviderAddedAt, snap.Version)
	}
	// The other collections keep their existing semantics.
	for _, c := range []string{Artists, Liked, Playlists} {
		snap, err := New(client).Fetch(context.Background(), c, catalogsync.Known{})
		if err != nil {
			t.Fatal(err)
		}
		if snap.ProviderAddedAt || snap.Version != 0 {
			t.Errorf("%s snapshot ProviderAddedAt=%v Version=%d, want unchanged", c, snap.ProviderAddedAt, snap.Version)
		}
	}
}
