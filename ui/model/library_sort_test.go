package model

// ddsonic: S sorts the radio lists (#297), driven through the library's own
// keys.

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/external/radio"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/provider"
)

// sortRadio is a radio directory with one tag browser. Its tags and their
// stations carry the directory's numbers; asked counts every request.
type sortRadio struct {
	orderRadio
	tags  *sortTags
	asked *int
}

func (r sortRadio) GenreBrowserFor(string) provider.GenreBrowser { return r.tags }

type sortTags struct {
	label    string
	genres   []provider.GenreInfo
	stations []provider.RankedTrack
	// cut is what the directory's reply said about the limit cutting it,
	// which the stations alone may not show.
	cut   bool
	asked *int
}

func (b *sortTags) GenreLabel() string {
	if b.label == "" {
		return "Genres & Tags"
	}
	return b.label
}
func (*sortTags) GenreSortTypes() []provider.SortType { return []provider.SortType{{ID: "votes"}} }
func (b *sortTags) Genres() ([]provider.GenreInfo, error) {
	*b.asked++
	return slices.Clone(b.genres), nil
}
func (b *sortTags) GenreTracks(string, string) ([]playlist.Track, error) {
	*b.asked++
	var tracks []playlist.Track
	for _, s := range b.stations {
		tracks = append(tracks, s.Track)
	}
	return tracks, nil
}
func (b *sortTags) GenreStations(string, string) ([]provider.RankedTrack, error) {
	*b.asked++
	return slices.Clone(b.stations), nil
}
func (b *sortTags) GenreStationsCapped(string, string) ([]provider.RankedTrack, bool, error) {
	*b.asked++
	return slices.Clone(b.stations), b.cut, nil
}

// voted is a directory station named name at url with the votes given; a
// negative vote count stands for none reported.
func voted(name, url string, votes int) provider.RankedTrack {
	t := playlist.Track{Path: url, Title: name, Stream: true, Realtime: true,
		ProviderMeta: map[string]string{"radio.name": name, "radio.url": url}}
	if votes < 0 {
		return provider.RankedTrack{Track: t}
	}
	return provider.RankedTrack{Track: t, Votes: provider.Counted(votes)}
}

// unvoted is stations whose votes the directory did not give.
func unvoted(tracks ...playlist.Track) []provider.RankedTrack {
	ranked := make([]provider.RankedTrack, len(tracks))
	for i, t := range tracks {
		ranked[i] = provider.RankedTrack{Track: t}
	}
	return ranked
}

// openSortTags opens Radio → Browse Stations → Genres & Tags on tags.
func openSortTags(t *testing.T, tags *sortTags) (Model, *int) {
	t.Helper()
	return openSortCategories(t, "Genres & Tags", tags)
}

// openSortCategories opens Radio → Browse Stations → label on tags, a
// category browser that names itself label.
func openSortCategories(t *testing.T, label string, tags *sortTags) (Model, *int) {
	t.Helper()
	asked := new(int)
	tags.asked = asked
	tags.label = label
	m := newLibraryModel(library.Root(library.Sources{Radio: sortRadio{tags: tags, asked: asked}}))
	m = resized(t, m, 120, 40)
	for _, title := range []string{"Radio", "Browse Stations", label} {
		m = libEnter(t, m, title)
	}
	return m, asked
}

// rowPaths is each station row's stream URL, in the order shown.
func rowPaths(m Model) []string {
	var paths []string
	for _, e := range m.libTop().entries {
		if e.Track != nil {
			paths = append(paths, e.Track.Path)
		}
	}
	return paths
}

func selectPath(t *testing.T, m *Model, path string) {
	t.Helper()
	f := m.libTop()
	for i, e := range f.entries {
		if e.Track != nil && e.Track.Path == path {
			f.cursor = i
			return
		}
	}
	t.Fatalf("no station %s in %q", path, f.level.Title())
}

func selectedPath(m Model) string {
	f := m.libTop()
	if f.cursor < 0 || f.cursor >= len(f.entries) || f.entries[f.cursor].Track == nil {
		return ""
	}
	return f.entries[f.cursor].Track.Path
}

// headerOf is the first line of the view holding the library header.
func headerOf(m Model) string {
	for _, line := range strings.Split(viewText(m), "\n") {
		if strings.Contains(line, m.libTop().level.Title()) {
			return line
		}
	}
	return ""
}

// A tag's stations open Most Popular, the directory's votes, and S cycles
// Least Popular, A–Z, Z–A and Most Popular again, from the rows already
// loaded: it asks the directory nothing, plays
// nothing, and each order shows from its first row, highlighted. Two
// stations of one name stay two. A station whose votes the directory did
// not give comes after every counted one, a real 0 included.
func TestSortStationsCyclesOnLoadedRows(t *testing.T) {
	m, asked := openSortTags(t, &sortTags{
		genres: []provider.GenreInfo{{ID: "jazz", Name: "jazz (5)", Stations: provider.Counted(5)}},
		stations: []provider.RankedTrack{
			voted("Bravo", "https://b1.example", 5),
			voted("alpha", "https://a.example", 50),
			voted("Charlie", "https://c.example", 0),
			voted("Bravo", "https://b2.example", 20),
			voted("Delta", "https://d.example", -1),
		},
	})
	m = libEnter(t, m, "jazz (5)")
	before := *asked
	const a, b1, b2, c, d = "https://a.example", "https://b1.example", "https://b2.example", "https://c.example", "https://d.example"
	if got, want := rowPaths(m), []string{a, b2, b1, c, d}; !slices.Equal(got, want) {
		t.Fatalf("opened = %q, want Most Popular %q", got, want)
	}
	if got := keyHint(m, "S"); got != "Sort" {
		t.Errorf("S in a tag's stations = %q, want Sort", got)
	}
	if h := headerOf(m); !strings.Contains(h, "jazz (5) · Most Popular") {
		t.Errorf("header %q does not name the order Most Popular", h)
	}
	selectPath(t, &m, b2)
	for _, step := range []struct {
		name string
		want []string
	}{
		{"Least Popular", []string{c, b1, b2, a, d}},
		{"A–Z", []string{a, b1, b2, c, d}},
		{"Z–A", []string{d, c, b2, b1, a}},
		{"Most Popular", []string{a, b2, b1, c, d}},
	} {
		m = libPress(t, m, "S")
		if got := rowPaths(m); !slices.Equal(got, step.want) {
			t.Fatalf("%s = %q, want %q", step.name, got, step.want)
		}
		if got := selectedPath(m); got != step.want[0] {
			t.Errorf("%s: highlighted %s, want the first row %s", step.name, got, step.want[0])
		}
		if h := headerOf(m); !strings.Contains(h, "jazz (5) · "+step.name) {
			t.Errorf("%s: header %q", step.name, h)
		}
	}
	if *asked != before {
		t.Errorf("S asked the directory %d more times", *asked-before)
	}
	if m.playlist.Len() != 0 || m.player.(*playbackFakeEngine).playing {
		t.Errorf("S changed playback: %d queued, playing %v", m.playlist.Len(), m.player.(*playbackFakeEngine).playing)
	}
}

// Countries open A–Z, each region's countries under its heading and the
// home country's regions first under theirs, and S cycles Z–A (headings
// kept, Latin names first), Most Stations and Fewest Stations. Ranked, the
// countries are one worldwide list without any heading; the home
// country's regions are no countries and are not listed. A–Z brings the
// headings and the home country's regions back. A
// category whose stations were not counted comes after the counted ones.
// Each order highlights its first row, the one Enter opens; Back comes
// back to it, in the order S left the list in, without asking again.
func TestSortCountriesRankWorldwide(t *testing.T) {
	m, asked := openSortCategories(t, "Countries", &sortTags{
		genres: []provider.GenreInfo{
			{ID: "de/Bavaria", Name: "Bavaria (50)", Group: "Germany", Stations: provider.Counted(50), Subdivision: true},
			{ID: "de/Berlin", Name: "Berlin (70)", Group: "Germany", Stations: provider.Counted(70), Subdivision: true},
			{ID: "de", Name: "Germany (900)", Group: "Europe", Stations: provider.Counted(900)},
			{ID: "us", Name: "USA (800)", Group: "Americas", Stations: provider.Counted(800)},
			{ID: "br", Name: "Brazil (300)", Group: "Americas", Stations: provider.Counted(300)},
			{ID: "at", Name: "Austria (100)", Group: "Europe", Stations: provider.Counted(100)},
			{ID: "xx", Name: "Atlantis", Group: "Europe"},
		},
		stations: []provider.RankedTrack{voted("Uno", "https://uno.example", 1), voted("Due", "https://due.example", 2)},
	})
	before := *asked
	type row struct{ title, section string }
	rows := func(m Model) []row {
		var out []row
		for _, e := range m.libTop().entries {
			out = append(out, row{e.Title, e.Section})
		}
		return out
	}
	az := []row{{"Bavaria (50)", "Germany"}, {"Berlin (70)", "Germany"},
		{"Atlantis", "Europe"}, {"Austria (100)", "Europe"}, {"Germany (900)", "Europe"},
		{"Brazil (300)", "Americas"}, {"USA (800)", "Americas"}}
	if got := rows(m); !slices.Equal(got, az) {
		t.Fatalf("opened = %v, want A–Z under the headings %v", got, az)
	}
	if h := headerOf(m); !strings.Contains(h, "Countries · A–Z") {
		t.Errorf("header %q does not name the order A–Z", h)
	}
	if got := keyHint(m, "S"); got != "Sort" {
		t.Errorf("S in Countries = %q, want Sort", got)
	}
	libSelect(t, &m, "Austria (100)")
	for _, step := range []struct {
		name     string
		want     []row
		headings bool
	}{
		{"Z–A", []row{{"Berlin (70)", "Germany"}, {"Bavaria (50)", "Germany"},
			{"Germany (900)", "Europe"}, {"Austria (100)", "Europe"}, {"Atlantis", "Europe"},
			{"USA (800)", "Americas"}, {"Brazil (300)", "Americas"}}, true},
		{"Most Stations", []row{{"Germany (900)", ""}, {"USA (800)", ""}, {"Brazil (300)", ""}, {"Austria (100)", ""}, {"Atlantis", ""}}, false},
		{"Fewest Stations", []row{{"Austria (100)", ""}, {"Brazil (300)", ""}, {"USA (800)", ""}, {"Germany (900)", ""}, {"Atlantis", ""}}, false},
	} {
		m = libPress(t, m, "S")
		if got := rows(m); !slices.Equal(got, step.want) {
			t.Fatalf("%s = %v, want %v", step.name, got, step.want)
		}
		if f := m.libTop(); f.cursor != 0 {
			t.Errorf("%s: highlighted %q, want the first row %q", step.name, f.entries[f.cursor].Title, f.entries[0].Title)
		}
		if h := headerOf(m); !strings.Contains(h, "Countries · "+step.name) {
			t.Errorf("%s: header %q", step.name, h)
		}
		if got := strings.Contains(viewText(m), "Europe"); got != step.headings {
			t.Errorf("%s: region headings shown %v, want %v", step.name, got, step.headings)
		}
	}
	if *asked != before {
		t.Errorf("S asked the directory %d more times", *asked-before)
	}
	m = libPress(t, m, "enter")
	if f := m.libTop(); f.level.Title() != "Austria (100)" {
		t.Fatalf("Enter opened %q, want Austria (100)", f.level.Title())
	}
	m = libPress(t, m, "esc")
	if f := m.libTop(); f.entries[f.cursor].Title != "Austria (100)" || !strings.Contains(headerOf(m), "Fewest Stations") {
		t.Errorf("back on %q with header %q, want Austria (100), Fewest Stations", f.entries[f.cursor].Title, headerOf(m))
	}
	m = libPress(t, m, "S")
	if got := rows(m); !slices.Equal(got, az) {
		t.Errorf("A–Z again = %v, want the headings back %v", got, az)
	}
	if !strings.Contains(viewText(m), "Europe") {
		t.Error("A–Z again shows no region heading")
	}
	if *asked != before+1 {
		t.Errorf("asked the directory %d more times, want once (Austria's stations)", *asked-before)
	}
}

// homeCountries is a Countries index with the home country's regions.
func homeCountries() *sortTags {
	return &sortTags{
		genres: []provider.GenreInfo{
			{ID: "de/Bavaria", Name: "Bavaria (50)", Group: "Germany", Stations: provider.Counted(50), Subdivision: true},
			{ID: "de/Berlin", Name: "Berlin (70)", Group: "Germany", Stations: provider.Counted(70), Subdivision: true},
			{ID: "de", Name: "Germany (900)", Group: "Europe", Stations: provider.Counted(900)},
			{ID: "us", Name: "USA (800)", Group: "Americas", Stations: provider.Counted(800)},
			{ID: "at", Name: "Austria (100)", Group: "Europe", Stations: provider.Counted(100)},
		},
		stations: []provider.RankedTrack{voted("Uno", "https://uno.example", 1)},
	}
}

// Ranked, Countries is one worldwide list: no heading at all and no row
// besides the countries, though the home country has regions. A–Z and Z–A
// list the regions again under their heading, where Enter opens one. Every
// order shows from its first row, highlighted.
func TestSortCountriesRankedHideHomeRegions(t *testing.T) {
	m, _ := openSortCategories(t, "Countries", homeCountries())
	countries := []string{"Germany (900)", "USA (800)", "Austria (100)"}
	headings := func(m Model) []string {
		var out []string
		for _, r := range m.libTop().rows {
			if r.section != "" {
				out = append(out, r.section)
			}
		}
		return out
	}
	highlighted := func(m Model) string {
		f := m.libTop()
		if f.cursor < 0 || f.cursor >= len(f.entries) {
			t.Fatalf("cursor %d outside %d rows", f.cursor, len(f.entries))
		}
		return f.entries[f.cursor].Title
	}
	libSelect(t, &m, "Berlin (70)")
	m = libPress(t, m, "S") // Z–A
	if got := highlighted(m); got != "Berlin (70)" {
		t.Fatalf("Z–A highlights %q, want its first row Berlin (70)", got)
	}
	for _, step := range []struct{ name, first string }{{"Most Stations", "Germany (900)"}, {"Fewest Stations", "Austria (100)"}} {
		m = libPress(t, m, "S")
		if h := headerOf(m); !strings.Contains(h, "Countries · "+step.name) {
			t.Fatalf("header %q, want %s", h, step.name)
		}
		got := libRowTitles(m)
		if !slices.Equal(slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(countries))) {
			t.Errorf("%s lists %q, want only the countries %q", step.name, got, countries)
		}
		if h := headings(m); len(h) != 0 {
			t.Errorf("%s shows the headings %q, want none", step.name, h)
		}
		wantInView(t, viewText(m), []string{"Germany (900)"}, []string{"Berlin", "Bavaria", "Europe", "Americas"})
		if got := highlighted(m); got != step.first {
			t.Errorf("%s highlights %q, want the first row %q", step.name, got, step.first)
		}
	}
	m = libPress(t, m, "S") // A–Z
	if h := headings(m); !slices.Equal(h, []string{"Germany", "Europe", "Americas"}) {
		t.Errorf("A–Z headings = %q, want the home country's and the regions'", h)
	}
	if got := highlighted(m); got != "Bavaria (50)" {
		t.Fatalf("A–Z highlights %q, want its first row Bavaria (50)", got)
	}
	libSelect(t, &m, "Berlin (70)")
	m = libPress(t, m, "enter")
	if f := m.libTop(); f.level.Title() != "Berlin (70)" {
		t.Fatalf("Enter opened %q, want Berlin (70)", f.level.Title())
	}
}

// trendRadio is a radio directory whose trending stations carry votes.
type trendRadio struct {
	orderRadio
	trending []provider.RankedTrack
	asked    *int
}

func (r trendRadio) TrendingStations() ([]provider.RankedTrack, error) {
	*r.asked++
	return slices.Clone(r.trending), nil
}
func (r trendRadio) SurpriseStation() ([]playlist.Track, error) { return nil, nil }

// Trending Stations opens in the directory's order, most trending first,
// and says so. S cycles A–Z, Z–A, Most and Least Popular, and then back to
// the directory's trending order, without asking again.
func TestSortTrendingOpensMostTrending(t *testing.T) {
	asked := new(int)
	m := newLibraryModel(library.Root(library.Sources{Radio: trendRadio{asked: asked, trending: []provider.RankedTrack{
		voted("Zulu", "https://z.example", 3),
		voted("Mike", "https://m.example", 90),
		voted("Alpha", "https://a.example", 10),
	}}}))
	m = resized(t, m, 120, 40)
	for _, title := range []string{"Radio", "Discover", "Trending Stations"} {
		m = libEnter(t, m, title)
	}
	const z, mk, a = "https://z.example", "https://m.example", "https://a.example"
	if got, want := rowPaths(m), []string{z, mk, a}; !slices.Equal(got, want) {
		t.Fatalf("opened = %q, want the trending rank %q", got, want)
	}
	if h := headerOf(m); !strings.Contains(h, "Trending Stations · Most Trending") {
		t.Errorf("header %q does not name the trending order", h)
	}
	before := *asked
	selectPath(t, &m, mk)
	for _, step := range []struct {
		name string
		want []string
	}{
		{"A–Z", []string{a, mk, z}},
		{"Z–A", []string{z, mk, a}},
		{"Most Popular", []string{mk, a, z}},
		{"Least Popular", []string{z, a, mk}},
		{"Most Trending", []string{z, mk, a}},
		{"A–Z", []string{a, mk, z}},
	} {
		m = libPress(t, m, "S")
		if got := rowPaths(m); !slices.Equal(got, step.want) {
			t.Fatalf("%s = %q, want %q", step.name, got, step.want)
		}
		if h := headerOf(m); !strings.Contains(h, "Trending Stations · "+step.name) {
			t.Errorf("%s: header %q", step.name, h)
		}
		if got := selectedPath(m); got != step.want[0] {
			t.Errorf("%s: highlighted %s, want the first row %s", step.name, got, step.want[0])
		}
	}
	if *asked != before {
		t.Errorf("S asked the directory %d more times", *asked-before)
	}
}

// S on a station list leaves what plays alone: the station Enter played
// keeps playing, the queue keeps its order. Lowercase s is still Stop. S
// works as the terminal sends it, Shift held.
func TestSortLeavesPlaybackAndLowercaseStops(t *testing.T) {
	m, _ := openSortTags(t, &sortTags{
		genres: []provider.GenreInfo{{ID: "jazz", Name: "jazz (3)", Stations: provider.Counted(3)}},
		stations: []provider.RankedTrack{
			voted("Bravo", "https://b.example", 5), voted("Alpha", "https://a.example", 1), voted("Charlie", "https://c.example", 9),
		},
	})
	m = libEnter(t, m, "jazz (3)")
	selectPath(t, &m, "https://b.example")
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
	if len(plays) != 1 || plays[0] != "https://b.example" {
		t.Fatalf("Enter played %q, want Bravo", plays)
	}
	shiftS := tea.KeyPressMsg{Code: 's', ShiftedCode: 'S', Mod: tea.ModShift}
	updated, cmd := m.Update(shiftS)
	m = libRun(t, updated.(Model), cmd)
	if got, want := rowPaths(m), []string{"https://a.example", "https://b.example", "https://c.example"}; !slices.Equal(got, want) {
		t.Fatalf("Shift+s = %q, want Least Popular %q", got, want)
	}
	if !slices.Equal(e.playCalls, plays) || !slices.Equal(queued(), queue) || e.stopCalls != stops || !e.playing {
		t.Errorf("S changed playback: plays %q, queue %q, %d stops, playing %v", e.playCalls, queued(), e.stopCalls, e.playing)
	}
	order := rowPaths(m)
	m = libPress(t, m, "s")
	if e.stopCalls != stops+1 || e.playing {
		t.Errorf("s: %d stops after %d, playing %v, want Stop", e.stopCalls, stops, e.playing)
	}
	if !slices.Equal(rowPaths(m), order) {
		t.Errorf("s reordered the list to %q", rowPaths(m))
	}
}

// S puts the list's highlight and view back at its top in each new order:
// a long list scrolled down, highlight near its end, shows its first rows,
// the first highlighted. Playback is untouched; lowercase s still Stops.
func TestSortResetsCursorAndViewToTop(t *testing.T) {
	var stations []provider.RankedTrack
	for i := range 60 {
		name := fmt.Sprintf("Station %02d", i)
		stations = append(stations, voted(name, fmt.Sprintf("https://%02d.example", i), i))
	}
	m, _ := openSortTags(t, &sortTags{
		genres:   []provider.GenreInfo{{ID: "jazz", Name: "jazz (60)", Stations: provider.Counted(60)}},
		stations: stations,
	})
	m = libEnter(t, m, "jazz (60)")
	m = libPress(t, m, "enter") // plays the first row
	e := m.player.(*playbackFakeEngine)
	plays, stops := slices.Clone(e.playCalls), e.stopCalls
	for range 50 {
		m = libPress(t, m, "down")
	}
	if f := m.libTop(); f.cursor != 50 || f.scroll == 0 {
		t.Fatalf("before S: cursor %d, scroll %d; want 50 and scrolled", f.cursor, f.scroll)
	}
	for _, order := range []string{"Least Popular", "A–Z", "Z–A", "Most Popular"} {
		m = shiftS(t, m)
		f := m.libTop()
		if f.cursor != 0 || f.scroll != 0 {
			t.Errorf("%s: cursor %d, scroll %d; want the top", order, f.cursor, f.scroll)
		}
		first := f.entries[0].Title
		if !strings.Contains(viewText(m), first) {
			t.Errorf("%s: view lacks the first row %q", order, first)
		}
		for range 30 {
			m = libPress(t, m, "down")
		}
	}
	if !slices.Equal(e.playCalls, plays) || e.stopCalls != stops || !e.playing {
		t.Errorf("S changed playback: plays %q, %d stops, playing %v", e.playCalls, e.stopCalls, e.playing)
	}
	m = libPress(t, m, "s")
	if e.stopCalls != stops+1 || e.playing {
		t.Errorf("s: %d stops after %d, playing %v, want Stop", e.stopCalls, stops, e.playing)
	}
}

// favRadio is sortRadio with one starred station, for Favorites.
type favRadio struct{ sortRadio }

func (favRadio) FavoriteTracks() []playlist.Track {
	return []playlist.Track{voted("Zed", "https://z.example", -1).Track}
}

// S sorts only the lists that opt in. In a menu, in the cliamp radio
// channels, while a list loads, after it failed, and in the queue, the key bar has no S and S
// changes nothing: it opens no provider either, as it never did in the
// library.
func TestSortOnlyWhereItApplies(t *testing.T) {
	tags := &sortTags{
		genres:   []provider.GenreInfo{{ID: "jazz", Name: "jazz (2)", Stations: provider.Counted(2)}},
		stations: []provider.RankedTrack{voted("B", "https://b.example", 1), voted("A", "https://a.example", 2)},
		asked:    new(int),
	}
	open := func(t *testing.T, titles ...string) Model {
		t.Helper()
		t.Setenv("DDSONIC_CONFIG_DIR", t.TempDir())
		m := newLibraryModel(library.Root(library.Sources{
			Radio: favRadio{sortRadio{tags: tags, asked: tags.asked}}, Channels: snapshotChannels(t),
			ChannelFavorites: func() []library.ChannelRef {
				return []library.ChannelRef{{ID: "lofi", Name: "Lofi"}, {ID: "amiga", Name: "Amiga"}}
			},
		}))
		m = resized(t, m, 120, 40)
		for _, title := range titles {
			m = libEnter(t, m, title)
		}
		return m
	}
	cases := map[string]func(t *testing.T) Model{
		"the Radio menu":            func(t *testing.T) Model { return open(t, "Radio") },
		"the cliamp radio channels": func(t *testing.T) Model { return open(t, "Radio", "Browse Stations", library.ChannelsTitle) },
		"a list loading": func(t *testing.T) Model {
			m := open(t, "Radio", "Browse Stations", "Genres & Tags")
			libSelect(t, &m, "jazz (2)")
			updated, _ := m.Update(libKey("enter")) // its load never lands
			return updated.(Model)
		},
		"a list that failed": func(t *testing.T) Model {
			m := open(t, "Radio", "Browse Stations", "Genres & Tags")
			libSelect(t, &m, "jazz (2)")
			updated, cmd := m.Update(libKey("enter"))
			m = updated.(Model)
			msg := cmd().(libraryLoadedMsg)
			msg.entries, msg.err = nil, errors.New("directory down")
			updated, _ = m.Update(msg)
			return updated.(Model)
		},
		"the queue": func(t *testing.T) Model {
			m := open(t, "Radio", "Browse Stations", "Genres & Tags")
			return libPress(t, m, "tab")
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			m := setup(t)
			if got := keyHint(m, "S"); got != "" {
				t.Errorf("key bar offers S as %q", got)
			}
			f := m.libTop()
			rows, cursor, screen := libRowTitles(m), f.cursor, m.activeScreen()
			if _, handled := m.handleLibraryKey(libKey("S")); !handled {
				t.Error("S passed to cliamp, which would switch provider")
			}
			m = libPress(t, m, "S")
			if !slices.Equal(libRowTitles(m), rows) || m.libTop().cursor != cursor || m.activeScreen() != screen {
				t.Errorf("S changed %q at %d on %v to %q at %d on %v", rows, cursor, screen, libRowTitles(m), m.libTop().cursor, m.activeScreen())
			}
		})
	}
}

// A list's order waits for its rows: S while the list loads does nothing,
// and the rows land in the opening order. A reload that lands later (a
// retry, a reread) keeps the order S chose, and the header says it, and
// keeps the highlighted row.
func TestSortAcrossLoads(t *testing.T) {
	m, asked := openSortTags(t, &sortTags{
		genres: []provider.GenreInfo{{ID: "jazz", Name: "jazz (3)", Stations: provider.Counted(3)}},
		stations: []provider.RankedTrack{
			voted("Bravo", "https://b.example", 5), voted("Alpha", "https://a.example", 1), voted("Charlie", "https://c.example", 9),
		},
	})
	libSelect(t, &m, "jazz (3)")
	updated, load := m.Update(libKey("enter"))
	m = libPress(t, updated.(Model), "S") // while it loads
	m = libRun(t, m, load)
	if got, want := rowPaths(m), []string{"https://c.example", "https://b.example", "https://a.example"}; !slices.Equal(got, want) {
		t.Fatalf("landed = %q, want Most Popular %q", got, want)
	}
	m = libPress(t, libPress(t, m, "S"), "S") // Least Popular, A–Z
	selectPath(t, &m, "https://b.example")
	before := *asked
	m = libRun(t, m, m.libraryRefresh())
	if *asked != before+1 {
		t.Fatalf("the reload asked %d times, want once", *asked-before)
	}
	if got, want := rowPaths(m), []string{"https://a.example", "https://b.example", "https://c.example"}; !slices.Equal(got, want) {
		t.Errorf("reloaded = %q, want A–Z kept %q", got, want)
	}
	if h := headerOf(m); !strings.Contains(h, "jazz (3) · A–Z") {
		t.Errorf("header after the reload = %q", h)
	}
	// The reload keeps the highlight where the user left it; only S, the
	// user's own re-sort, puts it back at the top.
	if got := selectedPath(m); got != "https://b.example" {
		t.Errorf("reload highlighted %s, want Bravo kept", got)
	}
	m = libPress(t, m, "S")
	if f := m.libTop(); f.cursor != 0 || f.scroll != 0 {
		t.Errorf("S after the reload: cursor %d, scroll %d; want the top", f.cursor, f.scroll)
	}
}

// A tag's stations say "Limited to 200 stations" above their rows only
// while the directory's limit cut them, as the load that brought the rows
// says: the directory's reply reached the limit, even when a station it
// sent could not play and 199 rows are left, or the rows are as many as
// the limit. A short list says nothing. Every order S picks keeps what the
// note says, without a request, and a reload decides it again.
func TestSortKeepsTheLimitNoteToCutLists(t *testing.T) {
	const note = "Limited to 200 stations"
	hasNote := func(m Model) bool { return strings.Contains(viewText(m), note) }
	for _, tc := range []struct {
		name string
		n    int
		cut  bool
		want bool
	}{
		{"cut reply, 199 playable", 199, true, true},
		{"at the limit", 200, false, true},
		{"short", 3, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tags := &sortTags{
				genres:   []provider.GenreInfo{{ID: "jazz", Name: "jazz (1134)", Stations: provider.Counted(1134)}},
				stations: votedStations(tc.n),
				cut:      tc.cut,
			}
			m, asked := openSortTags(t, tags)
			m = libEnter(t, m, "jazz (1134)")
			if len(rowPaths(m)) != tc.n || hasNote(m) != tc.want {
				t.Fatalf("opened with %d stations: note shown %v, want %v", len(rowPaths(m)), hasNote(m), tc.want)
			}
			before := *asked
			for _, order := range []string{"Least Popular", "A–Z", "Z–A", "Most Popular"} {
				m = shiftS(t, m)
				if h := headerOf(m); !strings.Contains(h, "jazz (1134) · "+order) {
					t.Fatalf("header after S = %q, want %s", h, order)
				}
				if hasNote(m) != tc.want {
					t.Errorf("%s: note shown %v, want %v", order, hasNote(m), tc.want)
				}
			}
			if *asked != before {
				t.Errorf("S asked the directory %d times", *asked-before)
			}
			// A reload that brings the other verdict says the other thing:
			// a short uncut reply after a cut one, a cut one after a short.
			tags.stations, tags.cut = votedStations(3), false
			if !tc.want {
				tags.stations, tags.cut = votedStations(199), true
			}
			m = libRun(t, m, m.libraryRefresh())
			if hasNote(m) == tc.want {
				t.Errorf("reloaded %d rows: note shown %v, want %v", len(rowPaths(m)), hasNote(m), !tc.want)
			}
		})
	}
}

// votedStations is n directory stations with votes.
func votedStations(n int) []provider.RankedTrack {
	var rows []provider.RankedTrack
	for i := range n {
		rows = append(rows, voted(fmt.Sprintf("Station %03d", i), fmt.Sprintf("https://%03d.example", i), i))
	}
	return rows
}

// Over a sorted list, an overlay that takes S first keeps it: the Spotify
// search's S (save album) runs before the library's keys, so the list
// stays as it is. With the overlay closed, S sorts again.
func TestSortYieldsToTheSpotifySearch(t *testing.T) {
	m, _ := openSortTags(t, &sortTags{
		genres:   []provider.GenreInfo{{ID: "jazz", Name: "jazz (2)", Stations: provider.Counted(2)}},
		stations: []provider.RankedTrack{voted("B", "https://b.example", 1), voted("A", "https://a.example", 2)},
	})
	m = libEnter(t, m, "jazz (2)")
	order := rowPaths(m)
	m.spotSearch.visible = true
	m = libPress(t, m, "S")
	if !slices.Equal(rowPaths(m), order) {
		t.Errorf("S under the Spotify search sorted the list to %q", rowPaths(m))
	}
	m.spotSearch.visible = false
	m = libPress(t, m, "S")
	if slices.Equal(rowPaths(m), order) {
		t.Errorf("S with the overlay closed left %q", order)
	}
}

// shiftS presses S as the terminal sends it, Shift held.
func shiftS(t *testing.T, m Model) Model {
	t.Helper()
	updated, cmd := m.Update(tea.KeyPressMsg{Code: 's', ShiftedCode: 'S', Mod: tea.ModShift})
	return libRun(t, updated.(Model), cmd)
}

// A station list whose rows carry no votes still opens Most Popular and
// cycles all four orders: Most and Least Popular have nothing to rank,
// guess nothing and list the stations A–Z. S asks the directory nothing.
func TestSortKeepsEveryOrderWithoutVotes(t *testing.T) {
	m, asked := openSortTags(t, &sortTags{
		genres: []provider.GenreInfo{{ID: "jazz", Name: "jazz (3)", Stations: provider.Counted(3)}},
		stations: []provider.RankedTrack{
			voted("Charlie", "https://c.example", -1), voted("Alpha", "https://a.example", -1), voted("Bravo", "https://b.example", -1),
		},
	})
	m = libEnter(t, m, "jazz (3)")
	before := *asked
	const a, b, c = "https://a.example", "https://b.example", "https://c.example"
	if got, want := rowPaths(m), []string{a, b, c}; !slices.Equal(got, want) {
		t.Fatalf("opened = %q, want Most Popular with no votes, A–Z, %q", got, want)
	}
	selectPath(t, &m, b)
	for _, step := range []struct {
		name string
		want []string
	}{
		{"Least Popular", []string{a, b, c}},
		{"A–Z", []string{a, b, c}},
		{"Z–A", []string{c, b, a}},
		{"Most Popular", []string{a, b, c}},
	} {
		m = shiftS(t, m)
		if got := rowPaths(m); !slices.Equal(got, step.want) {
			t.Fatalf("%s = %q, want %q", step.name, got, step.want)
		}
		if h := headerOf(m); !strings.Contains(h, "jazz (3) · "+step.name) {
			t.Errorf("%s: header %q", step.name, h)
		}
		if got := selectedPath(m); got != step.want[0] {
			t.Errorf("%s: highlighted %s, want the first row %s", step.name, got, step.want[0])
		}
	}
	for _, e := range m.libTop().entries {
		if e.Rank.Known {
			t.Errorf("%q got votes %d", e.Title, e.Rank.N)
		}
	}
	if *asked != before {
		t.Errorf("S asked the directory %d more times", *asked-before)
	}
}

// In Favorites S sorts every row, stations and favorite channels alike,
// A–Z and Z–A only: a channel is no fixed point (the owner's mixed
// Favorites kept cliamp's Amiga third in Z–A). Each row keeps its source:
// after S, Enter on the channel plays the channel's songs, i shows a
// station's details, and f unstars the station from the station favorites
// alone. With one row left, S is not offered.
func TestSortFavoritesMixesStationsAndChannels(t *testing.T) {
	m, fx := newFavModel(t)
	m = resized(t, m, 120, 40)
	abba := radio.CatalogStation{Name: "Abba Radio", URL: "https://abba.example/stream"}
	alpha := radio.CatalogStation{Name: "Alpha FM", URL: "https://alpha.example/stream"}
	for _, s := range []radio.CatalogStation{fx.uno, fx.dos, abba, alpha} {
		if _, err := fx.favs.Toggle(s); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []radio.ChannelFavorite{{ID: "lofi", Name: "Lofi channel"}, {ID: "amiga", Name: "Amiga"}} {
		if _, err := fx.chans.Toggle(c); err != nil {
			t.Fatal(err)
		}
	}
	m = libEnter(t, libEnter(t, m, "Radio"), "Favorites")
	const abbaT, alphaT, amiga, lofi, dos, uno = "Abba Radio", "Alpha FM", "Amiga", "Lofi channel", "Radio Dos", "Radio Uno"
	az := []string{abbaT, alphaT, amiga, lofi, dos, uno}
	za := []string{uno, dos, lofi, amiga, alphaT, abbaT}
	if got := libRowTitles(m); !slices.Equal(got, az) {
		t.Fatalf("Favorites = %q, want A–Z %q", got, az)
	}
	if got := keyHint(m, "S"); got != "Sort" {
		t.Errorf("S in Favorites = %q, want Sort", got)
	}
	if h := headerOf(m); !strings.Contains(h, "Favorites · A–Z") {
		t.Errorf("header %q does not name the order A–Z", h)
	}
	for _, step := range []struct {
		name string
		want []string
	}{
		{"Z–A", za},
		{"A–Z", az},
		{"Z–A", za},
	} {
		m = shiftS(t, m)
		if got := libRowTitles(m); !slices.Equal(got, step.want) {
			t.Fatalf("%s = %q, want %q", step.name, got, step.want)
		}
		if h := headerOf(m); !strings.Contains(h, "Favorites · "+step.name) {
			t.Errorf("%s: header %q", step.name, h)
		}
	}
	if m.playlist.Len() != 0 || m.player.(*playbackFakeEngine).playing {
		t.Errorf("S changed playback: %d queued", m.playlist.Len())
	}

	libSelect(t, &m, uno)
	m = libPress(t, m, "i")
	wantInView(t, viewText(m), []string{"Station Details", "Title: Radio Uno"}, nil)
	m = libPress(t, m, "esc")
	if got := libRowTitles(m); !slices.Equal(got, za) {
		t.Fatalf("back from details = %q, want Z–A kept %q", got, za)
	}

	libSelect(t, &m, dos)
	m = libPress(t, m, "f")
	if got, want := libRowTitles(m), []string{uno, lofi, amiga, alphaT, abbaT}; !slices.Equal(got, want) {
		t.Fatalf("Favorites after unstarring Dos = %q, want Z–A kept %q", got, want)
	}
	if len(fx.favs.Stations()) != 3 || len(fx.chans.Channels()) != 2 {
		t.Errorf("favorites = %+v, channels = %+v; want Dos unstarred alone", fx.favs.Stations(), fx.chans.Channels())
	}

	libSelect(t, &m, amiga)
	m = libPress(t, m, "enter")
	if cur, _ := m.playlist.Current(); cur.Path != "https://songs.example/amiga/1" {
		t.Errorf("Enter on Amiga after S plays %q, want the channel's songs", cur.Path)
	}
}

// With one favorite left, S is neither offered nor acted on.
func TestSortFavoritesNeedTwoRows(t *testing.T) {
	m, fx := newFavModel(t)
	m = resized(t, m, 120, 40)
	if _, err := fx.favs.Toggle(fx.uno); err != nil {
		t.Fatal(err)
	}
	m = libEnter(t, libEnter(t, m, "Radio"), "Favorites")
	if got := keyHint(m, "S"); got != "" {
		t.Errorf("S with one favorite = %q, want none", got)
	}
	rows := libRowTitles(m)
	m = shiftS(t, m)
	if !slices.Equal(libRowTitles(m), rows) {
		t.Errorf("S with one favorite reordered %q to %q", rows, libRowTitles(m))
	}
}

// rawTagRadio is a radio directory whose library browses tags through
// their own raw index (LibraryGenreBrowserFor), while its other views keep
// the consolidated one (GenreBrowserFor).
type rawTagRadio struct {
	orderRadio
	raw, consolidated *sortTags
}

func (r rawTagRadio) GenreBrowserFor(string) provider.GenreBrowser { return r.consolidated }
func (r rawTagRadio) LibraryGenreBrowserFor(string) provider.GenreBrowser {
	return mostStationsFirst{r.raw}
}

// mostStationsFirst is a tag browser whose categories open ranked.
type mostStationsFirst struct{ *sortTags }

func (mostStationsFirst) OpensMostStations() {}

// Genres & Tags lists the library's own raw tag index, every tag the
// directory gave as it gave it, a tag with no stations included, and opens
// Most Stations: S cycles Fewest Stations, A–Z, Z–A and Most Stations again.
// A count tie keeps the name order, scripts unpartitioned.
func TestSortGenresAndTagsOpenMostStations(t *testing.T) {
	asked := new(int)
	raw := &sortTags{asked: asked, genres: []provider.GenreInfo{
		{ID: "jazz", Name: "jazz (40)", Stations: provider.Counted(40)},
		{ID: "Jazz", Name: "Jazz (7)", Stations: provider.Counted(7)},
		{ID: "джаз", Name: "джаз (7)", Stations: provider.Counted(7)},
		{ID: "blues", Name: "blues (7)", Stations: provider.Counted(7)},
		{ID: "zero", Name: "zero (0)", Stations: provider.Counted(0)},
	}}
	consolidated := &sortTags{asked: asked, genres: []provider.GenreInfo{{ID: "jazz", Name: "jazz (47)", Stations: provider.Counted(47)}}}
	m := newLibraryModel(library.Root(library.Sources{Radio: rawTagRadio{raw: raw, consolidated: consolidated}}))
	m = resized(t, m, 120, 40)
	for _, title := range []string{"Radio", "Browse Stations", "Genres & Tags"} {
		m = libEnter(t, m, title)
	}
	if got, want := libRowTitles(m), []string{"jazz (40)", "blues (7)", "Jazz (7)", "джаз (7)", "zero (0)"}; !slices.Equal(got, want) {
		t.Fatalf("opened = %q, want the raw tags, Most Stations, %q", got, want)
	}
	if h := headerOf(m); !strings.Contains(h, "Genres & Tags · Most Stations") {
		t.Errorf("header %q does not name Most Stations", h)
	}
	for _, step := range []struct {
		name string
		want []string
	}{
		{"Fewest Stations", []string{"zero (0)", "blues (7)", "Jazz (7)", "джаз (7)", "jazz (40)"}},
		{"A–Z", []string{"blues (7)", "jazz (40)", "Jazz (7)", "zero (0)", "джаз (7)"}},
		{"Z–A", []string{"zero (0)", "Jazz (7)", "jazz (40)", "blues (7)", "джаз (7)"}},
		{"Most Stations", []string{"jazz (40)", "blues (7)", "Jazz (7)", "джаз (7)", "zero (0)"}},
	} {
		m = libPress(t, m, "S")
		if got := libRowTitles(m); !slices.Equal(got, step.want) {
			t.Fatalf("%s = %q, want %q", step.name, got, step.want)
		}
	}
}

// A load the list no longer waits for decides nothing about its note. A
// tag is entered, left with Back before its stations arrive, and entered
// again; the old load lands after the new one, with the other verdict (a
// cut reply of 199 playable stations against a short one). The UI drops
// its rows, and the note stays what the load it shows said.
func TestLimitNoteIgnoresASupersededLoad(t *testing.T) {
	const note = "Limited to 200 stations"
	type reply struct {
		n   int
		cut bool
	}
	for _, tc := range []struct {
		name     string
		shown    reply // the current load's
		old      reply // the superseded load's
		wantNote bool
	}{
		{"cut list, short old load", reply{199, true}, reply{3, false}, true},
		{"short list, cut old load", reply{3, false}, reply{199, true}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tags := &sortTags{genres: []provider.GenreInfo{{ID: "jazz", Name: "jazz (1134)", Stations: provider.Counted(1134)}}}
			m, _ := openSortTags(t, tags)
			libSelect(t, &m, "jazz (1134)")
			updated, oldLoad := m.Update(libKey("enter")) // its stations are still on the way
			m = libPress(t, updated.(Model), "esc")
			tags.stations, tags.cut = votedStations(tc.shown.n), tc.shown.cut
			m = libEnter(t, m, "jazz (1134)")
			if len(rowPaths(m)) != tc.shown.n {
				t.Fatalf("re-entered: %d rows, want %d", len(rowPaths(m)), tc.shown.n)
			}
			tags.stations, tags.cut = votedStations(tc.old.n), tc.old.cut
			m = libRun(t, m, oldLoad)
			if len(rowPaths(m)) != tc.shown.n {
				t.Fatalf("the old load replaced the rows: %d, want %d", len(rowPaths(m)), tc.shown.n)
			}
			if got := strings.Contains(viewText(m), note); got != tc.wantNote {
				t.Errorf("after the old load: note shown %v, want %v", got, tc.wantNote)
			}
		})
	}
}
