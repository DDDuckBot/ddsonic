package library

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/catalog/sqlite"
)

// An entry kept from an earlier listing must not open whatever entity has
// its ID now: SQLite gives a removed row's ID to the next one inserted.
func TestRetainedEntriesSurviveIDReuse(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	snapshot := func(album, artist, track string) catalog.Snapshot {
		snap := catalog.Snapshot{Provider: catalog.Local, Collection: "files"}
		if album != "" {
			ar := catalog.ArtistRecord{Ref: catalog.Ref{Provider: catalog.Local, ProviderID: artist}, Name: artist}
			al := catalog.AlbumRecord{Ref: catalog.Ref{Provider: catalog.Local, ProviderID: "/m/" + album}, Title: album,
				Artists: []catalog.ArtistRecord{ar}}
			snap.Albums = []catalog.AlbumRecord{al}
			snap.Artists = []catalog.ArtistRecord{ar}
			snap.Tracks = []catalog.TrackRecord{{Ref: catalog.Ref{Provider: catalog.Local, ProviderID: "/m/" + track},
				Title: track, Album: &al, Artists: []catalog.ArtistRecord{ar}, PlayableURI: "/m/" + track}}
		}
		return snap
	}
	write := func(snap catalog.Snapshot) {
		t.Helper()
		if err := store.ApplySnapshot(ctx, snap); err != nil {
			t.Fatal(err)
		}
		if err := store.Sweep(ctx, catalog.Local); err != nil {
			t.Fatal(err)
		}
	}
	retain := func(menu string) Entry {
		t.Helper()
		root, err := LocalCatalog(store, nil, "/m", nil).Load(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range root {
			if e.Title == menu {
				entries, err := e.Open.Load(ctx)
				if err != nil || len(entries) != 1 {
					t.Fatalf("%s = %+v, %v", menu, entries, err)
				}
				return entries[0]
			}
		}
		t.Fatalf("no %s menu", menu)
		return Entry{}
	}

	write(snapshot("Album A", "Artist A", "Song A"))
	album, artist := retain("Albums"), retain("Artists")

	// A sync removes A; the next one brings B, which takes A's old IDs.
	write(snapshot("", "", ""))
	write(snapshot("Album B", "Artist B", "Song B"))
	if again := retain("Albums"); again.ID != album.ID {
		t.Fatalf("B got ID %s, A had %s: SQLite did not reuse the ID, so this test proves nothing", again.ID, album.ID)
	}

	for _, e := range []Entry{album, artist} {
		got, err := e.Open.Load(ctx)
		if !errors.Is(err, catalog.ErrNotFound) {
			var titles []string
			for _, g := range got {
				titles = append(titles, g.Title)
			}
			t.Errorf("retained %q opened %q, %v; want ErrNotFound, not B", e.Title, titles, err)
		}
	}

	// An entity that comes back under a new ID still opens.
	write(snapshot("Album A", "Artist A", "Song A"))
	if got, err := album.Open.Load(ctx); err != nil || len(got) != 1 || !strings.HasSuffix(got[0].Title, "Song A") {
		t.Errorf("A back under a new ID opened %+v, %v", got, err)
	}
}

// Results of a source that is not set up (left in the catalog by an earlier
// configuration) neither show nor take the places of results that would.
func TestSearchSkipsUnconfiguredSourcesBeforeRanking(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	spotify := catalog.Snapshot{Provider: catalog.Spotify, Collection: "albums"}
	for i := range 25 {
		spotify.Albums = append(spotify.Albums, catalog.AlbumRecord{
			Ref: catalog.Ref{Provider: catalog.Spotify, ProviderID: fmt.Sprint("al", i)}, Title: "Planets"})
	}
	liked := catalog.Snapshot{Provider: catalog.Spotify, Collection: "liked", Tracks: []catalog.TrackRecord{{
		Ref: catalog.Ref{Provider: catalog.Spotify, ProviderID: "t1"}, Title: "Planets", PlayableURI: "spotify:track:t1"}}}
	local := catalog.AlbumRecord{Ref: catalog.Ref{Provider: catalog.Local, ProviderID: "/m/holst"}, Title: "The Planets Suite"}
	files := catalog.Snapshot{Provider: catalog.Local, Collection: "files", Albums: []catalog.AlbumRecord{local}}
	for _, snap := range []catalog.Snapshot{spotify, liked, files} {
		if err := store.ApplySnapshot(ctx, snap); err != nil {
			t.Fatal(err)
		}
	}
	view := newCatalogView(store, Sources{Catalog: store, MusicDir: "/m"}) // no Spotify

	titles := func(query string) []string {
		t.Helper()
		entries, err := view.results(ctx, query)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, e := range entries {
			if e.Section != beyondSection {
				out = append(out, e.Section+": "+e.Title)
			}
		}
		return out
	}
	if got := titles("planets"); !slices.Equal(got, []string{"Albums: The Planets Suite"}) {
		t.Errorf("search = %q, want only the local album, no Spotify album or track", got)
	}
	// source: is retired from the screen (#325): naming Spotify neither
	// searches it nor hides Local.
	if got := titles("source:spotify planets"); !slices.Equal(got, []string{"Albums: The Planets Suite"}) {
		t.Errorf("source:spotify = %q, want only the local album still", got)
	}
}

// A searched track kept from an earlier search plays itself, never the
// track that took its ID, even when its album's ID was reused too.
func TestRetainedSearchTrackSurvivesIDReuse(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	write := func(name string) {
		t.Helper()
		snap := catalog.Snapshot{Provider: catalog.Local, Collection: "files"}
		if name != "" {
			al := catalog.AlbumRecord{Ref: catalog.Ref{Provider: catalog.Local, ProviderID: "/m/" + name}, Title: "Album " + name}
			snap.Albums = []catalog.AlbumRecord{al}
			snap.Tracks = []catalog.TrackRecord{{Ref: catalog.Ref{Provider: catalog.Local, ProviderID: "/m/" + name + ".flac"},
				Title: "Song " + name, Album: &al, PlayableURI: "/m/" + name + ".flac"}}
		}
		if err := store.ApplySnapshot(ctx, snap); err != nil {
			t.Fatal(err)
		}
		if err := store.Sweep(ctx, catalog.Local); err != nil {
			t.Fatal(err)
		}
	}
	view := newCatalogView(store, Sources{Catalog: store, MusicDir: "/m"})
	write("A")
	entries, err := view.results(ctx, "song")
	if err != nil {
		t.Fatal(err)
	}
	var song Entry
	for _, e := range entries {
		if e.Track != nil {
			song = e
		}
	}
	if song.PlayFrom == nil {
		t.Fatalf("no track row in %+v", entries)
	}
	write("")
	write("B") // takes A's album and track IDs
	tracks, at, err := song.PlayFrom(ctx)
	if err != nil || len(tracks) != 1 || tracks[at].Path != "/m/A.flac" {
		var paths []string
		for _, tr := range tracks {
			paths = append(paths, tr.Path)
		}
		t.Errorf("retained Song A plays %q from %d, %v; want only /m/A.flac", paths, at, err)
	}
}

// A large local library's matches cannot crowd another source's out of
// search: Local's many strong matches for "sym" fill more than the
// catalog's candidate pool, yet Spotify's one weaker match is in its tab.
func TestSearchLargeSourceStarvesNoOther(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	local := catalog.Snapshot{Provider: catalog.Local, Collection: "files"}
	for i := range 250 {
		path := fmt.Sprintf("/m/%d.flac", i)
		local.Tracks = append(local.Tracks, catalog.TrackRecord{Ref: catalog.Ref{Provider: catalog.Local, ProviderID: path},
			Title: fmt.Sprintf("Symphony %d", i), PlayableURI: path})
	}
	liked := catalog.Snapshot{Provider: catalog.Spotify, Collection: catalog.CollectionLiked, Tracks: []catalog.TrackRecord{{
		Ref: catalog.Ref{Provider: catalog.Spotify, ProviderID: "t1"}, Title: "Movement from a longer symphonic suite",
		PlayableURI: "spotify:track:t1"}}}
	for _, snap := range []catalog.Snapshot{local, liked} {
		if err := store.ApplySnapshot(ctx, snap); err != nil {
			t.Fatal(err)
		}
	}
	sp := &liveSpotify{fakeProvider: fakeProvider{name: "Spotify"}}
	search := child(t, Root(Sources{Spotify: sp, Local: &fakeProvider{name: "Local"}, MusicDir: "/m",
		Catalog: store, Synced: spotifySynced(sp)}), "Search")
	var spotify, localTracks []string
	for _, e := range searchFor(t, search, "sym") {
		switch {
		case e.Track == nil:
		case e.Source == catalog.Spotify:
			spotify = append(spotify, e.Title)
		case e.Source == catalog.Local:
			localTracks = append(localTracks, e.Title)
		}
	}
	if !slices.Equal(spotify, []string{"Movement from a longer symphonic suite"}) || len(localTracks) != 20 {
		t.Errorf("Spotify tracks = %q, Local tracks = %d; want Spotify's match and a full Local section", spotify, len(localTracks))
	}
}

// Typing an artist's name keeps finding it at every keystroke, in every
// source: the one letter begun after a word ("Ozzy O") is the start of the
// next word, as "Ozzy Os" is, not a whole word no name has.
func TestSearchFollowsTypingIntoTheNextWord(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	ozzy := catalog.ArtistRecord{Ref: catalog.Ref{Provider: catalog.Spotify, ProviderID: "6ZLTlhejhndI4Rh53vYhrY"}, Name: "Ozzy Osbourne"}
	followed := catalog.Snapshot{Provider: catalog.Spotify, Collection: catalog.CollectionArtists, Artists: []catalog.ArtistRecord{ozzy}}
	liked := catalog.Snapshot{Provider: catalog.Spotify, Collection: catalog.CollectionLiked, Tracks: []catalog.TrackRecord{{
		Ref: catalog.Ref{Provider: catalog.Spotify, ProviderID: "t1"}, Title: "Crazy Train",
		Artists: []catalog.ArtistRecord{ozzy}, PlayableURI: "spotify:track:t1"}}}
	localOzzy := catalog.ArtistRecord{Ref: catalog.Ref{Provider: catalog.Local, ProviderID: "Ozzy Osbourne"}, Name: "Ozzy Osbourne"}
	files := catalog.Snapshot{Provider: catalog.Local, Collection: "files", Artists: []catalog.ArtistRecord{localOzzy},
		Tracks: []catalog.TrackRecord{{Ref: catalog.Ref{Provider: catalog.Local, ProviderID: "/m/bark.flac"}, Title: "Bark at the Moon",
			Artists: []catalog.ArtistRecord{localOzzy}, PlayableURI: "/m/bark.flac"}}}
	for _, snap := range []catalog.Snapshot{followed, liked, files} {
		if err := store.ApplySnapshot(ctx, snap); err != nil {
			t.Fatal(err)
		}
	}
	sp := &liveSpotify{fakeProvider: fakeProvider{name: "Spotify"}}
	search := child(t, Root(Sources{Spotify: sp, Local: &fakeProvider{name: "Local"}, MusicDir: "/m",
		Catalog: store, Synced: spotifySynced(sp)}), "Search")
	want := []string{
		"local Artists: Ozzy Osbourne", "local Tracks: Bark at the Moon",
		"spotify Artists: Ozzy Osbourne", "spotify Tracks: Crazy Train",
	}
	for _, query := range []string{"Ozzy", "Ozzy O", "Ozzy Os", "Ozzy Osb", "Ozzy Osbourne"} {
		var got []string
		for _, e := range searchFor(t, search, query) {
			if e.Section == "Artists" || e.Section == "Tracks" {
				got = append(got, e.Source+" "+e.Section+": "+e.Title)
			}
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%q = %q, want %q", query, got, want)
		}
	}
}

// Local Genres lists spellings that differ only in case or surrounding
// whitespace as one genre, and opening it lists every album counted.
func TestLocalGenresGroupSpellings(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	snap := catalog.Snapshot{Provider: catalog.Local, Collection: "files"}
	for _, album := range []struct {
		title  string
		genres []string
	}{
		{"Alpha", []string{"rock", "Rock "}}, // two spellings, one album
		{"Beta", []string{"ROCK"}},
		{"Gamma", []string{" Rock"}},
		{"Delta", []string{"pop"}},
	} {
		al := catalog.AlbumRecord{Ref: catalog.Ref{Provider: catalog.Local, ProviderID: "/m/" + album.title}, Title: album.title}
		snap.Albums = append(snap.Albums, al)
		for i, g := range album.genres {
			path := fmt.Sprintf("/m/%s/%d.flac", album.title, i)
			snap.Tracks = append(snap.Tracks, catalog.TrackRecord{Ref: catalog.Ref{Provider: catalog.Local, ProviderID: path},
				Title: path, Album: &al, PlayableURI: path, Genre: g})
		}
	}
	if err := store.ApplySnapshot(ctx, snap); err != nil {
		t.Fatal(err)
	}
	genres := load(t, localGenresLevel(t, LocalCatalog(store, nil, "/m", nil)))
	var got []string
	for _, g := range genres {
		got = append(got, g.Title+" · "+g.Detail)
	}
	if want := []string{"pop · 1 album", "Rock · 3 albums"}; !slices.Equal(got, want) {
		t.Fatalf("genres = %q, want %q", got, want)
	}
	if got := titles(load(t, genres[1].Open)); !slices.Equal(got, []string{"Alpha", "Beta", "Gamma"}) {
		t.Errorf("Rock albums = %q", got)
	}
	if got := titles(load(t, genres[0].Open)); !slices.Equal(got, []string{"Delta"}) {
		t.Errorf("pop albums = %q", got)
	}
}
