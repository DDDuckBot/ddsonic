package library

// ddsonic: S sorts the favorite tracks of Local and Spotify (§11, #301):
// Newest First, Oldest First, A–Z and Z–A, from the chronology each source
// actually records. Synthetic folders and catalogs only; nothing here
// reaches the network.

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/favorites"
	"github.com/bjarneo/cliamp/playlist"
)

// favoriteIDs names each row by the favorite it is: a Local track's path,
// or a missing favorite's stored ID.
func favoriteIDs(rows []Entry) []string {
	out := make([]string, len(rows))
	for i, e := range rows {
		switch {
		case e.LocalFavorite != nil:
			out[i] = filepath.Base(e.LocalFavorite.ID)
		case e.Track != nil:
			out[i] = filepath.Base(e.Track.Path)
		}
	}
	return out
}

// sortCycle names l's orders as S reaches them from the one it opens in,
// for the loaded rows.
func sortCycle(l SortableLevel, rows []Entry) []string {
	s := LoadedSort(l, OpeningSort(l), rows)
	var out []string
	for range l.Sorts() {
		out = append(out, SortName(l, s))
		s = NextLoadedSort(l, s, rows)
		if SortName(l, s) == out[0] {
			break
		}
	}
	return out
}

// arrangedFavorites is rows in order s of l, by favorite.
func arrangedFavorites(l SortableLevel, rows []Entry, s Sort) []string {
	_, out := Arrange(l, rows, s)
	return favoriteIDs(out)
}

// Local → Favorites → Tracks keeps no dates: the order the favorites were
// saved in is when each was favorited. It opens Newest First, the latest
// favorite on top as before, and S offers Oldest First, A–Z and Z–A, a
// favorite the library no longer has keeping its place in time.
func TestLocalFavoriteTracksSortByWhenFavorited(t *testing.T) {
	l := newLocalFavLib(t)
	for _, rel := range []string{"x/Mango.mp3", "x/apple.mp3", "x/Zebra.mp3"} {
		l.write(rel, rel)
	}
	if err := l.sync(); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"x/Mango.mp3", "gone/Kiwi.mp3", "x/apple.mp3", "x/Zebra.mp3"} {
		it := favorites.LocalItem{Kind: favorites.LocalTrack, ID: filepath.Join(l.dir, rel), Title: filepath.Base(rel[:len(rel)-4])}
		if _, err := l.favs.Toggle(it); err != nil {
			t.Fatal(err)
		}
	}
	level := child(t, child(t, l.local(), "Favorites"), "Tracks")
	s, ok := level.(SortableLevel)
	if !ok {
		t.Fatal("Favorites → Tracks is not sortable")
	}
	if _, ok := level.(CatalogLevel); !ok {
		t.Error("Favorites → Tracks is not reread when the index changes")
	}
	rows := load(t, level)
	if got, want := sortCycle(s, rows), []string{"Newest First", "Oldest First", "A–Z", "Z–A"}; !slices.Equal(got, want) {
		t.Errorf("S cycle = %q, want %q", got, want)
	}
	for _, c := range []struct {
		name string
		want []string
	}{
		{"Newest First", []string{"Zebra.mp3", "apple.mp3", "Kiwi.mp3", "Mango.mp3"}},
		{"Oldest First", []string{"Mango.mp3", "Kiwi.mp3", "apple.mp3", "Zebra.mp3"}},
		{"A–Z", []string{"apple.mp3", "Kiwi.mp3", "Mango.mp3", "Zebra.mp3"}},
		{"Z–A", []string{"Zebra.mp3", "Mango.mp3", "Kiwi.mp3", "apple.mp3"}},
	} {
		if got := arrangedFavorites(s, rows, sortNamed(t, s, c.name)); !slices.Equal(got, c.want) {
			t.Errorf("%s = %q, want %q", c.name, got, c.want)
		}
	}
	if got := favoriteIDs(rows); !slices.Equal(got, []string{"Zebra.mp3", "apple.mp3", "Kiwi.mp3", "Mango.mp3"}) {
		t.Errorf("loaded = %q, want the newest favorite first", got)
	}
}

// sortNamed is l's order named name.
func sortNamed(t *testing.T, l SortableLevel, name string) Sort {
	t.Helper()
	for _, s := range l.Sorts() {
		if SortName(l, s) == name {
			return s
		}
	}
	t.Fatalf("no order %q in %v", name, l.Sorts())
	return 0
}

// spotifyLiked is Spotify's Favorites over a catalog of liked tracks, its
// dates read by likedDates (nil: not qualified).
func spotifyLiked(t *testing.T, liked []catalog.Track, likedDates func(context.Context) (map[int64]time.Time, error)) (SortableLevel, []Entry) {
	t.Helper()
	cat, live, _ := newCatalogFixture()
	cat.liked = liked
	src := spotifySource(live)
	src.LikedDates = likedDates
	level := child(t, SyncedMenu(cat, src), "Favorites")
	s, ok := level.(SortableLevel)
	if !ok {
		t.Fatalf("Favorites is %T, not sortable", level)
	}
	if _, ok := level.(CatalogLevel); !ok {
		t.Error("Favorites is not reread after a sync")
	}
	if len(live.calls) != 0 {
		t.Errorf("Favorites called the provider: %v", live.calls)
	}
	return s, load(t, level)
}

// likedFixture is four liked tracks, newest liked first as the catalog
// lists them; "undated" has no date from Spotify.
var likedFixture = []catalog.Track{
	{ID: 4, Title: "undated", Artist: "Abbado", PlayableURI: "spotify:track:t4"},
	{ID: 3, Title: "Mango", Artist: "Zappa", PlayableURI: "spotify:track:t3"},
	{ID: 2, Title: "apple", Artist: "Yes", PlayableURI: "spotify:track:t2"},
	{ID: 1, Title: "Zebra", Artist: "Abba", PlayableURI: "spotify:track:t1"},
}

// Spotify's Favorites, its Liked Songs, sort by when each was liked, as
// Spotify dated it: Newest First by default, an undated track last both
// ways. A–Z is by track title, not the artist the row starts with.
func TestSpotifyFavoritesSortByWhenLiked(t *testing.T) {
	day := time.Date(2025, 1, 2, 3, 4, 5, 0, time.UTC)
	dates := map[int64]time.Time{3: day.Add(2 * time.Hour), 2: day.Add(time.Hour), 1: day}
	s, rows := spotifyLiked(t, likedFixture, func(context.Context) (map[int64]time.Time, error) { return dates, nil })
	if got, want := sortCycle(s, rows), []string{"Newest First", "Oldest First", "A–Z", "Z–A"}; !slices.Equal(got, want) {
		t.Errorf("S cycle = %q, want %q", got, want)
	}
	if got := titles(rows); !slices.Equal(got, []string{"Abbado - undated", "Zappa - Mango", "Yes - apple", "Abba - Zebra"}) {
		t.Errorf("rows = %q, want each shown as before", got)
	}
	for _, c := range []struct {
		name string
		want []string
	}{
		{"Newest First", []string{"t3", "t2", "t1", "t4"}},
		{"Oldest First", []string{"t1", "t2", "t3", "t4"}},
		{"A–Z", []string{"t2", "t3", "t4", "t1"}},
		{"Z–A", []string{"t1", "t4", "t3", "t2"}},
	} {
		_, got := Arrange(s, rows, sortNamed(t, s, c.name))
		var ids []string
		for _, e := range got {
			ids = append(ids, e.Track.Path[len("spotify:track:"):])
		}
		if !slices.Equal(ids, c.want) {
			t.Errorf("%s = %q, want %q", c.name, ids, c.want)
		}
	}
}

// A catalog written before Spotify's dates were kept apart lists its
// Favorites as before, but offers no time to sort by: the list opens A–Z,
// and S turns it Z–A and back.
func TestSpotifyFavoritesUnqualifiedDatesOfferNames(t *testing.T) {
	for name, dates := range map[string]func(context.Context) (map[int64]time.Time, error){
		"unqualified": func(context.Context) (map[int64]time.Time, error) { return nil, nil },
		"no reader":   nil,
	} {
		s, rows := spotifyLiked(t, likedFixture, dates)
		if len(rows) != 4 {
			t.Errorf("%s: %d rows, want all 4", name, len(rows))
		}
		if got, want := sortCycle(s, rows), []string{"A–Z", "Z–A"}; !slices.Equal(got, want) {
			t.Errorf("%s: S cycle = %q, want %q", name, got, want)
		}
	}
}

// Without a catalog, Spotify's Favorites are read live, and sort by the
// time Spotify's own response gives each liked track; one it gives none is
// last both ways. A list with no such time offers A–Z and Z–A alone.
func TestLiveSpotifyFavoritesSortByWhenLiked(t *testing.T) {
	liked := func(path, title, artist, at string) playlist.Track {
		tr := playlist.Track{Path: path, Title: title, Artist: artist}
		if at != "" {
			tr.ProviderMeta = map[string]string{SpotifyLikedAtMeta: at}
		}
		return tr
	}
	tracks := []playlist.Track{
		liked("t4", "undated", "Abbado", ""),
		liked("t3", "Mango", "Zappa", "2025-01-02T05:00:00Z"),
		liked("t2", "apple", "Yes", "2025-01-02T04:00:00Z"),
		liked("t1", "Zebra", "Abba", "2025-01-02T03:00:00Z"),
	}
	spot := &fakeSpotify{fakeProvider{name: "Spotify", tracks: map[string][]playlist.Track{SpotifyLikedSongsID: tracks}}}
	level := child(t, Spotify(spot), "Favorites")
	s, ok := level.(SortableLevel)
	if !ok {
		t.Fatalf("Favorites is %T, not sortable", level)
	}
	if _, ok := level.(AuthLevel); !ok {
		t.Error("Favorites no longer offers sign-in")
	}
	rows := load(t, level)
	if got, want := sortCycle(s, rows), []string{"Newest First", "Oldest First", "A–Z", "Z–A"}; !slices.Equal(got, want) {
		t.Errorf("S cycle = %q, want %q", got, want)
	}
	for _, c := range []struct {
		name string
		want []string
	}{
		{"Newest First", []string{"t3", "t2", "t1", "t4"}},
		{"Oldest First", []string{"t1", "t2", "t3", "t4"}},
		{"A–Z", []string{"t2", "t3", "t4", "t1"}},
	} {
		if got := arrangedFavorites(s, rows, sortNamed(t, s, c.name)); !slices.Equal(got, c.want) {
			t.Errorf("%s = %q, want %q", c.name, got, c.want)
		}
	}

	for i := range tracks {
		tracks[i].ProviderMeta = nil
	}
	rows = load(t, level)
	if got, want := sortCycle(s, rows), []string{"A–Z", "Z–A"}; !slices.Equal(got, want) {
		t.Errorf("undated S cycle = %q, want %q", got, want)
	}
}
