package library

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/provider"
)

// searchable is a Spotify provider that can also search live, and a radio
// provider with a directory.
type searchable struct{ liveSpotify }

func (*searchable) SearchTracks(context.Context, string, int) ([]playlist.Track, error) {
	return nil, nil
}

type directoryRadio struct{ fakeProvider }

func (*directoryRadio) SearchStations(q string) ([]provider.RankedTrack, error) {
	return unranked([]playlist.Track{{Path: "https://dir/" + q, Title: "Directory " + q}}), nil
}

func lref3(p, id string) catalog.Ref { return catalog.Ref{Provider: p, ProviderID: id} }

func newSearchFixture(t *testing.T) (*fakeCatalog, *searchable, Level) {
	t.Helper()
	cat, _, _ := newCatalogFixture()
	spotifyAlbum := cat.albums[0] // cached, ID 1
	localAlbum := catalog.Album{ID: 40, Ref: lref3(catalog.Local, "/m/holst"), Title: "The Planets", Artist: "Holst", Year: 1990}
	cat.albums = append(cat.albums, localAlbum)
	cat.albumTracks[40] = []catalog.Track{
		{ID: 41, Ref: lref3(catalog.Local, "/m/holst/1.flac"), Title: "Mars", AlbumID: 40, PlayableURI: "/m/holst/1.flac"},
		{ID: 42, Ref: lref3(catalog.Local, "/m/holst/2.flac"), Title: "Venus", AlbumID: 40, PlayableURI: "/m/holst/2.flac"},
	}
	cat.found = catalog.SearchResults{
		catalog.SearchArtist: {
			{Kind: catalog.SearchArtist, Provider: catalog.Spotify, Artist: &catalog.Artist{ID: 5, Ref: sref2("ar-ozawa"), Name: "Ozawa"}},
			{Kind: catalog.SearchArtist, Provider: catalog.Local, Artist: &catalog.Artist{ID: 6, Ref: lref3(catalog.Local, "holst"), Name: "Holst"}},
		},
		catalog.SearchAlbum: {
			{Kind: catalog.SearchAlbum, Provider: catalog.Spotify, Album: &spotifyAlbum},
			{Kind: catalog.SearchAlbum, Provider: catalog.Local, Album: &localAlbum},
		},
		catalog.SearchTrack: {
			{Kind: catalog.SearchTrack, Provider: catalog.Local, Track: &cat.albumTracks[40][1]},
		},
		catalog.SearchPlaylist: {
			{Kind: catalog.SearchPlaylist, Provider: catalog.Spotify, Playlist: &cat.playlists[0]},
		},
		catalog.SearchStation: {
			{Kind: catalog.SearchStation, Provider: catalog.Radio, Track: &catalog.Track{ID: 50, Ref: lref3(catalog.Radio, "https://wbgo"), Title: "WBGO", PlayableURI: "https://wbgo"}},
		},
	}
	sp := &searchable{liveSpotify{fakeProvider: fakeProvider{name: "Spotify"}}}
	root := Root(Sources{Spotify: sp, Local: &fakeProvider{name: "Local"}, Radio: &directoryRadio{fakeProvider{name: "Radio"}},
		MusicDir: "/m", Catalog: cat, Synced: spotifySynced(sp)})
	return cat, sp, child(t, root, "Search")
}

func searchFor(t *testing.T, root Level, query string) []Entry {
	t.Helper()
	sl, ok := root.(SearchLevel)
	if !ok {
		t.Fatalf("Search is %T, not a SearchLevel", root)
	}
	return load(t, sl.WithQuery(query))
}

// Each source's results are its own tab: Spotify, then Local, then Radio,
// each kind under its heading, then the row that searches the source beyond
// the catalog. The tab names the source, so its rows do not.
func TestSearchResultsBySourceTab(t *testing.T) {
	_, _, search := newSearchFixture(t)
	if got := load(t, search); len(got) != 0 {
		t.Errorf("empty query = %+v, want nothing", got)
	}
	if got := search.(SearchLevel).Sources(); !slices.Equal(got, []string{catalog.Spotify, catalog.Local, catalog.Radio}) {
		t.Errorf("tabs = %v", got)
	}
	rows := searchFor(t, search, "holst")
	type row struct{ source, section, title, detail string }
	var got []row
	for _, e := range rows {
		got = append(got, row{e.Source, e.Section, e.Title, e.Detail})
	}
	want := []row{
		{catalog.Spotify, "Artists", "Ozawa", ""},
		{catalog.Spotify, "Albums", "Cached", "Ozawa"},
		{catalog.Spotify, "Playlists", "Mine", "1 tracks"},
		{catalog.Spotify, beyondSection, "Search Spotify for “holst”", ""},
		{catalog.Local, "Artists", "Holst", ""},
		{catalog.Local, "Albums", "The Planets", "Holst · 1990"},
		{catalog.Local, "Tracks", "Venus", ""},
		{catalog.Radio, "Stations", "WBGO", ""},
		{catalog.Radio, beyondSection, "Search the radio directory for “holst”", ""},
	}
	if !slices.Equal(got, want) {
		t.Errorf("rows =\n%v\nwant\n%v", got, want)
	}
	ids := map[string]bool{}
	for _, e := range rows {
		if e.Section == beyondSection {
			continue
		}
		if e.ID == "" || ids[e.ID] {
			t.Errorf("row %q has ID %q, want a unique one", e.Title, e.ID)
		}
		ids[e.ID] = true
	}
	// The explicit rows carry the query without its operators.
	rows = searchFor(t, search, "artist:holst mars")
	var spotify, directory Entry
	for _, e := range rows {
		switch e.Section + e.Source {
		case beyondSection + catalog.Spotify:
			spotify = e
		case beyondSection + catalog.Radio:
			directory = e
		}
	}
	if spotify.Intent != IntentSearch || spotify.Query != "holst mars" {
		t.Errorf("Spotify row = %+v", spotify)
	}
	if got := titles(load(t, directory.Open)); !slices.Equal(got, []string{"Directory holst mars"}) {
		t.Errorf("radio directory = %v", got)
	}
}

// A large source's matches cannot take another's places: the catalog is
// asked for each source's own best results.
func TestSearchAsksForEachSourcesBest(t *testing.T) {
	cat, _, search := newSearchFixture(t)
	searchFor(t, search, "holst")
	q := cat.queries[len(cat.queries)-1]
	if !q.BySource || !slices.Equal(q.Providers, []string{catalog.Local, catalog.Radio, catalog.Spotify}) {
		t.Errorf("searched %+v, want each configured source's own results", q)
	}
}

// Without a music folder Local is not indexed and has no tab, so the Local
// rows the catalog still holds, from a folder set up before, are not
// searched: the query's sources are the tabs.
func TestSearchWithoutMusicFolderLeavesLocalOut(t *testing.T) {
	cat, _, _ := newSearchFixture(t)
	sp := &searchable{liveSpotify{fakeProvider: fakeProvider{name: "Spotify"}}}
	root := Root(Sources{Spotify: sp, Local: &fakeProvider{name: "Local"}, Radio: &directoryRadio{fakeProvider{name: "Radio"}},
		Catalog: cat, Synced: spotifySynced(sp)})
	search := child(t, root, "Search")
	tabs := search.(SearchLevel).Sources()
	if !slices.Equal(tabs, []string{catalog.Spotify, catalog.Radio}) {
		t.Errorf("tabs = %v, want no Local", tabs)
	}
	for _, query := range []string{"holst", "holst source:local"} {
		rows := searchFor(t, search, query)
		for _, e := range rows {
			if !slices.Contains(tabs, e.Source) {
				t.Errorf("%q: row %q of %q, which has no tab", query, e.Title, e.Source)
			}
		}
		if q := cat.queries[len(cat.queries)-1]; slices.Contains(q.Providers, catalog.Local) {
			t.Errorf("%q searched %v, want only the tabs' sources", query, q.Providers)
		}
	}
}

func TestSearchNoMatchesAndMore(t *testing.T) {
	cat, _, search := newSearchFixture(t)
	cat.found = nil
	// Every tab stays, saying it has no matches.
	if got := titles(searchFor(t, search, "zzz")); !slices.Equal(got, []string{
		noMatches, "Search Spotify for “zzz”", noMatches, noMatches, "Search the radio directory for “zzz”"}) {
		t.Errorf("no matches = %v", got)
	}

	var many []catalog.SearchResult
	for i := range 30 {
		many = append(many, catalog.SearchResult{Kind: catalog.SearchArtist, Provider: catalog.Local,
			Artist: &catalog.Artist{ID: int64(100 + i), Ref: lref3(catalog.Local, fmt.Sprint(i)), Name: fmt.Sprintf("Artist %d", i)}})
	}
	cat.found = catalog.SearchResults{catalog.SearchArtist: many}
	rows := searchFor(t, search, "artist")
	var artists int
	var more *Entry
	for i, e := range rows {
		if e.Section == "Artists" {
			if strings.HasPrefix(e.Title, "More") {
				more = &rows[i]
			} else {
				artists++
			}
		}
	}
	if artists != 5 || more == nil || more.Title != "More artists…" {
		t.Fatalf("artists shown = %d, more = %+v", artists, more)
	}
	if got := load(t, more.Open); len(got) != 30 {
		t.Errorf("More artists = %d rows, want all 30", len(got))
	}
	if last := cat.queries[len(cat.queries)-1]; !slices.Equal(last.Kinds, []catalog.SearchKind{catalog.SearchArtist}) ||
		!slices.Equal(last.Providers, []string{catalog.Local}) {
		t.Errorf("More searched kinds %v of %v, want artists of its tab's source", last.Kinds, last.Providers)
	}
}

func playFrom(t *testing.T, e Entry) ([]string, int) {
	t.Helper()
	if e.Track == nil || e.PlayFrom == nil {
		t.Fatalf("row %q is not a playable search track: %+v", e.Title, e)
	}
	tracks, i, err := e.PlayFrom(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var titles []string
	for _, tr := range tracks {
		titles = append(titles, tr.Title)
	}
	return titles, i
}

// A searched track plays its album from that track; a station plays alone,
// as a stream.
func TestSearchTrackPlaysItsAlbum(t *testing.T) {
	_, _, search := newSearchFixture(t)
	rows := searchFor(t, search, "venus")
	var venus, wbgo Entry
	for _, e := range rows {
		switch e.Title {
		case "Venus":
			venus = e
		case "WBGO":
			wbgo = e
		}
	}
	if got, i := playFrom(t, venus); !slices.Equal(got, []string{"Mars", "Venus"}) || i != 1 {
		t.Errorf("Venus plays %v from %d, want its album from Venus", got, i)
	}
	if got, i := playFrom(t, wbgo); !slices.Equal(got, []string{"WBGO"}) || i != 0 || !wbgo.Track.Stream || !wbgo.Track.Realtime {
		t.Errorf("station plays %v from %d, stream %v", got, i, wbgo.Track.Stream)
	}
}

// fetchCatalog fetches uncached albums, or fails like an offline one.
type fetchCatalog struct {
	*fakeCatalog
	offline bool
}

func (f *fetchCatalog) FetchAlbumTracks(_ context.Context, a catalog.Album) ([]catalog.Track, error) {
	if f.offline {
		return nil, errors.New("offline")
	}
	return []catalog.Track{{ID: 60, Ref: sref2("t60"), Title: "One"}, {ID: 61, Ref: sref2("t61"), Title: "Two", AlbumID: a.ID}}, nil
}

func TestSearchTrackFetchesUncachedAlbum(t *testing.T) {
	cat, _, _ := newCatalogFixture()
	fc := &fetchCatalog{fakeCatalog: cat}
	s := &catalogView{cat: fc, synced: map[string]*catalogBrowser{catalog.Spotify: {cat: fc}}}
	two := catalog.Track{ID: 61, Ref: sref2("t61"), Title: "Two", AlbumID: 2, PlayableURI: "spotify:track:t61"}
	e, ok := s.entry(catalog.SearchResult{Kind: catalog.SearchTrack, Provider: catalog.Spotify, Track: &two})
	if !ok {
		t.Fatal("track result dropped")
	}
	if got, i := playFrom(t, e); !slices.Equal(got, []string{"One", "Two"}) || i != 1 {
		t.Errorf("uncached album plays %v from %d, want it fetched", got, i)
	}
	fc.offline = true
	if got, i := playFrom(t, e); !slices.Equal(got, []string{"Two"}) || i != 0 {
		t.Errorf("offline plays %v from %d, want just the track", got, i)
	}
	lone := catalog.Track{ID: 70, Title: "Single", PlayableURI: "spotify:track:x"}
	e, _ = s.entry(catalog.SearchResult{Kind: catalog.SearchTrack, Provider: catalog.Spotify, Track: &lone})
	if got, _ := playFrom(t, e); !slices.Equal(got, []string{"Single"}) {
		t.Errorf("album-less track plays %v", got)
	}
}

func TestRootSearchWithoutCatalog(t *testing.T) {
	root := Root(Sources{Spotify: &fakeProvider{name: "Spotify"}})
	for _, e := range load(t, root) {
		if e.Title == "Search" && (e.Intent != IntentSearch || e.Open != nil) {
			t.Errorf("Search without a catalog = %+v, want the provider search intent", e)
		}
	}
}

// An uncached album holds only the tracks the catalog met elsewhere; when it
// cannot be fetched, only the searched track plays, never that fragment.
func TestSearchTrackNeverPlaysAPartialAlbum(t *testing.T) {
	cat, _, _ := newCatalogFixture()
	liked := catalog.Track{ID: 61, Ref: sref2("t61"), Title: "Two", AlbumID: 2, PlayableURI: "spotify:track:t61"}
	other := catalog.Track{ID: 62, Ref: sref2("t62"), Title: "Also liked", AlbumID: 2, PlayableURI: "spotify:track:t62"}
	cat.albumTracks[2] = []catalog.Track{liked, other} // album 2 is uncached
	for name, c := range map[string]catalog.Catalog{
		"no fetcher": cat,
		"offline":    &fetchCatalog{fakeCatalog: cat, offline: true},
	} {
		s := &catalogView{cat: c}
		e, _ := s.entry(catalog.SearchResult{Kind: catalog.SearchTrack, Provider: catalog.Spotify, Track: &liked})
		if got, i := playFrom(t, e); !slices.Equal(got, []string{"Two"}) || i != 0 {
			t.Errorf("%s: plays %v from %d, want just the track", name, got, i)
		}
	}
	s := &catalogView{cat: &fetchCatalog{fakeCatalog: cat}}
	e, _ := s.entry(catalog.SearchResult{Kind: catalog.SearchTrack, Provider: catalog.Spotify, Track: &liked})
	if got, i := playFrom(t, e); !slices.Equal(got, []string{"One", "Two"}) || i != 1 {
		t.Errorf("online: plays %v from %d, want the fetched album", got, i)
	}
}

// A playlist of any synced source opens from search, labelled with it.
func TestSearchPlaylistOfAnySyncedSource(t *testing.T) {
	cat, _, _ := newCatalogFixture()
	mix := catalog.Playlist{ID: 90, Ref: lref3("beta", "PLmix"), Name: "Road Trip", TrackCount: 1}
	cat.plTracks[90] = []catalog.Track{{ID: 91, Title: "Song", PlayableURI: "https://beta.example/x"}}
	cat.found = catalog.SearchResults{catalog.SearchPlaylist: {{Kind: catalog.SearchPlaylist, Provider: "beta", Playlist: &mix}}}
	yt := SyncedSource{Provider: "beta", Title: "Beta Music", Player: &fakeProvider{name: "Beta Music"},
		Collections: []string{catalog.CollectionPlaylists}}
	search := child(t, Root(Sources{Catalog: cat, Synced: []SyncedSource{yt}}), "Search")
	rows := searchFor(t, search, "road")
	if len(rows) == 0 || rows[0].Title != "Road Trip" || rows[0].Detail != "1 tracks" {
		t.Fatalf("rows = %+v", rows)
	}
	if got := load(t, rows[0].Open); len(got) != 1 || got[0].Track.Path != "https://beta.example/x" {
		t.Errorf("playlist tracks = %+v", got)
	}
}

// Each synced source that can search live gets its own row, in its tab.
func TestSearchLiveRowPerSearchableSource(t *testing.T) {
	cat, _, _ := newCatalogFixture()
	cat.found = nil
	yt := SyncedSource{Provider: "beta", Title: "Beta Music", Player: &searchable{liveSpotify{fakeProvider: fakeProvider{name: "Beta Music"}}},
		Collections: []string{catalog.CollectionPlaylists}}
	quiet := SyncedSource{Provider: "other", Title: "Other", Player: &fakeProvider{name: "Other"}, Collections: []string{catalog.CollectionPlaylists}}
	search := child(t, Root(Sources{Catalog: cat, Synced: []SyncedSource{yt, quiet}}), "Search")
	rows := searchFor(t, search, "x")
	if got := titles(rows); !slices.Equal(got, []string{noMatches, "Search Beta Music for “x”", noMatches}) {
		t.Errorf("rows = %v", got)
	}
	if got := search.(SearchLevel).Sources(); !slices.Equal(got, []string{"beta", "other"}) {
		t.Errorf("tabs = %v", got)
	}
	if live := rows[1]; live.Intent != IntentSearch || live.Provider != yt.Player || live.Query != "x" || live.Source != "beta" {
		t.Errorf("Beta row = %+v", live)
	}
}

// Rows record their source where it is decided: a source's root entry, and
// each row of a list that mixes sources.
func TestRowsCarryTheirSource(t *testing.T) {
	cat, sp, search := newSearchFixture(t)
	var got []string
	for _, e := range searchFor(t, search, "holst") {
		got = append(got, e.Title+"="+e.Source)
	}
	want := []string{"Ozawa=spotify", "Cached=spotify", "Mine=spotify", "Search Spotify for “holst”=spotify",
		"Holst=local", "The Planets=local", "Venus=local", "WBGO=radio", "Search the radio directory for “holst”=radio"}
	if !slices.Equal(got, want) {
		t.Errorf("search sources = %v, want %v", got, want)
	}

	root := Root(Sources{Spotify: sp, Local: &fakeProvider{name: "Local"}, Radio: &fakeProvider{name: "Radio"},
		MusicDir: "/m", Catalog: cat, Synced: spotifySynced(sp)})
	got = nil
	for _, e := range load(t, root) {
		got = append(got, e.Title+"="+e.Source)
	}
	if want := []string{"Spotify=spotify", "Local=local", "Radio=radio", "Search="}; !slices.Equal(got, want) {
		t.Errorf("root sources = %v, want %v", got, want)
	}
}

// Loads of one More… level can overlap (open, back out, open again before
// the first finishes); each must restrict its own query. Run with -race.
func TestSearchMoreLoadsOverlap(t *testing.T) {
	cat, _, _ := newCatalogFixture()
	s := &catalogView{cat: cat, synced: map[string]*catalogBrowser{catalog.Spotify: {cat: cat}}}
	more := s.more(catalog.ParseQuery("ozawa"), catalog.SearchAlbum, "Albums")
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := more.Load(context.Background()); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
}

// sharedRecording is a search fixture in which one recording is held by
// every kind of source at once: Local, Spotify and another synced source,
// with a radio station beside them.
func sharedRecording(t *testing.T) (*fakeCatalog, Level) {
	t.Helper()
	cat, _, _ := newCatalogFixture()
	held := func(id int64, provider, uri string) catalog.SearchResult {
		return catalog.SearchResult{Kind: catalog.SearchTrack, Provider: provider, Track: &catalog.Track{
			ID: id, Ref: lref3(provider, uri), Title: "Shared Song", Artist: "Echo Artist", PlayableURI: uri}}
	}
	cat.found = catalog.SearchResults{
		catalog.SearchTrack: {
			held(71, catalog.Local, "/m/echo/1.mp3"),
			held(72, catalog.Spotify, "spotify:track:t72"),
			held(73, "beta", "https://beta.example/v73"),
		},
		catalog.SearchStation: {{Kind: catalog.SearchStation, Provider: catalog.Radio,
			Track: &catalog.Track{ID: 74, Ref: lref3(catalog.Radio, "https://echo"), Title: "Echo FM", PlayableURI: "https://echo"}}},
	}
	sp := &searchable{liveSpotify{fakeProvider: fakeProvider{name: "Spotify"}}}
	beta := SyncedSource{Provider: "beta", Title: "Beta Music", Player: &fakeProvider{name: "Beta Music"},
		Collections: []string{catalog.CollectionLiked}}
	root := Root(Sources{Spotify: sp, Local: &fakeProvider{name: "Local"}, Radio: &directoryRadio{fakeProvider{name: "Radio"}},
		MusicDir: "/m", Catalog: cat, Synced: append(spotifySynced(sp), beta)})
	return cat, child(t, root, "Search")
}

// A recording held in several sources is one row in each source's tab.
// The tab names the source, so no row does, and what plays is the track as
// its source holds it.
func TestSearchTrackRowsSitInTheirSourceTab(t *testing.T) {
	_, search := sharedRecording(t)
	if got := search.(SearchLevel).Sources(); !slices.Equal(got, []string{catalog.Spotify, "beta", catalog.Local, catalog.Radio}) {
		t.Errorf("tabs = %v", got)
	}
	type row struct{ section, title, source, detail string }
	var got []row
	for _, e := range searchFor(t, search, "shared") {
		if e.Track == nil {
			continue
		}
		got = append(got, row{e.Section, e.Title, e.Source, e.Detail})
		if e.Track.Title != "Shared Song" && e.Track.Title != "Echo FM" || e.PlayFrom == nil {
			t.Errorf("row %q of %q plays %+v", e.Title, e.Source, *e.Track)
		}
	}
	want := []row{
		{"Tracks", "Shared Song", catalog.Spotify, ""},
		{"Tracks", "Shared Song", "beta", ""},
		{"Tracks", "Shared Song", catalog.Local, ""},
		{"Stations", "Echo FM", catalog.Radio, ""},
	}
	if !slices.Equal(got, want) {
		t.Errorf("track and station rows =\n%v\nwant\n%v", got, want)
	}
}

// "More tracks…" lists its tab's source's rows of the same kind.
func TestSearchMoreTracksOfItsSource(t *testing.T) {
	cat, search := sharedRecording(t)
	var many []catalog.SearchResult
	for i := range 60 {
		provider := []string{catalog.Local, catalog.Spotify}[i%2]
		many = append(many, catalog.SearchResult{Kind: catalog.SearchTrack, Provider: provider, Track: &catalog.Track{
			ID: int64(200 + i), Ref: lref3(provider, fmt.Sprint("t", i)), Title: fmt.Sprintf("Song %d", i), PlayableURI: fmt.Sprint("uri", i)}})
	}
	cat.found = catalog.SearchResults{catalog.SearchTrack: many}
	var more *Entry
	rows := searchFor(t, search, "song")
	for i, e := range rows {
		if e.Section == "Tracks" && strings.HasPrefix(e.Title, "More") && e.Source == catalog.Spotify {
			more = &rows[i]
		}
	}
	if more == nil {
		t.Fatalf("no Spotify More row among %v", titles(rows))
	}
	if got := more.Open.Title(); got != "Spotify tracks" {
		t.Errorf("More list titled %q, want its source named", got)
	}
	all := load(t, more.Open)
	if len(all) != 30 {
		t.Fatalf("More tracks = %d rows, want Spotify's 30", len(all))
	}
	for _, e := range all {
		if e.Source != catalog.Spotify || e.Detail != "" {
			t.Errorf("More row %q of %q is labelled %q", e.Title, e.Source, e.Detail)
		}
	}
}

// Outside search a list is one source's, and its track rows carry no
// label: an album's tracks, a playlist's, Favorites (Liked Songs).
func TestBrowsedTrackRowsCarryNoSourceLabel(t *testing.T) {
	_, _, root := newCatalogFixture()
	lists := map[string][]Entry{
		"an album's tracks":   load(t, child(t, child(t, root, "Albums"), "Cached")),
		"a playlist's tracks": load(t, child(t, child(t, root, "Playlists"), "Mine")),
		"Favorites":           load(t, child(t, root, "Favorites")),
	}
	for name, entries := range lists {
		tracks := 0
		for _, e := range entries {
			if e.Track == nil {
				continue
			}
			tracks++
			if e.Detail != "" {
				t.Errorf("%s: track row %q is labelled %q, want none", name, e.Title, e.Detail)
			}
		}
		if tracks == 0 {
			t.Errorf("%s: no track rows to check: %v", name, titles(entries))
		}
	}
}

// source: and type: are retired from the search screen (#325): its
// selectors choose the source and type, so the screen's search ignores
// them and searches every set-up source for every kind, while field terms
// and phrases keep their meaning. The query language (catalog.ParseQuery)
// is unchanged.
func TestSearchIgnoresRetiredOperators(t *testing.T) {
	cat, _, search := newSearchFixture(t)
	entries := searchFor(t, search, "artist:holst \"the planets\" source:radio type:album provider:spotify")
	q := cat.queries[len(cat.queries)-1]
	if !slices.Equal(q.Providers, []string{catalog.Local, catalog.Radio, catalog.Spotify}) || len(q.Kinds) != 0 {
		t.Errorf("searched providers %v kinds %v, want every configured source, every kind", q.Providers, q.Kinds)
	}
	want := []catalog.Term{{Field: catalog.FieldArtist, Text: "holst"}, {Text: "the planets", Phrase: true}}
	if !slices.Equal(q.Terms, want) {
		t.Errorf("terms %+v, want %+v", q.Terms, want)
	}
	var tabs []string
	for _, e := range entries {
		if !slices.Contains(tabs, e.Source) {
			tabs = append(tabs, e.Source)
		}
	}
	if !slices.Equal(tabs, []string{catalog.Spotify, catalog.Local, catalog.Radio}) {
		t.Errorf("tabs %v, want every source's", tabs)
	}
	if got := catalog.ParseQuery("source:radio type:album x"); !slices.Equal(got.Providers, []string{catalog.Radio}) || !slices.Equal(got.Kinds, []catalog.SearchKind{catalog.SearchAlbum}) {
		t.Errorf("the query language lost source:/type: %+v", got)
	}
}
