package library

import (
	"maps"
	"slices"
	"testing"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/playlist"
)

// savedRadio is a radio provider holding the given starred stations.
type savedRadio struct {
	directoryRadio
	starred []playlist.Track
}

func (r *savedRadio) FavoriteTracks() []playlist.Track { return slices.Clone(r.starred) }

// The Favorites list says it lists the starred stations, so the UI rereads
// it when one is starred or unstarred; no other Radio level does.
func TestRadioFavoritesLevelIsMarked(t *testing.T) {
	prov := &savedRadio{directoryRadio: directoryRadio{fakeProvider{name: "Radio"}},
		starred: []playlist.Track{{Path: "https://b", Title: "Beta"}, {Path: "https://a", Title: "Alpha"}}}
	radio := child(t, Root(Sources{Radio: prov}), "Radio")
	favorites := child(t, radio, "Favorites")
	if _, ok := favorites.(StarredStationsLevel); !ok {
		t.Errorf("Favorites is %T, want a StarredStationsLevel", favorites)
	}
	if got := titles(load(t, favorites)); !slices.Equal(got, []string{"Alpha", "Beta"}) {
		t.Errorf("Favorites = %v, want the starred stations by name", got)
	}
	for _, l := range []Level{radio, child(t, radio, "Browse Stations")} {
		if _, ok := l.(StarredStationsLevel); ok {
			t.Errorf("%s is a StarredStationsLevel", l.Title())
		}
	}
}

// The catalog holds a station's name and stream alone. A searched station
// that is starred carries the station as the favorites hold it, so it can
// be unstarred from the results and from the queue it plays into; one that
// is not starred (radios.toml's) carries none, and is no directory station.
func TestSearchedStarredStationCarriesItsStation(t *testing.T) {
	cat, _, _ := newCatalogFixture()
	cat.found = catalog.SearchResults{catalog.SearchStation: {
		{Kind: catalog.SearchStation, Provider: catalog.Radio, Track: &catalog.Track{ID: 50, Ref: lref3(catalog.Radio, "https://wbgo"), Title: "WBGO", PlayableURI: "https://wbgo"}},
		{Kind: catalog.SearchStation, Provider: catalog.Radio, Track: &catalog.Track{ID: 51, Ref: lref3(catalog.Radio, "https://mine"), Title: "Mine", PlayableURI: "https://mine"}},
	}}
	meta := map[string]string{"radio.name": "WBGO Jazz 88.3", "radio.url": "https://wbgo", "radio.country": "United States"}
	prov := &savedRadio{directoryRadio: directoryRadio{fakeProvider{name: "Radio"}},
		starred: []playlist.Track{{Path: "https://other", Title: "Other"}, {Path: "https://wbgo", Title: "WBGO Jazz 88.3", ProviderMeta: meta}}}
	search := child(t, Root(Sources{Radio: prov, Catalog: cat}), "Search")

	rows := map[string]Entry{}
	for _, e := range searchFor(t, search, "o") {
		rows[e.Title] = e
	}
	wbgo, mine := rows["WBGO"], rows["Mine"]
	if wbgo.Track == nil || mine.Track == nil {
		t.Fatalf("rows = %v, want both stations", slices.Collect(maps.Keys(rows)))
	}
	if !maps.Equal(wbgo.Track.ProviderMeta, meta) || wbgo.Track.Path != "https://wbgo" || !wbgo.Track.Realtime {
		t.Errorf("starred station's track = %+v, want the favorite's station on the catalog's stream", *wbgo.Track)
	}
	played, _, err := wbgo.PlayFrom(t.Context())
	if err != nil || len(played) != 1 || !maps.Equal(played[0].ProviderMeta, meta) {
		t.Errorf("starred station plays %+v, %v; want the same station", played, err)
	}
	if len(mine.Track.ProviderMeta) != 0 {
		t.Errorf("unstarred station's track carries %v, want nothing", mine.Track.ProviderMeta)
	}
}

// customRadio is a radio provider with starred stations and the stations
// the listener added themselves (radios.toml).
type customRadio struct {
	savedRadio
	custom []playlist.Track
}

func (r *customRadio) CustomStationTracks() []playlist.Track { return slices.Clone(r.custom) }

// Favorites is the one list of the listener's stations: the starred ones
// and the ones they added themselves, together A–Z. An added station is
// marked as theirs and plays its own stream, live; a stream that is both
// starred and added is listed once, as the starred station, which f can
// unstar.
func TestRadioFavoritesListCustomStations(t *testing.T) {
	prov := &customRadio{
		savedRadio: savedRadio{directoryRadio: directoryRadio{fakeProvider{name: "Radio"}},
			starred: []playlist.Track{{Path: "https://wbgo", Title: "WBGO"}, {Path: "https://both", Title: "Both (starred)"}}},
		custom: []playlist.Track{
			{Path: "http://127.0.0.1/zebra", Title: "Zebra FM", Stream: true, Realtime: true},
			{Path: "https://both", Title: "Both (added)", Stream: true, Realtime: true},
			{Path: "https://alpha", Title: "Alpha Jazz", Stream: true, Realtime: true},
		},
	}
	favorites := child(t, child(t, Root(Sources{Radio: prov}), "Radio"), "Favorites")
	rows := load(t, favorites)
	if got, want := titles(rows), []string{"Alpha Jazz", "Both (starred)", "WBGO", "Zebra FM"}; !slices.Equal(got, want) {
		t.Fatalf("Favorites = %v, want %v", got, want)
	}
	zebra := rows[3]
	if zebra.Track == nil || zebra.Track.Path != "http://127.0.0.1/zebra" || !zebra.Track.Stream || !zebra.Track.Realtime {
		t.Errorf("added station's row = %+v, want its live stream", zebra)
	}
	if zebra.Detail != customStationMarker {
		t.Errorf("added station's detail = %q, want %q", zebra.Detail, customStationMarker)
	}
	if rows[1].Detail != "" {
		t.Errorf("starred station's detail = %q, want none", rows[1].Detail)
	}
	if rows[0].ID == rows[3].ID || rows[0].ID == "" {
		t.Errorf("added stations' IDs = %q, %q, want distinct", rows[0].ID, rows[3].ID)
	}
}

// keptRadio is a radio provider whose listener adds, edits and removes
// their own stations.
type keptRadio struct{ customRadio }

func (*keptRadio) AddStation(name, url string) (playlist.Track, error) { return playlist.Track{}, nil }
func (*keptRadio) EditStation(url, name, newURL string) (playlist.Track, error) {
	return playlist.Track{}, nil
}
func (*keptRadio) RemoveStation(url string) error { return nil }

// Favorites over a provider that edits and removes the listener's own
// stations offers that, and only on their rows: CustomStation names a
// custom station's stream, never a starred station's, even one whose
// stream is also in radios.toml.
func TestFavoritesEditTheListenersOwnStations(t *testing.T) {
	prov := &keptRadio{customRadio{
		savedRadio: savedRadio{directoryRadio: directoryRadio{fakeProvider{name: "Radio"}},
			starred: []playlist.Track{{Path: "https://both", Title: "Both (starred)"}}},
		custom: []playlist.Track{
			{Path: "http://127.0.0.1/zebra", Title: "Zebra FM", Stream: true, Realtime: true},
			{Path: "https://both", Title: "Both (added)", Stream: true, Realtime: true},
		},
	}}
	favorites := child(t, child(t, Root(Sources{Radio: prov}), "Radio"), "Favorites")
	if _, ok := favorites.(StationEditor); !ok {
		t.Fatalf("Favorites %T is no StationEditor", favorites)
	}
	if _, ok := favorites.(StationAdder); !ok {
		t.Fatalf("Favorites %T is no longer a StationAdder", favorites)
	}
	rows := load(t, favorites)
	if got, want := titles(rows), []string{"Both (starred)", "Zebra FM"}; !slices.Equal(got, want) {
		t.Fatalf("Favorites = %v, want %v", got, want)
	}
	if url, ok := CustomStation(rows[1]); !ok || url != "http://127.0.0.1/zebra" {
		t.Errorf("CustomStation(Zebra FM) = %q, %v; want its stream", url, ok)
	}
	if url, ok := CustomStation(rows[0]); ok {
		t.Errorf("CustomStation(starred) = %q, want none", url)
	}

	// A provider that only adds stations offers no editing.
	adds := &addingRadio{prov.customRadio}
	if _, ok := child(t, child(t, Root(Sources{Radio: adds}), "Radio"), "Favorites").(StationEditor); ok {
		t.Error("Favorites over a provider that only adds is a StationEditor")
	}
}

type addingRadio struct{ customRadio }

func (*addingRadio) AddStation(name, url string) (playlist.Track, error) {
	return playlist.Track{}, nil
}
