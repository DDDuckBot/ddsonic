package sqlite

import (
	"context"
	"slices"
	"testing"

	"github.com/bjarneo/cliamp/catalog"
)

// seedGenres indexes one local album per entry of albums, each with one
// track per raw genre tag, as the local indexer stores them.
func seedGenres(t *testing.T, albums map[string][]string) *Store {
	t.Helper()
	s := openTemp(t)
	snap := catalog.Snapshot{Provider: catalog.Local, Collection: "files"}
	for title, genres := range albums {
		al := catalog.AlbumRecord{Ref: ref(catalog.Local, "/m/"+title), Title: title}
		snap.Albums = append(snap.Albums, al)
		for i, g := range genres {
			path := "/m/" + title + "/" + string(rune('a'+i)) + ".flac"
			snap.Tracks = append(snap.Tracks, catalog.TrackRecord{Ref: ref(catalog.Local, path),
				Title: path, Album: &al, PlayableURI: path, Genre: g})
		}
	}
	apply(t, s, snap)
	return s
}

func albumTitles(albums []catalog.Album) []string {
	out := []string{}
	for _, a := range albums {
		out = append(out, a.Title)
	}
	return out
}

// Genres group spellings that differ only in case or surrounding
// whitespace, under one deterministic spelling; every other difference,
// inner whitespace and punctuation included, stays its own genre.
func TestGenresGroupCaseAndEdgeWhitespace(t *testing.T) {
	s := seedGenres(t, map[string][]string{
		// An exact three-way tie: the mixed-case spelling wins.
		"A": {"rock"}, "B": {"Rock"}, "C": {"\u00a0ROCK\t"},
		// One album with two spellings of a genre counts once; it is also
		// listed under its other genre.
		"D": {" Hip Hop", "hip hop ", "Hip-Hop"}, "L": {"HIP HOP"},
		"E": {"Hip  Hop"},
		// The spelling most albums use wins, even all lower case.
		"I": {"jazz"}, "J": {"jazz"}, "K": {"Jazz"},
		// No mixed case in a tie: the byte-wise smallest wins.
		"R": {"R&B"}, "S": {"r&b"},
		// Case groups beyond ASCII.
		"F": {"électro"}, "G": {"Électro"}, "H": {"électro"},
		// A blank genre is no genre.
		"Z": {"  "},
	})
	ctx := context.Background()
	got, err := s.Genres(ctx, catalog.Local)
	if err != nil {
		t.Fatal(err)
	}
	want := []catalog.Genre{
		{Name: "Hip  Hop", AlbumCount: 1},
		{Name: "Hip Hop", AlbumCount: 2},
		{Name: "Hip-Hop", AlbumCount: 1},
		{Name: "jazz", AlbumCount: 3},
		{Name: "R&B", AlbumCount: 2},
		{Name: "Rock", AlbumCount: 3},
		{Name: "électro", AlbumCount: 3},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("Genres() =\n%#v\nwant\n%#v", got, want)
	}

	members := []struct {
		variants []string
		want     []string
	}{
		{[]string{"Hip  Hop", " hip  hop "}, []string{"E"}},
		{[]string{"Hip Hop", "hip hop", "HIP HOP", " Hip Hop\t"}, []string{"D", "L"}},
		{[]string{"Hip-Hop", "hip-hop"}, []string{"D"}},
		{[]string{"jazz", "Jazz", "JAZZ"}, []string{"I", "J", "K"}},
		{[]string{"R&B", "r&b"}, []string{"R", "S"}},
		{[]string{"Rock", "rock", "ROCK", " rOcK "}, []string{"A", "B", "C"}},
		{[]string{"électro", "Électro", "ÉLECTRO"}, []string{"F", "G", "H"}},
		{[]string{"", "  ", "Rock and Roll", "Hip Hop"}, []string{}},
	}
	for _, m := range members {
		for _, v := range m.variants {
			albums, err := s.GenreAlbums(ctx, catalog.Local, v)
			if err != nil {
				t.Fatalf("GenreAlbums(%q): %v", v, err)
			}
			if got := albumTitles(albums); !slices.Equal(got, m.want) {
				t.Errorf("GenreAlbums(%q) = %q, want %q", v, got, m.want)
			}
		}
	}
}

// Another provider's tracks neither join nor sway a provider's genres.
func TestGenresStayWithinProvider(t *testing.T) {
	s := seedGenres(t, map[string][]string{"A": {"Rock"}})
	other := catalog.AlbumRecord{Ref: sref("x"), Title: "X"}
	apply(t, s, catalog.Snapshot{Collection: "albums", Albums: []catalog.AlbumRecord{other},
		Tracks: []catalog.TrackRecord{{Ref: sref("x1"), Title: "x1", Album: &other, Genre: "ROCK"},
			{Ref: sref("x2"), Title: "x2", Album: &other, Genre: "rock"}}})
	ctx := context.Background()
	got, err := s.Genres(ctx, catalog.Local)
	if err != nil {
		t.Fatal(err)
	}
	if want := []catalog.Genre{{Name: "Rock", AlbumCount: 1}}; !slices.Equal(got, want) {
		t.Errorf("Genres(Local) = %#v, want %#v", got, want)
	}
	albums, err := s.GenreAlbums(ctx, catalog.Local, "ROCK")
	if err != nil {
		t.Fatal(err)
	}
	if got := albumTitles(albums); !slices.Equal(got, []string{"A"}) {
		t.Errorf("GenreAlbums(Local, ROCK) = %q", got)
	}
}
