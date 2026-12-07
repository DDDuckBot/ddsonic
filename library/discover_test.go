package library

import (
	"errors"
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
	if got := titles(load(t, r)); !slices.Equal(got, []string{"Browse Stations", "Favorites", "Discover"}) {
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
