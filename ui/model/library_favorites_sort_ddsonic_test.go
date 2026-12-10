package model

// ddsonic: S sorts Spotify's Favorites, its Liked Songs, by when each was
// liked (§11, #301), from the catalog alone and only once the catalog holds
// Spotify's own dates (spotifysrc.GenuineLikedDates). Driven through the
// library's own keys over a real catalog file; nothing reads the network.

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/catalog/sqlite"
	"github.com/bjarneo/cliamp/catalogsync/spotifysrc"
	"github.com/bjarneo/cliamp/library"
)

// likedRecords is liked tracks as Spotify lists them, newest first; a zero
// time is a track Spotify gave no date.
func likedRecords(n int, base time.Time) []catalog.TrackRecord {
	var recs []catalog.TrackRecord
	for i := range n {
		id := string(rune('a'+i%26)) + string(rune('a'+i/26))
		added := base.Add(-time.Duration(i) * time.Hour)
		if i == 1 {
			added = time.Time{}
		}
		recs = append(recs, catalog.TrackRecord{Ref: catalog.Ref{Provider: catalog.Spotify, ProviderID: id},
			Title: "Song " + id, PlayableURI: "spotify:track:" + id, AddedAt: added,
			Artists: []catalog.ArtistRecord{{Ref: catalog.Ref{Provider: catalog.Spotify, ProviderID: "ar"}, Name: "Zz Artist"}}})
	}
	return recs
}

func likedSnapshot(recs []catalog.TrackRecord, qualified bool) catalog.Snapshot {
	snap := catalog.Snapshot{Provider: catalog.Spotify, Collection: catalog.CollectionLiked, Tracks: recs}
	if qualified {
		snap.ProviderAddedAt, snap.Version = true, 1
	}
	return snap
}

// likedSortModel opens Spotify → Favorites as main wires it. No Player is
// set, so anything that asked Spotify would fail the test.
func likedSortModel(t *testing.T, store *sqlite.Store) Model {
	t.Helper()
	menu := library.SyncedMenu(store, library.SyncedSource{Provider: catalog.Spotify, Title: "Spotify",
		Collections: []string{catalog.CollectionLiked}, LikedDates: spotifysrc.LikedDates(store)})
	m := newLibraryModel(library.Menu("Music", library.Entry{Title: "Spotify", Open: menu}))
	m = resized(t, m, 120, 40)
	m = libEnter(t, m, "Spotify")
	return libEnter(t, m, "Favorites")
}

// A qualified catalog opens Favorites Newest First, the undated track last;
// S cycles Oldest First (undated still last), A–Z and Z–A and back, each
// from its top. The track playing keeps playing, the queue is the one Enter
// made, and lowercase s still Stops.
func TestSortSpotifyFavoritesByWhenLiked(t *testing.T) {
	base := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)
	m := likedSortModel(t, addedStore(t, likedSnapshot(likedRecords(40, base), true)))
	want := []string{"spotify:track:aa", "spotify:track:ca", "spotify:track:da"}
	if got := rowPaths(m); !slices.Equal(got[:3], want) || got[len(got)-1] != "spotify:track:ba" {
		t.Fatalf("opening rows %q…%q, want Newest First %q… and the undated track last", got[:3], got[len(got)-1], want)
	}
	m = libPress(t, m, "enter")
	e := m.player.(*playbackFakeEngine)
	queued := func() []string {
		var paths []string
		for _, tr := range m.playlist.Tracks() {
			paths = append(paths, tr.Path)
		}
		return paths
	}
	plays, queue, stops := slices.Clone(e.playCalls), queued(), e.stopCalls
	if len(plays) != 1 {
		t.Fatalf("Enter played %q, want one track", plays)
	}
	for range 30 {
		m = libPress(t, m, "down")
	}
	m = sortCycle(t, m, []string{"Newest First", "Oldest First"})
	if f := m.libTop(); f.cursor != 0 || f.scroll != 0 {
		t.Errorf("Oldest First: cursor %d, scroll %d; want the top", f.cursor, f.scroll)
	}
	got := rowPaths(m)
	if got[0] != "spotify:track:nb" || got[len(got)-1] != "spotify:track:ba" {
		t.Errorf("Oldest First rows %q…%q, want the oldest first and the undated track last", got[0], got[len(got)-1])
	}
	m = sortCycle(t, m, []string{"Oldest First", "A–Z", "Z–A", "Newest First"})
	if !slices.Equal(e.playCalls, plays) || !slices.Equal(queued(), queue) || e.stopCalls != stops || !e.playing {
		t.Errorf("S changed playback: plays %q, queue %d tracks, %d stops, playing %v", e.playCalls, len(queued()), e.stopCalls, e.playing)
	}
	m = libPress(t, m, "s")
	if e.stopCalls != stops+1 || e.playing {
		t.Errorf("s: %d stops after %d, playing %v, want Stop", e.stopCalls, stops, e.playing)
	}
}

// A catalog an earlier build wrote may hold the sync time for a track
// Spotify gave no date, with nothing to tell it apart: its Favorites list
// as before and open A–Z, with A–Z and Z–A alone. The ordinary sync that
// rewrites them under this build's rules brings Newest and Oldest First in
// with its reload, which keeps the order shown.
func TestSortSpotifyFavoritesOnlyOnceQualified(t *testing.T) {
	recs := likedRecords(5, time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC))
	store := addedStore(t, likedSnapshot(recs, false))
	m := likedSortModel(t, store)
	if got := len(rowPaths(m)); got != 5 {
		t.Fatalf("earlier catalog lists %d tracks, want 5", got)
	}
	m = sortCycle(t, m, []string{"A–Z", "Z–A", "A–Z"})

	if err := store.ApplySnapshot(context.Background(), likedSnapshot(recs, true)); err != nil {
		t.Fatal(err)
	}
	updated, cmd := m.Update(CatalogSyncMsg{Provider: catalog.Spotify, Phase: CatalogSyncCollectionDone, Collection: catalog.CollectionLiked})
	m = libRun(t, updated.(Model), cmd)
	sortCycle(t, m, []string{"A–Z", "Z–A", "Newest First", "Oldest First", "A–Z"})
}
