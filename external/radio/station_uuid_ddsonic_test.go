package radio

// ddsonic: a directory station carries Radio Browser's stationuuid, and a
// favorite keeps it across restarts. Favorites stay keyed by station URL:
// IDs, membership, and files written without the UUID are unchanged.

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

const uuidStationJSON = `[{"stationuuid":"96062a7b-0601-11e8-ae97-52543be04c81",` +
	`"name":"Jazz FM","url_resolved":"https://jazz.example/stream","country":"UK","codec":"MP3","bitrate":128}]`

func TestCatalogStationCarriesStationUUID(t *testing.T) {
	installMirrorFixture(t, map[string]http.HandlerFunc{preferredHost: jsonBody(uuidStationJSON)})
	stations, err := Stations(StationQuery{Name: "jazz"})
	if err != nil || len(stations) != 1 {
		t.Fatalf("Stations = %+v, %v", stations, err)
	}
	if got := stations[0].StationUUID; got != "96062a7b-0601-11e8-ae97-52543be04c81" {
		t.Fatalf("StationUUID = %q", got)
	}
}

func TestFavoriteFromCatalogKeepsStationUUIDAcrossRestart(t *testing.T) {
	installMirrorFixture(t, map[string]http.HandlerFunc{preferredHost: jsonBody(uuidStationJSON)})
	t.Setenv("DDSONIC_CONFIG_DIR", t.TempDir())

	p := New(Options{})
	if _, err := p.LoadCatalogPage(0, 10); err != nil {
		t.Fatalf("LoadCatalogPage: %v", err)
	}
	if added, _, err := p.ToggleFavorite("c:0"); err != nil || !added {
		t.Fatalf("ToggleFavorite = %v, %v", added, err)
	}

	restarted := New(Options{})
	favs := restarted.favorites.Stations()
	if len(favs) != 1 || favs[0].StationUUID != "96062a7b-0601-11e8-ae97-52543be04c81" {
		t.Fatalf("favorites after restart = %+v", favs)
	}
	// The externally observed ID is still the station URL.
	if _, err := restarted.Tracks("f:https://jazz.example/stream"); err != nil {
		t.Fatalf("Tracks(f:<url>): %v", err)
	}
	ids := map[string]bool{}
	lists, _ := restarted.Playlists()
	for _, l := range lists {
		ids[l.ID] = true
	}
	if !ids["f:https://jazz.example/stream"] {
		t.Fatalf("favorite IDs = %v, want f:<station URL>", ids)
	}
	// Removing goes by URL too, whatever the UUID.
	if added, _, err := restarted.ToggleFavorite("f:https://jazz.example/stream"); err != nil || added {
		t.Fatalf("remove = %v, %v", added, err)
	}
}

// legacyFavorites is a file as ddsonic 1.2.0 writes it.
const legacyFavorites = `[[station]]
name = "Old Radio"
url = "https://old.example/stream"
country = "Norway"
bitrate = 192
codec = "AAC"

[[station]]
name = "Plain"
url = "https://plain.example/"
`

func TestLegacyFavoritesReadAndRewriteUnchanged(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DDSONIC_CONFIG_DIR", dir)
	path := filepath.Join(dir, favoritesFile)
	writeFile(t, path, legacyFavorites)

	f := LoadFavorites()
	got := f.Stations()
	if len(got) != 2 || got[0].StationUUID != "" || got[0].Bitrate != 192 || got[1].Name != "Plain" {
		t.Fatalf("legacy stations = %+v", got)
	}
	// Adding and removing a station without a UUID rewrites the file to
	// exactly what 1.2.0 wrote.
	extra := CatalogStation{Name: "Extra", URL: "https://extra.example/"}
	for range 2 {
		if _, err := f.Toggle(extra); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != legacyFavorites {
		t.Fatalf("rewritten file:\n%s\nwant:\n%s", data, legacyFavorites)
	}
}

func TestFavoriteStationUUIDIsSavedBesideLegacyEntries(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DDSONIC_CONFIG_DIR", dir)
	path := filepath.Join(dir, favoritesFile)
	writeFile(t, path, legacyFavorites)

	f := LoadFavorites()
	if _, err := f.Toggle(CatalogStation{Name: "New", URL: "https://new.example/", StationUUID: "abc-123"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := legacyFavorites + "\n[[station]]\nname = \"New\"\nurl = \"https://new.example/\"\nstationuuid = \"abc-123\"\n"
	if string(data) != want {
		t.Fatalf("file:\n%s\nwant:\n%s", data, want)
	}
	reloaded := LoadFavorites().Stations()
	if len(reloaded) != 3 || reloaded[2].StationUUID != "abc-123" || reloaded[0].StationUUID != "" {
		t.Fatalf("reloaded = %+v", reloaded)
	}
}
