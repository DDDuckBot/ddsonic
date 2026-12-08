package sqlite

// ddsonic (#326): the catalog reads of Local → Discover.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/catalog"
)

func localRef(id string) catalog.Ref { return catalog.Ref{Provider: catalog.Local, ProviderID: id} }

// localSnap is a local index of albums, each with one track, path
// "/m/<album>/1.flac".
func localSnap(albums ...string) catalog.Snapshot {
	snap := catalog.Snapshot{Provider: catalog.Local, Collection: "files"}
	for _, title := range albums {
		al := catalog.AlbumRecord{Ref: localRef("/m/" + title), Title: title}
		snap.Albums = append(snap.Albums, al)
		path := "/m/" + title + "/1.flac"
		snap.Tracks = append(snap.Tracks, catalog.TrackRecord{Ref: localRef(path), Title: title + " 1", Album: &al, PlayableURI: path})
	}
	return snap
}

// indexLocal applies a local index a little after the last, so each one's
// time is its own.
func indexLocal(t *testing.T, s *Store, albums ...string) {
	t.Helper()
	time.Sleep(3 * time.Millisecond)
	apply(t, s, localSnap(albums...))
}

func recentTitles(t *testing.T, s *Store, limit int) []string {
	t.Helper()
	albums, err := s.RecentAlbums(context.Background(), catalog.Local, limit)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, a := range albums {
		out = append(out, a.Title)
	}
	return out
}

// The first index's albums are left out; later ones are listed latest
// first, albums of one index by title; a later index keeps each album's
// time; an album that left and came back joined again.
func TestRecentAlbumsAfterTheFirstIndex(t *testing.T) {
	s := openTemp(t)
	indexLocal(t, s, "Planets", "Bolero")
	if got := recentTitles(t, s, 10); len(got) != 0 {
		t.Fatalf("after the first index = %q, want none", got)
	}
	indexLocal(t, s, "Planets", "Bolero", "Goldberg", "Abbey")
	indexLocal(t, s, "Planets", "Bolero", "Goldberg", "Abbey", "Mahler")
	if got := recentTitles(t, s, 10); !slices.Equal(got, []string{"Mahler", "Abbey", "Goldberg"}) {
		t.Errorf("recent = %q, want Mahler, then Abbey and Goldberg by title", got)
	}
	if got := recentTitles(t, s, 2); !slices.Equal(got, []string{"Mahler", "Abbey"}) {
		t.Errorf("limit 2 = %q", got)
	}
	if got := recentTitles(t, s, 0); len(got) != 0 {
		t.Errorf("limit 0 = %q", got)
	}
	for range 3 { // ordinary rescans
		indexLocal(t, s, "Planets", "Bolero", "Goldberg", "Abbey", "Mahler")
	}
	if got := recentTitles(t, s, 10); !slices.Equal(got, []string{"Mahler", "Abbey", "Goldberg"}) {
		t.Errorf("after rescans = %q", got)
	}
	// Goldberg's folder went away and came back: to the index, it joined
	// again (a removal is not told from a move or a deletion).
	indexLocal(t, s, "Planets", "Bolero", "Abbey", "Mahler")
	indexLocal(t, s, "Planets", "Bolero", "Goldberg", "Abbey", "Mahler")
	if got := recentTitles(t, s, 10); !slices.Equal(got, []string{"Goldberg", "Mahler", "Abbey"}) {
		t.Errorf("after Goldberg came back = %q", got)
	}
	// Spotify's albums are not Local's.
	apply(t, s, catalog.Snapshot{Collection: catalog.CollectionAlbums, Albums: []catalog.AlbumRecord{savedAlbum("x", time.Now())}})
	if got := recentTitles(t, s, 10); slices.Contains(got, "x") {
		t.Errorf("recent = %q, holds a Spotify album", got)
	}
}

// An album whose provider gave no date is never recent.
func TestRecentAlbumsLeaveOutUnknownTimes(t *testing.T) {
	s := openTemp(t)
	early := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	apply(t, s, catalog.Snapshot{Collection: catalog.CollectionAlbums, ProviderAddedAt: true,
		Albums: []catalog.AlbumRecord{savedAlbum("first", early), savedAlbum("undated", time.Time{}), savedAlbum("later", early.Add(time.Hour))}})
	albums, err := s.RecentAlbums(context.Background(), catalog.Spotify, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(albums) != 1 || albums[0].Title != "later" {
		t.Errorf("recent = %+v, want later alone", albums)
	}
}

// A draw is one of the library's members, of refs when given; none is
// ErrNotFound; a removed album or track is never drawn.
func TestRandomAlbumAndTrack(t *testing.T) {
	s := openTemp(t)
	ctx := context.Background()
	if _, err := s.RandomAlbum(ctx, catalog.Local, nil); !errors.Is(err, catalog.ErrNotFound) {
		t.Errorf("empty library: %v", err)
	}
	indexLocal(t, s, "A", "B", "C", "D")
	indexLocal(t, s, "A", "B", "C") // D's file is gone
	seenAlbums, seenTracks := map[string]int{}, map[string]int{}
	for range 200 {
		a, err := s.RandomAlbum(ctx, catalog.Local, nil)
		if err != nil {
			t.Fatal(err)
		}
		seenAlbums[a.Title]++
		tr, err := s.RandomTrack(ctx, catalog.Local, nil)
		if err != nil {
			t.Fatal(err)
		}
		if tr.PlayableURI != tr.Ref.ProviderID || tr.AlbumTitle == "" {
			t.Fatalf("track = %+v", tr)
		}
		seenTracks[tr.AlbumTitle]++
	}
	for _, seen := range []map[string]int{seenAlbums, seenTracks} {
		if len(seen) != 3 || seen["D"] > 0 {
			t.Errorf("drawn = %v, want A, B and C each, never D", seen)
		}
	}

	among := []catalog.Ref{localRef("/m/B"), localRef("/m/D"), localRef("/m/none")}
	for range 30 {
		a, err := s.RandomAlbum(ctx, catalog.Local, among)
		if err != nil || a.Title != "B" {
			t.Fatalf("among B, D (gone), none = %+v, %v; want B", a, err)
		}
		tr, err := s.RandomTrack(ctx, catalog.Local, []catalog.Ref{localRef("/m/C/1.flac"), localRef("/m/D/1.flac")})
		if err != nil || tr.Title != "C 1" {
			t.Fatalf("track among C, D (gone) = %+v, %v; want C's", tr, err)
		}
	}
	for _, refs := range [][]catalog.Ref{{}, {localRef("/m/D")}, {sref("/m/A")}} {
		if _, err := s.RandomAlbum(ctx, catalog.Local, refs); !errors.Is(err, catalog.ErrNotFound) {
			t.Errorf("among %v: %v, want not found", refs, err)
		}
	}
}

// BenchmarkDiscoverReads measures the reads over a library of 5,000
// albums of 12 tracks each.
func BenchmarkDiscoverReads(b *testing.B) {
	s, err := Open(context.Background(), b.TempDir()+"/library.db")
	if err != nil {
		b.Fatal(err)
	}
	defer s.Close()
	snap := catalog.Snapshot{Provider: catalog.Local, Collection: "files"}
	for i := range 5000 {
		al := catalog.AlbumRecord{Ref: localRef(fmt.Sprintf("/m/%d", i)), Title: fmt.Sprintf("Album %d", i)}
		snap.Albums = append(snap.Albums, al)
		for j := range 12 {
			path := fmt.Sprintf("/m/%d/%02d.flac", i, j)
			snap.Tracks = append(snap.Tracks, catalog.TrackRecord{Ref: localRef(path), Title: path, Album: &al, PlayableURI: path})
		}
	}
	ctx := context.Background()
	if err := s.ApplySnapshot(ctx, snap); err != nil {
		b.Fatal(err)
	}
	time.Sleep(3 * time.Millisecond)
	if err := s.ApplySnapshot(ctx, snap); err != nil {
		b.Fatal(err)
	}
	favs := make([]catalog.Ref, 500)
	for i := range favs {
		favs[i] = localRef(fmt.Sprintf("/m/%d/01.flac", i*7))
	}
	for _, c := range []struct {
		name string
		read func() error
	}{
		{"RecentAlbums", func() error { _, err := s.RecentAlbums(ctx, catalog.Local, 100); return err }},
		{"RandomAlbum", func() error { _, err := s.RandomAlbum(ctx, catalog.Local, nil); return err }},
		{"RandomTrack", func() error { _, err := s.RandomTrack(ctx, catalog.Local, nil); return err }},
		{"RandomFavoriteTrack500", func() error { _, err := s.RandomTrack(ctx, catalog.Local, favs); return err }},
	} {
		b.Run(c.name, func(b *testing.B) {
			for b.Loop() {
				if err := c.read(); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
