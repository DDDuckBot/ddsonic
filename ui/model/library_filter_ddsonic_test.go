package model

// ddsonic (#329): the contextual inline filter, / in a list, driven through
// the library's own keys over real catalog files and a recording station
// directory. Every fixture is synthetic.

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/catalog/sqlite"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/playlist"
)

// filterArtistCount is how many artists the large Local catalog holds.
const filterArtistCount = 3000

// filterAlbums is a large Local collection: filterArtistCount artists of one
// album each, named "Artist 0000"…, with Meridian Vale, Meridian Valley and
// a few non-ASCII names among them.
func filterAlbums() []sortAlbum {
	albums := make([]sortAlbum, 0, filterArtistCount)
	special := []sortAlbum{
		{"Harbour Lights", "Meridian Vale", 2001},
		{"Second Tide", "Meridian Valley", 2004},
		{"Kurzweil", "Dvořák Ensemble", 1990},
		{"Северный ветер", "Оркестр Севера", 1985},
		{"Midnight Ramen", "東京 Quartet", 2015},
	}
	albums = append(albums, special...)
	for i := len(special); i < filterArtistCount; i++ {
		albums = append(albums, sortAlbum{fmt.Sprintf("Record %04d", i), fmt.Sprintf("Artist %04d", i), 2000 + i%20})
	}
	return albums
}

// filterStore is a Local catalog file holding albums and their artists,
// each a member of the collection, as an index holds them.
func filterStore(t *testing.T, albums []sortAlbum) *sqlite.Store {
	t.Helper()
	store, err := sqlite.Open(context.Background(), filepath.Join(t.TempDir(), "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	ref := func(id string) catalog.Ref { return catalog.Ref{Provider: catalog.Local, ProviderID: id} }
	snap := catalog.Snapshot{Provider: catalog.Local, Collection: catalog.CollectionAlbums}
	for _, a := range albums {
		artist := catalog.ArtistRecord{Ref: ref("ar-" + a.artist), Name: a.artist}
		snap.Albums = append(snap.Albums, catalog.AlbumRecord{Ref: ref("al-" + a.title), Title: a.title, Year: a.year,
			Artists: []catalog.ArtistRecord{artist}})
		snap.Artists = append(snap.Artists, artist)
	}
	if err := store.ApplySnapshot(context.Background(), snap); err != nil {
		t.Fatal(err)
	}
	return store
}

// localArtistsModel opens Local → Artists over the large catalog.
func localArtistsModel(t *testing.T) Model {
	t.Helper()
	menu := library.LocalCatalog(filterStore(t, filterAlbums()), nil, "/music", nil)
	m := newLibraryModel(library.Menu("Music", library.Entry{Title: "Local", Open: menu}))
	m = resized(t, m, 120, 40)
	m = libEnter(t, m, "Local")
	m = libEnter(t, m, "Artists")
	if n := len(m.libTop().entries); n != filterArtistCount {
		t.Fatalf("Artists lists %d rows %q, want %d", n, libRowTitles(m), filterArtistCount)
	}
	return m
}

func highlighted(m Model) string {
	f := m.libTop()
	if f.cursor < 0 || f.cursor >= len(f.entries) {
		return ""
	}
	return f.entries[f.cursor].Title
}

// The owner's example: / and Meridian Va narrow Local's thousands of
// Artists at once, with the count of matches; Enter opens the artist as
// from the full list, Back returns to the filtered list on the same row,
// and Esc restores the full list with that artist still highlighted.
func TestFilterLocalArtistsEnterBackEsc(t *testing.T) {
	m := localArtistsModel(t)
	m = libPress(t, m, "/")
	m = typeText(t, m, "Meridian Va")
	if got := libRowTitles(m); strings.Join(got, ",") != "Meridian Vale,Meridian Valley" {
		t.Fatalf("filtered rows = %q, want the two Meridian artists", got)
	}
	wantInView(t, viewText(m), []string{"/ Meridian Va", "2 matches of 3000 total"}, []string{"Artist 0001"})
	if h := headerOf(m); !strings.Contains(h, "1/2") {
		t.Errorf("header %q does not count the matches", h)
	}

	m = libPress(t, m, "enter")
	if got := libCrumb(m); got != "Music / Local / Artists / Meridian Vale" {
		t.Fatalf("Enter opened %q, want Meridian Vale's albums", got)
	}
	if got := libRowTitles(m); len(got) != 1 || got[0] != "Harbour Lights" {
		t.Fatalf("Meridian Vale's albums = %q", got)
	}

	m = libPress(t, m, "esc")
	if got := libCrumb(m); got != "Music / Local / Artists" {
		t.Fatalf("Back went to %q", got)
	}
	if got := libRowTitles(m); len(got) != 2 || highlighted(m) != "Meridian Vale" {
		t.Fatalf("Back restored rows %q at %q, want the filtered list at Meridian Vale", got, highlighted(m))
	}
	wantInView(t, viewText(m), []string{"/ Meridian Va"}, nil)

	m = libPress(t, m, "esc")
	if got := libCrumb(m); got != "Music / Local / Artists" {
		t.Fatalf("Esc on the filtered list left it for %q", got)
	}
	if n := len(m.libTop().entries); n != filterArtistCount || highlighted(m) != "Meridian Vale" {
		t.Fatalf("Esc restored %d rows at %q, want all %d at Meridian Vale", n, highlighted(m), filterArtistCount)
	}
	wantInView(t, viewText(m), []string{"Meridian Vale"}, []string{"/ Meridian Va", "matches of"})
}

// albumModel opens an album of five tracks, a list the filter narrows.
func albumModel(t *testing.T) Model {
	t.Helper()
	album := library.TrackLevel("Seasons", nil, func(context.Context) ([]playlist.Track, error) {
		return tracksOf("Spring Rain", "Summer Haze", "Autumn Rain", "Winter Light", "Spring Again"), nil
	})
	m := newLibraryModel(library.Menu("Music", library.Entry{Title: "Seasons", Open: album}))
	m = resized(t, m, 120, 40)
	return libEnter(t, m, "Seasons")
}

// Enter on a filtered album track plays the whole album, in its order,
// from that track: the filter only chose the row. The rows keep their
// numbers in the album, and the album itself is unchanged after.
func TestFilterAlbumTrackPlaysTheWholeAlbum(t *testing.T) {
	m := albumModel(t)
	m = typeText(t, libPress(t, m, "/"), "rain")
	if got := libRowTitles(m); strings.Join(got, ",") != "Spring Rain,Autumn Rain" {
		t.Fatalf("filtered rows = %q", got)
	}
	wantInView(t, viewText(m), []string{"1. Spring Rain", "3. Autumn Rain", "2 matches of 5 total"}, []string{"Summer Haze"})
	m = libPress(t, m, "down")
	m = libPress(t, m, "enter")
	var queue []string
	for _, tr := range m.playlist.Tracks() {
		queue = append(queue, tr.Title)
	}
	if strings.Join(queue, ",") != "Spring Rain,Summer Haze,Autumn Rain,Winter Light,Spring Again" {
		t.Fatalf("queue = %q, want the whole album in order", queue)
	}
	if cur, _ := m.playlist.Current(); cur.Title != "Autumn Rain" {
		t.Fatalf("playing %q, want Autumn Rain", cur.Title)
	}
	if got := libRowTitles(m); len(got) != 2 {
		t.Fatalf("after Enter the list shows %q, want the filtered rows still", got)
	}
}

// While the filter's line has the keyboard every printable key is text,
// as the terminal sends it: q does not quit, ? and H open nothing, space
// and / are characters, Backspace edits. A sole match is not opened by
// typing. Tab hands the keyboard to the list, where / gives it back to the
// same filter; with no match the list says so.
func TestFilterTextIsLiteralFromTheTerminal(t *testing.T) {
	m := albumModel(t)
	m = pressSeq(t, m, "/")
	if !m.textEntry() || m.libraryQuitsOnQ() {
		t.Fatal("the filter's line does not have the keyboard")
	}
	for _, seq := range []string{"q", "?", "H", " ", "/", "\x7f", "\x7f", "\x7f", "\x7f", "\x7f"} {
		m = pressSeq(t, m, seq)
		if m.quitting || m.keymap.visible {
			t.Fatalf("%q acted instead of typing", seq)
		}
	}
	if got := m.libTop().filter.text; got != "" {
		t.Fatalf("after typing and erasing, filter = %q", got)
	}
	for _, seq := range []string{"w", "i", "n", "t"} {
		m = pressSeq(t, m, seq)
	}
	if got := libCrumb(m); got != "Music / Seasons" || len(m.libTop().entries) != 1 {
		t.Fatalf("a sole match: %q showing %q", got, libRowTitles(m))
	}
	if m.playlist.Len() != 0 {
		t.Fatal("typing played the sole match")
	}

	m = pressSeq(t, m, "\t") // the list's keys
	if m.textEntry() || m.libTop().filter.input {
		t.Fatal("Tab left the line the keyboard")
	}
	m = pressSeq(t, m, "/") // back to the same filter
	if !m.libTop().filter.input || m.libTop().filter.text != "wint" {
		t.Fatalf("/ from the list: input %v, text %q", m.libTop().filter.input, m.libTop().filter.text)
	}
	m = pressSeq(t, m, "x")
	wantInView(t, viewText(m), []string{"No matches", "0 matches of 5 total"}, []string{"Winter Light"})
}

// In All Stations, read a page at a time, the filter asks the directory for
// its matches: every one of the whole list, counted by the directory, and
// never the rows loaded alone. S keeps the filter. Esc reads the whole list
// again, on until the station highlighted, and highlights it there.
func TestFilterAllStationsAsksTheDirectory(t *testing.T) {
	dir := &pagedDirectory{n: 1000, size: 100, imported: true}
	m := openAllStations(t, dir)
	m = typeText(t, libPress(t, m, "/"), "07")
	if got := len(m.libTop().entries); got != 20 {
		t.Fatalf("filtered to %d rows, want the 20 stations holding 07", got)
	}
	// r3: the directory's own count of the matches, and no total of the
	// whole list, which a narrowed read does not count (and could go stale).
	wantInView(t, viewText(m), []string{"/ 07", "20 matches", "Station 007", "Station 070"}, []string{"Station 001", "matches of"})
	if h := headerOf(m); !strings.Contains(h, "1/20") {
		t.Errorf("header %q does not count the matches", h)
	}
	for _, call := range dir.callLog() {
		if strings.HasPrefix(call, "az:") && call != "az:" {
			t.Errorf("filtering read the whole list on: %q", call)
		}
	}

	m = libPress(t, m, "tab")
	m = libPress(t, m, "S")
	if f := m.libTop(); len(f.entries) != 20 || f.entries[0].Title != "Station 907" {
		t.Fatalf("S showed %d rows from %q, want the matches Z–A", len(f.entries), highlighted(m))
	}
	libSelect(t, &m, "Station 707")
	m = libPress(t, m, "esc")
	f := m.libTop()
	if f.filter.on || f.libTotal() != 1000 || highlighted(m) != "Station 707" {
		t.Fatalf("Esc: filter %v, %d rows in all, at %q; want the whole list at Station 707", f.filter.on, f.libTotal(), highlighted(m))
	}
	if !f.hasMore() {
		t.Error("Esc read the whole directory, not on until the station")
	}
	wantInView(t, viewText(m), []string{"Station 707", "/1000"}, []string{"matches of"})
}

// / is the contextual filter, and only that (owner, #329 7571189253): a
// list filters, while a menu, the Music root among them, does nothing with
// it and its key bar and keymap carry no / at all. Search opens only from
// its row at Music, where its results' / still returns to the query. In
// the queue, / is the queue's own filter, as it was.
func TestSlashFiltersOnlyWhereSupported(t *testing.T) {
	m, _ := newSearchModel(t)
	m = resized(t, m, 120, 40)
	if got := libKeyLabel(m, "/"); got != "" {
		t.Errorf("/ at the root is listed as %q, want no / key", got)
	}
	if view := viewText(m); strings.Contains(view, "/  Search") || strings.Contains(view, "/ Search") {
		t.Errorf("the root's key bar still offers / Search:\n%s", view)
	}
	for _, e := range m.buildKeymapEntries() {
		if strings.Contains(e.key, "/") {
			t.Errorf("the root's keymap lists %q %q", e.key, e.action)
		}
	}
	m = libPress(t, m, "/")
	if _, ok := m.libSearchLevel(); ok || m.libTop().filter.on || len(m.lib.stack) != 1 {
		t.Fatalf("/ at the root: search %v, filter %v, depth %d; want nothing", ok, m.libTop().filter.on, len(m.lib.stack))
	}

	m = libEnter(t, m, "Search") // the one way in
	if _, ok := m.libSearchLevel(); !ok || !m.lib.searchInput {
		t.Fatal("Enter on Search did not open it with the query focused")
	}
	m = typeText(t, m, "a/b")
	if !strings.Contains(viewText(m), "a/b") {
		t.Errorf("the query did not take / as text:\n%s", viewText(m))
	}
	m = libPress(t, m, "enter") // into the results
	m = libPress(t, m, "/")
	if !m.lib.searchInput {
		t.Error("/ in Search results did not return to the query")
	}

	sub := newLibraryModel(library.Menu("Music", library.Entry{Title: "Local", Open: library.Menu("Local",
		library.Entry{Title: "Albums", Open: library.Menu("Albums")}, library.Entry{Title: "Artists", Open: library.Menu("Artists")})}))
	sub = libEnter(t, resized(t, sub, 120, 40), "Local")
	if got := libKeyLabel(sub, "/"); got != "" {
		t.Errorf("/ in a source's menu is listed as %q, want no / key", got)
	}
	sub = libPress(t, sub, "/")
	if _, ok := sub.libSearchLevel(); ok || sub.libTop().filter.on || libCrumb(sub) != "Music / Local" {
		t.Fatalf("/ in a menu: search %v, filter %v, at %q; want nothing", ok, sub.libTop().filter.on, libCrumb(sub))
	}

	m = albumModel(t)
	if got := libKeyLabel(m, "/"); got != "Filter" {
		t.Errorf("/ in an album is %q, want Filter", got)
	}
	m = libPress(t, m, "/")
	if _, ok := m.libSearchLevel(); ok || !m.libTop().filter.on {
		t.Fatal("/ in a list did not filter it")
	}
	m = libPress(t, m, "tab") // the list's keys
	m = libPress(t, m, "tab") // the queue
	if m.lib.visible {
		t.Fatal("Tab from the list did not show the queue")
	}
	m = libPress(t, m, "/")
	if !m.search.active || !m.libTop().filter.on || m.libTop().filter.input {
		t.Fatalf("/ in the queue: queue filter %v, list filter input %v", m.search.active, m.libTop().filter.input)
	}
}

// The queue's filter narrows the queue where it is (owner, #329
// 7571189253): the Playlist pane keeps its header and its count, the
// Settings pane and the playback chrome stay, the filter's line sits above
// the matching rows, and the screen is still the Playlist, not a separate
// Filter screen. Esc shows the whole queue again; Enter plays the match in
// the whole queue, as before.
func TestQueueFilterStaysInThePlaylistView(t *testing.T) {
	m := albumModel(t)
	m = libPress(t, m, "enter") // plays the album: five tracks in the queue
	m = libPress(t, m, "tab")
	if m.lib.visible || m.playlist.Len() != 5 {
		t.Fatalf("queue: library visible %v, %d tracks", m.lib.visible, m.playlist.Len())
	}
	before := viewText(m)
	if !strings.Contains(before, "Playlist") || !strings.Contains(before, "VOL") {
		t.Fatalf("the queue view lacks its panes before /:\n%s", before)
	}

	m = libPress(t, m, "/")
	m = typeText(t, m, "autumn") // the queue's own matching, as before
	view := viewText(m)
	wantInView(t, view, []string{"Playlist ──", "[1/5]", "VOL", "/ autumn", "of 5 total", "3. Autumn Rain"},
		[]string{"Summer Haze", "Winter Light", "[Filter]"})
	if !strings.Contains(view, "[Playlist]") {
		t.Errorf("the screen is not the Playlist while filtering:\n%s", view)
	}
	if i, j := strings.Index(view, "Playlist ──"), strings.Index(view, "/ autumn"); i < 0 || j < i {
		t.Errorf("the filter line is not under the Playlist header:\n%s", view)
	}
	if got, want := strings.Count(view, "\n"), strings.Count(before, "\n"); got != want {
		t.Errorf("the frame is %d rows while filtering, %d before", got, want)
	}

	m = libPress(t, m, "enter")
	if m.search.active || m.playlist.Index() != 2 || m.playlist.Len() != 5 {
		t.Fatalf("Enter: filter %v, playing %d of %d; want Autumn Rain (2) of the whole queue", m.search.active, m.playlist.Index(), m.playlist.Len())
	}

	m = typeText(t, libPress(t, m, "/"), "zzz")
	wantInView(t, viewText(m), []string{"Playlist ──", "VOL", "No matches"}, []string{"[Filter]"})
	m = libPress(t, m, "esc")
	wantInView(t, viewText(m), []string{"Spring Rain", "Summer Haze", "Winter Light"}, []string{"/ zzz"})
}

// The filter folds case and accents, and matches any script; S reorders
// the matches as it would the list; a reread of the catalog keeps the
// filter and the highlighted artist.
func TestFilterFoldsSortsAndSurvivesARefresh(t *testing.T) {
	m := localArtistsModel(t)
	m = typeText(t, libPress(t, m, "/"), "DVORAK")
	if got := libRowTitles(m); strings.Join(got, ",") != "Dvořák Ensemble" {
		t.Fatalf("DVORAK = %q", got)
	}
	m = libPress(t, m, "esc")
	m = typeText(t, libPress(t, m, "/"), "оркестр")
	if got := libRowTitles(m); strings.Join(got, ",") != "Оркестр Севера" {
		t.Fatalf("оркестр = %q", got)
	}
	m = libPress(t, m, "esc")

	m = typeText(t, libPress(t, m, "/"), "artist 000")
	if got := libRowTitles(m); len(got) != 5 || got[0] != "Artist 0005" {
		t.Fatalf("artist 000 = %q", got)
	}
	m = libPress(t, m, "tab")
	m = libPress(t, m, "S") // Z–A
	if got := libRowTitles(m); strings.Join(got, ",") != "Artist 0009,Artist 0008,Artist 0007,Artist 0006,Artist 0005" {
		t.Fatalf("S on the filter = %q", got)
	}
	m = libPress(t, m, "j")
	m = sendAll(t, m, CatalogSyncMsg{Provider: catalog.Local, Phase: CatalogSyncFinished})
	if got := libRowTitles(m); len(got) != 5 || highlighted(m) != "Artist 0008" || !m.libTop().filter.on {
		t.Fatalf("after a reread: %q at %q", got, highlighted(m))
	}
}

// ddsonic (#329, r2): a race held still. While the directory's matches for
// the text typed are still to come (the pause before the query, then the
// query in flight), Enter acts on nothing: not on a row of the results
// the text replaced, nor later on its own. The filter line keeps the
// keyboard. Once the matches land, Enter opens the highlighted match.
func TestFilterEnterWaitsForTheDirectorysMatches(t *testing.T) {
	dir := &pagedDirectory{n: 1000, size: 100, imported: true}
	m := openAllStations(t, dir)
	m = libPress(t, m, "/")
	var tick tea.Cmd
	for _, k := range []string{"0", "7"} {
		m, tick = pressKey(m, k) // the query's pause, held
	}
	if highlighted(m) != "Station 000" {
		t.Fatalf("before the matches land, %q is highlighted", highlighted(m))
	}
	nothingHappens := func(when string) {
		t.Helper()
		var cmd tea.Cmd
		m, cmd = pressKey(m, "enter")
		if cmd != nil || m.playlist.Len() != 0 || libCrumb(m) != "Music / Radio / Browse Stations / All Stations" {
			t.Fatalf("Enter %s acted (cmd %v, queue %d, at %q)", when, cmd != nil, m.playlist.Len(), libCrumb(m))
		}
		if !m.libTop().filter.input {
			t.Fatalf("Enter %s took the keyboard from the filter line", when)
		}
	}
	nothingHappens("during the pause")

	updated, load := m.Update(tick()) // the pause ends: the query starts
	m = updated.(Model)
	if load == nil {
		t.Fatal("the pause started no query")
	}
	nothingHappens("while the query runs")

	updated, after := m.Update(load()) // the matches land
	m = libRun(t, updated.(Model), after)
	if highlighted(m) != "Station 007" || len(m.libTop().entries) != 20 {
		t.Fatalf("the matches: %d rows at %q", len(m.libTop().entries), highlighted(m))
	}
	if m.playlist.Len() != 0 {
		t.Fatal("an earlier Enter was acted on when the matches landed")
	}
	m = libPress(t, m, "enter")
	if cur, _ := m.playlist.Current(); m.playlist.Len() != 1 || cur.Title != "Station 007" {
		t.Fatalf("Enter on the match played %q (%d)", cur.Title, m.playlist.Len())
	}
}

// ddsonic (#329, r3; Reviewer F2): Esc in a paged list highlights the
// station it had highlighted only by finding that station. Past the seek's
// bound (the Reviewer's probe: 12,000 stations), or once the station is
// gone, the whole list shows from its top: never the row at the filtered
// list's position.
func TestFilterEscOnAPagedListFindsTheStationOrShowsTheTop(t *testing.T) {
	dir := &pagedDirectory{n: 12000, size: 100, imported: true}
	m := openAllStations(t, dir)
	m = typeText(t, libPress(t, m, "/"), "1150")
	for range 6 {
		m = libPress(t, m, "down")
	}
	if highlighted(m) != "Station 11504" {
		t.Fatalf("highlighted %q among %q", highlighted(m), libRowTitles(m))
	}
	m = libPress(t, m, "esc")
	if f := m.libTop(); f.filter.on || f.libTotal() != 12000 || f.cursor != 0 || highlighted(m) != "Station 000" {
		t.Fatalf("Esc beyond the seek: filter %v, %d in all, cursor %d at %q; want the top", f.filter.on, f.libTotal(), f.cursor, highlighted(m))
	}
	wantInView(t, viewText(m), []string{"1/12000"}, []string{"matches"})

	// A small list whose highlighted station has left the directory.
	dir = &pagedDirectory{n: 1000, size: 100, imported: true}
	m = openAllStations(t, dir)
	m = typeText(t, libPress(t, m, "/"), "70")
	m = libPress(t, m, "tab")
	libSelect(t, &m, "Station 707")
	dir.mu.Lock()
	dir.n = 700 // Station 700 on are gone
	dir.mu.Unlock()
	m = libPress(t, m, "esc")
	if f := m.libTop(); f.filter.on || f.libTotal() != 700 || f.cursor != 0 || highlighted(m) != "Station 000" {
		t.Fatalf("Esc with the station gone: filter %v, %d in all, cursor %d at %q; want the top", f.filter.on, f.libTotal(), f.cursor, highlighted(m))
	}
}

// ddsonic (#330, F1): a changed filter on a paged list retires the old
// list's next page. A page still in flight from before the text changed is
// dropped when it lands, and moving during the pause asks nothing with the
// old token, so no stale page is read and no false error shows; the query
// reads its matches from the first page, as before.
func TestFilterChangeRetiresTheOldNextPage(t *testing.T) {
	staleReads := func(t *testing.T, dir *pagedDirectory) {
		t.Helper()
		for _, call := range dir.callLog() {
			if strings.Contains(call, "{") && !strings.HasSuffix(call, ":") {
				t.Errorf("a filtered read continued from an old page: %q", call)
			}
		}
	}
	settle := func(t *testing.T, m Model, tick tea.Cmd) Model {
		t.Helper()
		updated, load := m.Update(tick())
		m = libRun(t, updated.(Model), load)
		if f := m.libTop(); len(f.entries) != 20 || highlighted(m) != "Station 007" || f.hasMore() {
			t.Fatalf("the matches: %d rows at %q, more %v", len(f.entries), highlighted(m), f.hasMore())
		}
		if m.status.text != "" {
			t.Errorf("status %q after the matches landed", m.status.text)
		}
		return m
	}

	t.Run("a page in flight lands during the pause", func(t *testing.T) {
		dir := &pagedDirectory{n: 1000, size: 100, imported: true, strict: true}
		m := openAllStations(t, dir)
		var more tea.Cmd
		for more == nil && m.libTop().cursor < 99 {
			m, more = pressKey(m, "down") // held: the next page of the whole list
		}
		if more == nil {
			t.Fatal("moving down asked for no next page")
		}
		m = libPress(t, m, "/")
		var tick tea.Cmd
		for _, k := range []string{"0", "7"} {
			m, tick = pressKey(m, k)
		}
		m = libRun(t, m, more) // the old page lands before the query runs
		if f := m.libTop(); len(f.entries) != 100 || f.hasMore() {
			t.Fatalf("the old page landed: %d rows, more %v; want it dropped", len(f.entries), f.hasMore())
		}
		if m.status.text != "" {
			t.Errorf("status %q after the old page", m.status.text)
		}
		settle(t, m, tick)
		staleReads(t, dir)
	})

	t.Run("moving during the pause", func(t *testing.T) {
		dir := &pagedDirectory{n: 1000, size: 100, imported: true, strict: true}
		m := openAllStations(t, dir)
		m = libPress(t, m, "/")
		var tick tea.Cmd
		for _, k := range []string{"0", "7"} {
			m, tick = pressKey(m, k)
		}
		for range 70 { // near the end of the old rows, where a next page loads
			m = libPress(t, m, "down")
		}
		if m.status.text != "" {
			t.Errorf("status %q from moving during the pause", m.status.text)
		}
		staleReads(t, dir)
		settle(t, m, tick)
		if want := []string{"az:", "az{07}:"}; !slices.Equal(dir.callLog(), want) {
			t.Errorf("reads %q, want %q", dir.callLog(), want)
		}
	})
}
