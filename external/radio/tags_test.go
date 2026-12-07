package radio

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/provider"
)

func TestFetchTagsCleansDuplicatesAndSortsByStationCount(t *testing.T) {
	d := &directory{tags: []Tag{
		{Name: "jazz", StationCount: 100},
		{Name: " Jazz ", StationCount: 25},
		{Name: "rock", StationCount: 200},
		{Name: "empty", StationCount: 0},
		{Name: "  ", StationCount: 10},
	}}
	d.serve(t)

	tags, err := FetchTags()
	if err != nil {
		t.Fatalf("FetchTags: %v", err)
	}
	if len(tags) != 2 {
		t.Fatalf("tags = %+v, want rock and jazz", tags)
	}
	if tags[0].Name != "rock" || tags[0].StationCount != 200 {
		t.Errorf("first tag = %+v, want rock with 200 stations", tags[0])
	}
	if tags[1].Name != "jazz" || tags[1].StationCount != 125 {
		t.Errorf("second tag = %+v, want merged jazz with 125 stations", tags[1])
	}
	if d.lastQuery.Get("order") != "stationcount" || d.lastQuery.Get("reverse") != "true" {
		t.Errorf("tag query = %v, want most stations first", d.lastQuery)
	}
	if d.lastQuery.Get("limit") != "100000" {
		t.Errorf("tag query limit = %q, want the complete index", d.lastQuery.Get("limit"))
	}
}

func TestFetchTagsWrapsTheOperationOnFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "down", http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)
	installCatalogClient(t, srv.URL)

	_, err := FetchTags()
	if err == nil || !strings.Contains(err.Error(), "fetch tags: radio-browser: HTTP 500") {
		t.Fatalf("FetchTags error = %v, want wrapped operation and transport context", err)
	}
}

func TestSanitizeTagLabelRemovesTerminalControls(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   string
		want string
	}{
		{name: "plain Unicode", in: "música pop", want: "música pop"},
		{name: "ANSI color", in: "\x1b[31mjazz\x1b[0m", want: "jazz"},
		{name: "terminal title", in: "\x1b]2;owned\ajazz", want: "jazz"},
		{name: "line controls", in: "smooth\njazz\t radio", want: "smooth jazz radio"},
		{name: "other controls", in: "r\x00o\x7fc\u0085k", want: "rock"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := sanitizeTagLabel(tc.in); got != tc.want {
				t.Fatalf("sanitizeTagLabel(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestTagBrowserListsTheDirectoryIndex(t *testing.T) {
	d := &directory{tags: []Tag{
		{Name: "pop", StationCount: 5723},
		{Name: "jazz", StationCount: 1134},
	}}
	d.serve(t)
	p := newPlaceProvider(t, "")

	browser := p.GenreBrowserFor(browseTagsID)
	if browser == nil {
		t.Fatal("GenreBrowserFor(tags) returned nil")
	}
	genres, err := browser.Genres()
	if err != nil {
		t.Fatalf("Genres: %v", err)
	}
	if len(genres) != 2 || genres[0].ID != "pop" || genres[0].Name != "pop (5723)" {
		t.Fatalf("genres = %+v, want directory tags with station counts", genres)
	}
	labeler, ok := browser.(provider.GenreLabeler)
	if !ok {
		t.Fatal("tag browser does not implement GenreLabeler")
	}
	if got := labeler.GenreLabel(); got != "Genres & Tags" {
		t.Fatalf("tag browser label = %q, want Genres & Tags", got)
	}
}

func TestTagBrowserKeepsRawTagIDButSanitizesItsLabel(t *testing.T) {
	raw := "\x1b[31mjazz\x1b[0m"
	d := &directory{tags: []Tag{{Name: raw, StationCount: 12}}}
	d.serve(t)
	p := newPlaceProvider(t, "")

	genres, err := p.GenreBrowserFor(browseTagsID).Genres()
	if err != nil {
		t.Fatalf("Genres: %v", err)
	}
	if len(genres) != 1 || genres[0].ID != raw || genres[0].Name != "jazz (12)" {
		t.Fatalf("genres = %+v, want raw query ID and safe display label", genres)
	}
}

func TestTagBrowserLoadsExactTagWithSelectedSort(t *testing.T) {
	d := &directory{stations: []CatalogStation{
		{Name: "Jazz FM", URL: "https://jazz.example/stream", Tags: "jazz,smooth jazz", Country: "UK", Codec: "AAC", Bitrate: 128, State: "London"},
	}}
	d.serve(t)
	p := newPlaceProvider(t, "")
	browser := p.GenreBrowserFor(browseTagsID)

	tracks, err := browser.GenreTracks("jazz", SortTrend)
	if err != nil {
		t.Fatalf("GenreTracks: %v", err)
	}
	want := []playlist.Track{{
		Path: "https://jazz.example/stream", Title: "Jazz FM [128k] · UK", Genre: "jazz,smooth jazz", Stream: true, Realtime: true,
		ProviderMeta: map[string]string{"radio.name": "Jazz FM", "radio.url": "https://jazz.example/stream", "radio.country": "UK", "radio.codec": "AAC", "radio.bitrate": "128", "radio.state": "London"},
	}}
	if !reflect.DeepEqual(tracks, want) {
		t.Fatalf("tracks = %+v, want %+v", tracks, want)
	}
	if d.lastQuery.Get("tag") != "jazz" || d.lastQuery.Get("tagExact") != "true" {
		t.Errorf("query = %v, want exact jazz tag", d.lastQuery)
	}
	if d.lastQuery.Get("order") != SortTrend || d.lastQuery.Get("limit") != "200" {
		t.Errorf("query = %v, want trending order and 200 results", d.lastQuery)
	}
}

func TestTagBrowserRejectsAnEmptyTag(t *testing.T) {
	p := newPlaceProvider(t, "")
	browser := p.GenreBrowserFor(browseTagsID)
	if _, err := browser.GenreTracks("  ", SortVotes); err == nil {
		t.Fatal("GenreTracks should reject an empty tag")
	}
}

func TestRadioBrowseEntriesOfferCountriesAndTags(t *testing.T) {
	p := newPlaceProvider(t, "")
	entries := p.BrowseEntries()
	ids := make([]string, 0, len(entries))
	for _, entry := range entries {
		ids = append(ids, entry.ID)
	}
	if !slices.Contains(ids, browseCountriesID) || !slices.Contains(ids, browseTagsID) {
		t.Fatalf("browse entries = %v, want countries and tags", ids)
	}
	if p.GenreBrowserFor("browse:unknown") != nil {
		t.Fatal("unknown browse route should not resolve a genre browser")
	}
}

func TestRefreshDoesNotRestoreAnInFlightTagIndex(t *testing.T) {
	var calls atomic.Int32
	firstStarted := make(chan struct{})
	releaseFirst := make(chan struct{})
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseFirst) }) }
	t.Cleanup(release)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if calls.Add(1) == 1 {
			close(firstStarted)
			<-releaseFirst
			_ = json.NewEncoder(w).Encode([]Tag{{Name: "stale", StationCount: 1}})
			return
		}
		_ = json.NewEncoder(w).Encode([]Tag{{Name: "fresh", StationCount: 2}})
	}))
	t.Cleanup(srv.Close)
	installCatalogClient(t, srv.URL)

	p := newPlaceProvider(t, "")
	browser := p.GenreBrowserFor(browseTagsID)
	firstDone := make(chan error, 1)
	go func() {
		_, err := browser.Genres()
		firstDone <- err
	}()

	select {
	case <-firstStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for the first tag request")
	}
	p.Refresh()
	release()
	if err := <-firstDone; err != nil {
		t.Fatalf("first Genres: %v", err)
	}

	genres, err := browser.Genres()
	if err != nil {
		t.Fatalf("second Genres: %v", err)
	}
	if len(genres) != 1 || !strings.HasPrefix(genres[0].Name, "fresh ") {
		t.Fatalf("genres after refresh = %+v, want a fresh second fetch", genres)
	}
	if got := calls.Load(); got != 2 {
		t.Fatalf("tag requests = %d, want 2", got)
	}
}

func TestFetchTagsGroupsWhitespaceAndControlVariants(t *testing.T) {
	d := &directory{tags: []Tag{
		{Name: "rock", StationCount: 100},
		{Name: "smooth jazz", StationCount: 30},
		{Name: "Smooth  Jazz", StationCount: 10},
		{Name: "smooth\tjazz", StationCount: 5},
		{Name: "\x1b[1msmooth\x00 jazz\x1b[0m", StationCount: 2},
		{Name: "SMOOTH JAZZ", StationCount: 1},
		{Name: "smoothjazz", StationCount: 4},
		{Name: "smooth-jazz", StationCount: 3},
		{Name: "\x00\x7f", StationCount: 9},
	}}
	d.serve(t)

	tags, err := FetchTags()
	if err != nil {
		t.Fatalf("FetchTags: %v", err)
	}
	got := make([]Tag, len(tags))
	for i, tag := range tags {
		got[i] = Tag{Name: tag.Name, StationCount: tag.StationCount}
	}
	want := []Tag{
		{Name: "rock", StationCount: 100},
		{Name: "smooth jazz", StationCount: 48},
		{Name: "smoothjazz", StationCount: 4},
		{Name: "smooth-jazz", StationCount: 3},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("tags = %+v, want %+v", got, want)
	}
	wantVariants := []string{"smooth jazz", "Smooth  Jazz", "smooth\tjazz", "\x1b[1msmooth\x00 jazz\x1b[0m"}
	if !reflect.DeepEqual(tags[1].variants, wantVariants) {
		t.Fatalf("smooth jazz variants = %q, want %q (case-only spellings already match)", tags[1].variants, wantVariants)
	}
	if !reflect.DeepEqual(tags[2].variants, []string{"smoothjazz"}) {
		t.Fatalf("smoothjazz variants = %q, want only its own spelling", tags[2].variants)
	}
}

func TestTagBrowserListsOneEntryForSpellingVariants(t *testing.T) {
	d := &directory{tags: []Tag{
		{Name: "smooth jazz", StationCount: 30},
		{Name: "smooth  jazz", StationCount: 10},
		{Name: "smooth\njazz", StationCount: 5},
		{Name: "smoothjazz", StationCount: 4},
	}}
	d.serve(t)
	p := newPlaceProvider(t, "")

	genres, err := p.GenreBrowserFor(browseTagsID).Genres()
	if err != nil {
		t.Fatalf("Genres: %v", err)
	}
	want := []provider.GenreInfo{
		{ID: "smooth jazz", Name: "smooth jazz (45)", Stations: provider.Counted(45)},
		{ID: "smoothjazz", Name: "smoothjazz (4)", Stations: provider.Counted(4)},
	}
	if !reflect.DeepEqual(genres, want) {
		t.Fatalf("genres = %+v, want %+v", genres, want)
	}
}

func TestTagBrowserLoadsStationsOfEverySpellingVariant(t *testing.T) {
	both := CatalogStation{Name: "Both", URL: "https://both.example/stream", Votes: 50}
	d := &directory{
		tags: []Tag{
			{Name: "smooth jazz", StationCount: 2},
			{Name: "smooth  jazz", StationCount: 2},
			{Name: "Smooth Jazz", StationCount: 1},
		},
		stationsByTag: map[string][]CatalogStation{
			"smooth jazz":  {{Name: "Main", URL: "https://main.example/stream", Votes: 10}, both},
			"smooth  jazz": {{Name: "Spaced", URL: "https://spaced.example/stream", Votes: 30}, both},
		},
	}
	d.serve(t)
	p := newPlaceProvider(t, "")
	browser := p.GenreBrowserFor(browseTagsID)
	genres, err := browser.Genres()
	if err != nil {
		t.Fatalf("Genres: %v", err)
	}
	if len(genres) != 1 {
		t.Fatalf("genres = %+v, want one grouped tag", genres)
	}
	// A refresh between listing and loading must not narrow the lookup.
	p.Refresh()
	d.queries = nil

	tracks, err := browser.GenreTracks(genres[0].ID, SortVotes)
	if err != nil {
		t.Fatalf("GenreTracks: %v", err)
	}
	var names []string
	for _, track := range tracks {
		names = append(names, track.ProviderMeta["radio.name"])
	}
	if want := []string{"Both", "Spaced", "Main"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("stations = %v, want every spelling's stations once, most voted first: %v", names, want)
	}
	var asked []string
	for _, q := range d.queries {
		if q.Get("tagExact") != "true" || q.Get("order") != SortVotes || q.Get("limit") != "200" {
			t.Errorf("query = %v, want exact tag, selected order, and 200 results", q)
		}
		asked = append(asked, q.Get("tag"))
	}
	if want := []string{"smooth jazz", "smooth  jazz"}; !reflect.DeepEqual(asked, want) {
		t.Fatalf("queried tags = %q, want each distinct spelling once: %q", asked, want)
	}
}

func TestTagBrowserQueriesASingleSpellingOnce(t *testing.T) {
	d := &directory{
		tags:     []Tag{{Name: "jazz", StationCount: 1}},
		stations: []CatalogStation{{Name: "Jazz FM", URL: "https://jazz.example/stream"}},
	}
	d.serve(t)
	p := newPlaceProvider(t, "")
	browser := p.GenreBrowserFor(browseTagsID)
	if _, err := browser.Genres(); err != nil {
		t.Fatalf("Genres: %v", err)
	}
	d.queries = nil

	tracks, err := browser.GenreTracks("jazz", SortName)
	if err != nil {
		t.Fatalf("GenreTracks: %v", err)
	}
	if len(tracks) != 1 || len(d.queries) != 1 || d.queries[0].Get("tag") != "jazz" {
		t.Fatalf("tracks = %+v, queries = %v, want one exact jazz query", tracks, d.queries)
	}
}

func TestMergeTagStationsFollowsTheSelectedOrderAndLimit(t *testing.T) {
	a := CatalogStation{Name: "alpha", URL: "a", Votes: 1, ClickCount: 30, ClickTrend: 2}
	b := CatalogStation{Name: "Bravo", URL: "b", Votes: 3, ClickCount: 10, ClickTrend: 3}
	c := CatalogStation{Name: "charlie", URL: "c", Votes: 2, ClickCount: 20, ClickTrend: 1}
	names := func(stations []CatalogStation) []string {
		out := make([]string, len(stations))
		for i, s := range stations {
			out[i] = s.Name
		}
		return out
	}
	for _, tc := range []struct {
		order string
		want  []string
	}{
		{SortVotes, []string{"Bravo", "charlie", "alpha"}},
		{SortClicks, []string{"alpha", "charlie", "Bravo"}},
		{SortTrend, []string{"Bravo", "alpha", "charlie"}},
		{SortName, []string{"alpha", "Bravo", "charlie"}},
	} {
		if got := names(mergeTagStations([]CatalogStation{c, a, b, a}, tc.order)); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("order %s = %v, want %v", tc.order, got, tc.want)
		}
	}
	if got := mergeTagStations([]CatalogStation{c, a, b, a}, SortRandom); len(got) != 3 {
		t.Errorf("random merge = %v, want the three distinct stations", names(got))
	}

	many := make([]CatalogStation, tagTrackLimit+5)
	for i := range many {
		many[i] = CatalogStation{Name: "s", URL: string(rune('a'+i%26)) + strings.Repeat("x", i/26), Votes: i}
	}
	got := mergeTagStations(many, SortVotes)
	if len(got) != tagTrackLimit || got[0].Votes != tagTrackLimit+4 {
		t.Fatalf("merged %d stations starting at %d votes, want the %d most voted", len(got), got[0].Votes, tagTrackLimit)
	}
}
