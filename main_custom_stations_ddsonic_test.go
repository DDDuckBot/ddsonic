package main

// ddsonic: the listener's own stations (radios.toml) through the real
// chain: the provider reads the file, radio's catalog sync indexes it,
// and the library lists it in Radio → Favorites and finds it in search,
// where Enter plays its stream alone. One added from ddsonic follows the
// same way once the UI is told the catalog changed, and so does one edited
// or removed.

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/config"
	"github.com/bjarneo/cliamp/external/radio"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/ui/model"
)

func TestCustomStationsReachFavoritesAndSearch(t *testing.T) {
	home := t.TempDir()
	configDir := filepath.Join(home, "config")
	t.Setenv("HOME", home)
	t.Setenv("XDG_MUSIC_DIR", filepath.Join(home, "none"))
	t.Setenv("DDSONIC_CONFIG_DIR", configDir)
	if err := os.MkdirAll(configDir, 0o700); err != nil {
		t.Fatal(err)
	}
	toml := "[[station]]\nname = \"Zebra Synthetic FM\"\nurl = \"http://127.0.0.1:18731/zebra\"\n"
	if err := os.WriteFile(filepath.Join(configDir, "radios.toml"), []byte(toml), 0o644); err != nil {
		t.Fatal(err)
	}
	rp := radio.New(radio.Options{Favorites: radio.LoadFavorites(), Country: radio.CountryDeclined})
	rt := openCatalog(nil, rp, config.Config{})
	t.Cleanup(rt.close)
	if rt.engine == nil {
		t.Fatal("the catalog did not open")
	}
	if err := rt.engine.Sync(context.Background(), catalog.Radio); err != nil {
		t.Fatal(err)
	}
	// Told only of what follows the startup sync.
	sent := make(chan tea.Msg, 16)
	rt.send = func(m tea.Msg) { sent <- m }
	root := library.Root(library.Sources{Radio: rp, Catalog: rt.catalog()})

	open := func(l library.Level, title string) library.Level {
		t.Helper()
		rows, err := l.Load(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range rows {
			if e.Title == title && e.Open != nil {
				return e.Open
			}
		}
		t.Fatalf("%s has no %q", l.Title(), title)
		return nil
	}
	favorites := func() []string {
		t.Helper()
		rows, err := open(open(root, "Radio"), "Favorites").Load(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		var names []string
		for _, e := range rows {
			names = append(names, e.Title+" "+e.Track.Path)
		}
		return names
	}
	search := func(query string) library.Entry {
		t.Helper()
		sl := open(root, "Search").(library.SearchLevel).WithQuery(query)
		rows, err := sl.Load(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range rows {
			if e.Track != nil && e.Source == catalog.Radio {
				return e
			}
		}
		t.Fatalf("search %q found no station in %d rows", query, len(rows))
		return library.Entry{}
	}

	if got, want := favorites(), []string{"Zebra Synthetic FM http://127.0.0.1:18731/zebra"}; !slices.Equal(got, want) {
		t.Fatalf("Favorites = %v, want %v", got, want)
	}
	zebra := search("zebra")
	played, _, err := zebra.PlayFrom(context.Background())
	if err != nil || len(played) != 1 || played[0].Path != "http://127.0.0.1:18731/zebra" || !played[0].Realtime {
		t.Fatalf("Enter on the found station plays %+v, %v; want its stream alone", played, err)
	}

	if _, err := rp.AddStation("Added Synthetic Jazz", "http://127.0.0.1:18731/jazz"); err != nil {
		t.Fatal(err)
	}
	select {
	case m := <-sent:
		if msg, ok := m.(model.CatalogChangedMsg); !ok || msg.Provider != catalog.Radio {
			t.Fatalf("sent %+v, want radio's change", m)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the UI was not told the catalog changed")
	}
	want := []string{"Added Synthetic Jazz http://127.0.0.1:18731/jazz", "Zebra Synthetic FM http://127.0.0.1:18731/zebra"}
	if got := favorites(); !slices.Equal(got, want) {
		t.Errorf("Favorites after adding = %v, want %v", got, want)
	}
	if added := search("synthetic jazz"); added.Title != "Added Synthetic Jazz" {
		t.Errorf("search found %q, want the added station", added.Title)
	}

	// Edited and removed from ddsonic, the same way.
	changed := func() {
		t.Helper()
		select {
		case m := <-sent:
			if msg, ok := m.(model.CatalogChangedMsg); !ok || msg.Provider != catalog.Radio {
				t.Fatalf("sent %+v, want radio's change", m)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("the UI was not told the catalog changed")
		}
	}
	if _, err := rp.EditStation("http://127.0.0.1:18731/jazz", "Edited Synthetic Blues", "http://127.0.0.1:18731/blues"); err != nil {
		t.Fatal(err)
	}
	changed()
	want = []string{"Edited Synthetic Blues http://127.0.0.1:18731/blues", "Zebra Synthetic FM http://127.0.0.1:18731/zebra"}
	if got := favorites(); !slices.Equal(got, want) {
		t.Errorf("Favorites after editing = %v, want %v", got, want)
	}
	edited := search("synthetic blues")
	if played, _, err := edited.PlayFrom(context.Background()); err != nil || len(played) != 1 || played[0].Path != "http://127.0.0.1:18731/blues" {
		t.Errorf("Enter on the edited station plays %+v, %v; want its new stream", played, err)
	}

	if err := rp.RemoveStation("http://127.0.0.1:18731/zebra"); err != nil {
		t.Fatal(err)
	}
	changed()
	if got, want := favorites(), []string{"Edited Synthetic Blues http://127.0.0.1:18731/blues"}; !slices.Equal(got, want) {
		t.Errorf("Favorites after removing = %v, want %v", got, want)
	}
	sl := open(root, "Search").(library.SearchLevel).WithQuery("zebra")
	rows, err := sl.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range rows {
		if e.Track != nil && e.Source == catalog.Radio {
			t.Errorf("search still finds the removed station: %+v", e)
		}
	}
	data, err := os.ReadFile(filepath.Join(configDir, "radios.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if want := "[[station]]\nname = \"Edited Synthetic Blues\"\nurl = \"http://127.0.0.1:18731/blues\"\n"; string(data) != want {
		t.Errorf("radios.toml = %q, want %q", data, want)
	}
}
