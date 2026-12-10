package library

// ddsonic: Cover Duck §21 (#319). Every stable destination of the Library's
// navigation tree a listener can pin, nested ones included, each named by
// the stable IDs of the rows that lead to it; and the ones that cannot be,
// each for its stated reason (docs/ddsonic/navigation.md).

import (
	"context"
	"slices"
	"testing"

	"github.com/bjarneo/cliamp/catalog"
	radiodir "github.com/bjarneo/cliamp/external/radio"
	"github.com/bjarneo/cliamp/provider"
)

// richRadio is a radio whose directory discovers stations (Trending,
// Popular, Lossless, High Quality, Surprise Me) and browses Countries.
type richRadio struct {
	fidelityRadio
}

func (r *richRadio) PopularLimit() int { return 1000 }

func (r *richRadio) PopularStationsContext(ctx context.Context) ([]provider.RankedTrack, bool, error) {
	r.asked = append(r.asked, "popular")
	return nil, false, ctx.Err()
}

// countingDirectory is a fakeDirectory that counts Imported calls: the
// Music root must not ask it anything.
type countingDirectory struct {
	fakeDirectory
	asked int
}

func (d *countingDirectory) Imported(ctx context.Context) (bool, error) {
	d.asked++
	return d.fakeDirectory.Imported(ctx)
}

// pinnedRow is the root's only pin row for p, or fails.
func pinnedRow(t *testing.T, src Sources, p Pin) Entry {
	t.Helper()
	src.Pins = NewPins([]Pin{p})
	entries := load(t, Root(src))
	if len(entries) == 0 || entries[0].Section != PinnedSection {
		t.Fatalf("%s: root = %v, want its pin first", p.Key(), titles(entries))
	}
	if got, ok := PinOf(entries[0]); !ok || got != p {
		t.Fatalf("%s: PinOf = %v, %v", p.Key(), got, ok)
	}
	return entries[0]
}

func TestNestedDestinationsArePinnedByTheirRowsStableIDs(t *testing.T) {
	l := newLocalFavLib(t)
	dir := &countingDirectory{fakeDirectory: fakeDirectory{imported: true}}
	src := Sources{
		Spotify: &fakeSpotify{fakeProvider{name: "Spotify"}},
		Catalog: l.store, MusicDir: l.dir, LocalFavorites: l.favs,
		Radio:    &richRadio{fidelityRadio{discoverRadio: discoverRadio{fakeRadio: fakeRadio{fakeProvider{name: "Radio"}}}}},
		Channels: &fakeProvider{name: "cliamp radio"}, RadioDirectory: dir,
		Sounds: true, Settings: true,
	}
	for _, c := range []struct {
		key, title, detail string
	}{
		{"sounds/generated-noise", "Generated Noise", "Sounds"},
		{"spotify/playlists", "Playlists", "Spotify"},
		{"local/discover", "Discover", "Local"},
		{"local/discover/genres", "Genres", "Local / Discover"},
		{"local/discover/surprise-me", "Surprise Me", "Local / Discover"},
		{"local/favorites/tracks", "Tracks", "Local / Favorites"},
		{"local/favorites/albums", "Albums", "Local / Favorites"},
		{"radio/discover", "Discover", "Radio"},
		{"radio/discover/trending-stations", "Trending Stations", "Radio / Discover"},
		{"radio/discover/popular-stations", "Popular Stations", "Radio / Discover"},
		{"radio/discover/lossless", "Lossless", "Radio / Discover"},
		{"radio/discover/high-quality", "High Quality", "Radio / Discover"},
		{"radio/browse-stations", "Browse Stations", "Radio"},
		{"radio/browse-stations/browse:countries", "Countries", "Radio / Browse Stations"},
		{"radio/browse-stations/channels", ChannelsTitle, "Radio / Browse Stations"},
	} {
		p, ok := ParsePin(c.key)
		if !ok {
			t.Errorf("ParsePin(%q) refused", c.key)
			continue
		}
		row := pinnedRow(t, src, p)
		if row.Title != c.title || row.Detail != c.detail || row.Open == nil || row.Open.Title() != c.title {
			t.Errorf("%s: pin row %q · %q opens %v; want %q · %q", c.key, row.Title, row.Detail, row.Open, c.title, c.detail)
		}
	}
	// The root resolves nested pins from static rows: it asks the station
	// directory nothing, and Discover's and Browse Stations' providers
	// nothing either.
	if dir.asked != 0 {
		t.Errorf("the root asked the directory %d times", dir.asked)
	}
	if r := src.Radio.(*richRadio); len(r.asked) != 0 {
		t.Errorf("the root asked the radio %v", r.asked)
	}
}

// A pinned nested destination opens the very list its menu row does: the
// same kind of level, with its sorts.
func TestPinnedNestedDestinationOpensTheMenusOwnList(t *testing.T) {
	prov := &discoverRadio{fakeRadio: fakeRadio{fakeProvider{name: "Radio"}}}
	src := Sources{Radio: prov}
	row := pinnedRow(t, src, Pin{Source: catalog.Radio, Dest: "discover/trending-stations"})
	menu := child(t, child(t, child(t, Root(Sources{Radio: prov}), "Radio"), "Discover"), "Trending Stations")
	pinned, ok := row.Open.(SortableLevel)
	if !ok {
		t.Fatalf("the pin opens %T, not a sortable station list", row.Open)
	}
	if want := menu.(SortableLevel); SortName(pinned, OpeningSort(pinned)) != SortName(want, OpeningSort(want)) {
		t.Errorf("the pin opens %q, the menu %q", SortName(pinned, OpeningSort(pinned)), SortName(want, OpeningSort(want)))
	}
	if len(prov.asked) != 0 {
		t.Errorf("pinning asked %v before the list opened", prov.asked)
	}
}

// A nested pin whose row is not offered now (Local without favorites) is
// hidden and kept, like any pin.
func TestNestedPinNotOfferedIsHiddenAndKept(t *testing.T) {
	l := newLocalFavLib(t)
	saved := []Pin{{Source: catalog.Local, Dest: "favorites/tracks"}, {Source: catalog.Local, Dest: "discover/genres"}}
	pins := NewPins(saved)
	entries := load(t, Root(Sources{Catalog: l.store, MusicDir: l.dir, Settings: true, Pins: pins}))
	if got := titles(entries); !slices.Equal(got, []string{"Genres", "Local", "Search", "Settings"}) {
		t.Fatalf("root = %v", got)
	}
	if got := pins.List(); !slices.Equal(got, saved) {
		t.Errorf("pins = %v, want both kept", got)
	}
}

// The destinations that cannot be pinned, each for its reason
// (navigation.md, Pinned destinations).
func TestUnsupportedDestinationsAreRefused(t *testing.T) {
	for _, key := range []string{
		"search", "settings", "settings/appearance", // policy: Search and Settings
		"local/folders",                                                 // the file browser, not a Library list
		"radio/discover/surprise-me",                                    // a new random draw each time it opens
		"radio/browse-stations/all-stations",                            // offered only once the directory is imported
		"radio/discover/genres-moods",                                   // likewise
		"radio/discover/genres-moods/genres/jazz",                       // likewise, and deeper
		"radio/browse-stations/browse:countries/NO",                     // a directory category: data, not a menu row
		"radio/browse-stations/browse:tags/jazz",                        // likewise
		"local/discover/genres/rock",                                    // a catalog genre: data
		"local/discover/surprise-me/random-album",                       // a draw
		"spotify/playlists/mine", "local/albums/x", "radio/favorites/x", // items
		"radio/albums", "sounds/favorites", "spotify/discover", // rows the source has not
		"local/discover/", "local//genres",
	} {
		if p, ok := ParsePin(key); ok {
			t.Errorf("ParsePin(%q) = %v, want refused", key, p)
		}
	}
}

// Every row with an ID in the static menus the Music root reaches is a
// pinnable destination, and every pinnable destination is such a row: the
// table and the menus agree.
func TestPinnableTableMatchesTheMenus(t *testing.T) {
	l := newLocalFavLib(t)
	src := Sources{
		Spotify: &fakeSpotify{fakeProvider{name: "Spotify"}},
		Catalog: l.store, MusicDir: l.dir, LocalFavorites: l.favs,
		Radio:    &richRadio{fidelityRadio{discoverRadio: discoverRadio{fakeRadio: fakeRadio{fakeProvider{name: "Radio"}}}}},
		Channels: &fakeProvider{name: "cliamp radio"},
		Sounds:   true,
	}
	var found []string
	var walk func(source, prefix string, l Level)
	walk = func(source, prefix string, l Level) {
		rows, ok := staticRows(l)
		if !ok {
			return
		}
		for _, e := range rows {
			if e.ID == "" || e.Open == nil {
				continue
			}
			path := e.ID
			if prefix != "" {
				path = prefix + "/" + e.ID
			}
			if PinnableDest(source, path) {
				found = append(found, source+"/"+path)
				walk(source, path, e.Open)
			}
		}
	}
	for _, e := range load(t, Root(src)) {
		if e.Source != "" && e.Open != nil {
			walk(e.Source, "", e.Open)
		}
	}
	var want []string
	for source, dests := range pinDests {
		for _, d := range dests {
			want = append(want, source+"/"+d)
		}
	}
	slices.Sort(found)
	slices.Sort(want)
	// Local's Recently Played and Playlists need its provider, Radio's
	// Recently Played its history, and Genres & Tags the directory's tag
	// browser; this fixture has none of them.
	want = slices.DeleteFunc(want, func(k string) bool {
		return slices.Contains([]string{"local/recently-played", "local/playlists", "radio/recently-played", "radio/browse-stations/browse:tags"}, k)
	})
	if !slices.Equal(found, want) {
		t.Errorf("reachable pinnable rows = %v\nwant the table's = %v", found, want)
	}
}

// Browse Stations' Countries and Genres & Tags keep the radio directory's
// own browse entry IDs, which their pins are made of.
func TestRadioBrowseEntryIDsArePinIDs(t *testing.T) {
	var ids []string
	for _, be := range (&radiodir.Provider{}).BrowseEntries() {
		ids = append(ids, be.ID)
	}
	if !slices.Equal(ids, []string{DestCountries, DestTags}) {
		t.Errorf("radio browse entries = %v, want %v", ids, []string{DestCountries, DestTags})
	}
}
