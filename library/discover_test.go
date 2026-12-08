package library

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	radiodir "github.com/bjarneo/cliamp/external/radio"
	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/provider"
)

// The radio directory offers Discover.
var _ stationDiscovery = (*radiodir.Provider)(nil)

// discoverRadio is a radio provider whose directory can list its trending
// stations and draw one at random. It counts each directory request.
type discoverRadio struct {
	fakeRadio
	trending []playlist.Track
	draws    [][]playlist.Track
	err      error
	asked    []string
}

func (r *discoverRadio) TrendingStations() ([]provider.RankedTrack, error) {
	r.asked = append(r.asked, "trending")
	return unranked(slices.Clone(r.trending)), r.err
}

func (r *discoverRadio) SurpriseStation() ([]playlist.Track, error) {
	r.asked = append(r.asked, "surprise")
	if r.err != nil {
		return nil, r.err
	}
	draw := r.draws[0]
	r.draws = r.draws[1:]
	return draw, nil
}

// Discover follows the existing Radio rows. Building the menu and opening
// Discover ask the directory nothing; each list asks once each time it is
// opened.
func TestRadioDiscover(t *testing.T) {
	trending := []playlist.Track{st("Zulu FM", "https://z"), st("Alpha", "https://a"), st("Mike", "https://m")}
	prov := &discoverRadio{
		fakeRadio: fakeRadio{fakeProvider{name: "Radio"}},
		trending:  trending,
		draws:     [][]playlist.Track{{st("First Draw", "https://1")}, {st("Second Draw", "https://2")}},
	}
	r := radio(prov, nil, nil, nil)
	if got := titles(load(t, r)); !slices.Equal(got, []string{"Favorites", "Discover", "Browse Stations"}) {
		t.Fatalf("radio menu = %q", got)
	}
	discover := child(t, r, "Discover")
	if got := titles(load(t, discover)); !slices.Equal(got, []string{"Trending Stations", "Surprise Me"}) {
		t.Fatalf("discover = %q", got)
	}
	if len(prov.asked) != 0 {
		t.Fatalf("building the menus asked the directory %q", prov.asked)
	}

	// Trending keeps the directory's order, most trending first, and plays
	// as listed.
	rows := load(t, child(t, discover, "Trending Stations"))
	if got := trackRows(t, rows); !slices.Equal(got, stationNames(trending)) {
		t.Errorf("trending = %q, want the directory's order %q", got, stationNames(trending))
	}
	if queued, at := Tracks(rows, 1); !slices.Equal(stationNames(queued), stationNames(trending)) || at != 1 {
		t.Errorf("trending plays %q from %d, want the list as shown from 1", stationNames(queued), at)
	}
	if noteOf(child(t, discover, "Trending Stations"), true) != nil {
		t.Error("trending has a note")
	}

	// Surprise Me shows the drawn station as an ordinary station row; it
	// plays only from Enter. Opening it again draws again.
	surprise := child(t, discover, "Surprise Me")
	first := load(t, surprise)
	if got := trackRows(t, first); !slices.Equal(got, []string{"First Draw <https://1>"}) {
		t.Errorf("first draw = %q", got)
	}
	if first[0].Play != nil || first[0].PlayFrom != nil {
		t.Error("the drawn station plays other than as a station row")
	}
	if got := trackRows(t, load(t, surprise)); !slices.Equal(got, []string{"Second Draw <https://2>"}) {
		t.Errorf("second draw = %q", got)
	}
	if want := []string{"trending", "surprise", "surprise"}; !slices.Equal(prov.asked, want) {
		t.Errorf("directory asked %q, want %q", prov.asked, want)
	}
}

// A failed directory request fails the list it was for, as other directory
// lists do.
func TestRadioDiscoverErrors(t *testing.T) {
	boom := errors.New("radio-browser: HTTP 503")
	prov := &discoverRadio{fakeRadio: fakeRadio{fakeProvider{name: "Radio"}}, err: boom}
	discover := child(t, radio(prov, nil, nil, nil), "Discover")
	for _, title := range []string{"Trending Stations", "Surprise Me"} {
		if _, err := child(t, discover, title).Load(t.Context()); !errors.Is(err, boom) {
			t.Errorf("%s: err = %v, want %v", title, err, boom)
		}
	}
}

// A radio provider that cannot discover stations has no Discover row.
func TestRadioWithoutDiscover(t *testing.T) {
	if got := titles(load(t, radio(&fakeRadio{fakeProvider{name: "Radio"}}, nil, nil, nil))); slices.Contains(got, "Discover") {
		t.Errorf("radio menu = %q, want no Discover", got)
	}
}

// The radio directory offers Popular Stations.
var _ popularStations = (*radiodir.Provider)(nil)

// popularRadio is a discoverRadio whose directory can also list its
// most-voted stations, at most limit of them. It counts each request.
type popularRadio struct {
	discoverRadio
	popular []provider.RankedTrack
	cut     bool
}

func (r *popularRadio) PopularLimit() int { return 1000 }

func (r *popularRadio) PopularStationsContext(ctx context.Context) ([]provider.RankedTrack, bool, error) {
	r.asked = append(r.asked, "popular")
	return slices.Clone(r.popular), r.cut, ctx.Err()
}

// Popular Stations follows Trending in Discover. Opening Discover asks
// nothing; the list asks the directory once per opening, opens Most
// Popular by the directory's votes, and S sorts the loaded rows without
// asking again. It says "Limited to 1000 stations" only when the
// directory's reply reached the limit. Trending is unchanged.
func TestRadioDiscoverPopular(t *testing.T) {
	top, next, tieA, tieZ := st("Top", "https://top"), st("Next", "https://next"), st("Ann", "https://ann"), st("Zed", "https://zed")
	prov := &popularRadio{
		discoverRadio: discoverRadio{fakeRadio: fakeRadio{fakeProvider{name: "Radio"}}, trending: []playlist.Track{st("Trend", "https://t")}},
		popular: []provider.RankedTrack{
			{Track: top, Votes: provider.Counted(900)},
			{Track: tieZ, Votes: provider.Counted(500)},
			{Track: next, Votes: provider.Counted(700)},
			{Track: tieA, Votes: provider.Counted(500)},
		},
		cut: true,
	}
	discover := child(t, radio(prov, nil, nil, nil), "Discover")
	if got := titles(load(t, discover)); !slices.Equal(got, []string{"Trending Stations", "Popular Stations", "Surprise Me"}) {
		t.Fatalf("discover = %q", got)
	}
	if len(prov.asked) != 0 {
		t.Fatalf("opening Discover asked %q", prov.asked)
	}

	popular := child(t, discover, "Popular Stations")
	capped, ok := popular.(CappedLevel)
	if !ok {
		t.Fatal("Popular Stations cannot say the limit cut it")
	}
	entries, cut, err := capped.LoadCapped(context.Background())
	if err != nil || !cut {
		t.Fatalf("LoadCapped = cut %v, %v; want cut", cut, err)
	}
	if got, want := noteOf(popular, cut), []string{"Limited to 1000 stations"}; !slices.Equal(got, want) {
		t.Errorf("note = %q, want %q", got, want)
	}
	if noteOf(popular, false) != nil {
		t.Error("an uncut list has a note")
	}
	sl, ok := popular.(SortableLevel)
	if !ok {
		t.Fatal("Popular Stations does not sort")
	}
	if s := OpeningSort(sl); SortName(sl, s) != "Most Popular" {
		t.Errorf("opens %q, want Most Popular", SortName(sl, s))
	}
	_, rows := Arrange(sl, entries, OpeningSort(sl))
	want := stationNames([]playlist.Track{top, next, tieA, tieZ})
	if got := trackRows(t, rows); !slices.Equal(got, want) {
		t.Errorf("Most Popular = %q, want %q", got, want)
	}
	for s := NextSort(sl, OpeningSort(sl)); s != OpeningSort(sl); s = NextSort(sl, s) {
		Arrange(sl, entries, s)
	}
	if !slices.Equal(prov.asked, []string{"popular"}) {
		t.Errorf("asked %q, want one popular request for the opening and S", prov.asked)
	}

	// Trending stays as it was: its own order and no note.
	if noteOf(child(t, discover, "Trending Stations"), true) != nil {
		t.Error("trending has a note")
	}
}

// BenchmarkPopularSorts measures S on a full Popular Stations list: every
// order of the cycle, as the UI arranges the loaded rows.
func BenchmarkPopularSorts(b *testing.B) {
	for _, n := range []int{500, 1000} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			ranked := make([]provider.RankedTrack, n)
			for i := range ranked {
				ranked[i] = provider.RankedTrack{Track: st(fmt.Sprintf("Station %d · Ünïcode %d", n-i, i%7), fmt.Sprintf("https://s%d.example/", i)), Votes: provider.Counted(i % 97)}
			}
			prov := &popularRadio{discoverRadio: discoverRadio{fakeRadio: fakeRadio{fakeProvider{name: "Radio"}}}, popular: ranked}
			l := limitedStationsLevel("Popular Stations", prov, 1000, prov.PopularStationsContext).(SortableLevel)
			entries, _, err := l.(CappedLevel).LoadCapped(context.Background())
			if err != nil {
				b.Fatal(err)
			}
			for b.Loop() {
				for _, s := range l.Sorts() {
					Arrange(l, entries, s)
				}
			}
		})
	}
}
