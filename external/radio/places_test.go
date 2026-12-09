package radio

import "testing"

// ddsonic (Omakase V §17): Home Country is only what the listener chose
// in Settings. Unset, or the "none" an earlier location question saved,
// the pane offers no location question and lists no country of theirs,
// whatever the system's timezone and locale say, and the provider can no
// longer work one out.
func TestPlaylistsNeverOffersLocation(t *testing.T) {
	for _, country := range []string{"", CountryDeclined} {
		t.Run(country, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			t.Setenv("TZ", "Europe/Oslo")
			t.Setenv("LANG", "nb_NO.UTF-8")
			p := New(Options{Country: country})

			lists, err := p.Playlists()
			if err != nil {
				t.Fatalf("Playlists: %v", err)
			}
			for _, list := range lists {
				if list.Name == "Use my location" || list.ID == "p:0" {
					t.Errorf("row %+v with no home country chosen", list)
				}
			}
			if p.HasHomeCountry() {
				t.Errorf("home country %+v, want none", p.HomeCountry())
			}
			if _, asks := any(p).(interface{ SetLocationConsent(bool) (string, error) }); asks {
				t.Error("the provider still asks for the listener's location")
			}
		})
	}
}

func TestPlaylistsListsPlacesBeforeStations(t *testing.T) {
	d := &directory{}
	d.serve(t)

	p := newPlaceProvider(t, "NO")
	if _, err := p.pins.Toggle(Place{Code: "DE", Name: "Germany"}); err != nil {
		t.Fatalf("pin Germany: %v", err)
	}

	lists, err := p.Playlists()
	if err != nil {
		t.Fatalf("Playlists: %v", err)
	}
	if len(lists) < 3 {
		t.Fatalf("lists = %+v, want two places and the built-in station", lists)
	}
	// The home country leads and says why it is there; pins follow, starred.
	if lists[0].ID != "p:0" || lists[0].Name != "Norway (home country)" {
		t.Errorf("first row = %+v, want the home country", lists[0])
	}
	if lists[1].ID != "p:1" || lists[1].Name != "★ Germany" {
		t.Errorf("second row = %+v, want the pinned country", lists[1])
	}
	if lists[2].ID != "l:0" || lists[2].Name != builtinName {
		t.Errorf("third row = %+v, want the built-in station", lists[2])
	}
}

func TestPlaylistsWithoutAHomeCountryOrPinsIsUnchanged(t *testing.T) {
	p := newPlaceProvider(t, "")
	lists, err := p.Playlists()
	if err != nil {
		t.Fatalf("Playlists: %v", err)
	}
	if len(lists) != 1 || lists[0].ID != "l:0" {
		t.Fatalf("lists = %+v, want only the built-in station", lists)
	}
}

func TestTracksExpandsAPlaceIntoItsStations(t *testing.T) {
	d := &directory{stations: []CatalogStation{
		{Name: "NRK P1", URL: "https://nrk.example/p1"},
		{Name: "NRK P3", URL: "https://nrk.example/p3"},
	}}
	d.serve(t)

	p := newPlaceProvider(t, "NO")
	tracks, err := p.Tracks("p:0")
	if err != nil {
		t.Fatalf("Tracks: %v", err)
	}
	if len(tracks) != 2 {
		t.Fatalf("tracks = %+v, want both of the country's stations", tracks)
	}
	if d.lastQuery.Get("countrycode") != "NO" {
		t.Errorf("query = %v, want it narrowed to NO", d.lastQuery)
	}

	if _, err := p.Tracks("p:9"); err == nil {
		t.Error("Tracks should reject an out-of-range place index")
	}
}

func TestSectionTitle(t *testing.T) {
	p := newPlaceProvider(t, "")
	for prefix, want := range map[string]string{
		"p":      "Countries",
		"browse": "Countries",
		"loc":    "Countries",
		"l":      "Stations",
		"f":      "Favorites",
		"c":      "Catalog",
		"s":      "Search Results",
		"":       "",
		"zzz":    "",
	} {
		if got := p.SectionTitle(prefix); got != want {
			t.Errorf("SectionTitle(%q) = %q, want %q", prefix, got, want)
		}
	}
}

func TestRefreshDropsCachedDirectoryData(t *testing.T) {
	d := &directory{countries: []Country{{Name: "Norway", Code: "NO", StationCount: 247}}}
	d.serve(t)

	p := newPlaceProvider(t, "")
	if _, err := p.Genres(); err != nil {
		t.Fatalf("Genres: %v", err)
	}
	if len(p.countries) != 1 {
		t.Fatalf("countries = %+v, want the index cached", p.countries)
	}
	p.AppendCatalog([]CatalogStation{{Name: "Stale", URL: "https://stale.example/stream"}})

	p.Refresh()
	if p.countries != nil || p.catalog != nil {
		t.Errorf("after Refresh: countries = %+v, catalog = %+v, want both dropped", p.countries, p.catalog)
	}
}

func TestIsFavoritableIDExcludesPlaces(t *testing.T) {
	p := newPlaceProvider(t, "")
	for id, want := range map[string]bool{
		"c:0": true, "f:https://radio.example/live": true, "s:0": true,
		"p:0": false, "l:0": false, "browse:countries": false,
	} {
		if got := p.IsFavoritableID(id); got != want {
			t.Errorf("IsFavoritableID(%q) = %v, want %v", id, got, want)
		}
	}
}
