package radio

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/provider"
)

func TestPlaceID(t *testing.T) {
	for _, tc := range []struct {
		place Place
		want  string
	}{
		{Place{Code: "NO", Name: "Norway"}, "NO"},
		{Place{Code: "NO", Name: "Oslo, Norway", State: "Oslo"}, "NO/Oslo"},
	} {
		if got := tc.place.ID(); got != tc.want {
			t.Errorf("Place%+v.ID() = %q, want %q", tc.place, got, tc.want)
		}
	}
}

func TestParsePlaceID(t *testing.T) {
	for _, tc := range []struct {
		id, code, state string
		ok              bool
	}{
		{id: "NO", code: "NO", ok: true},
		{id: "NO/Oslo", code: "NO", state: "Oslo", ok: true},
		{id: "no/oslo", code: "NO", state: "oslo", ok: true},
		{id: "NO/Møre og Romsdal", code: "NO", state: "Møre og Romsdal", ok: true},
		{id: "XX", ok: false},
		{id: "", ok: false},
		{id: "browse:countries", ok: false},
	} {
		code, state, ok := parsePlaceID(tc.id)
		if ok != tc.ok || code != tc.code || state != tc.state {
			t.Errorf("parsePlaceID(%q) = (%q, %q, %v), want (%q, %q, %v)",
				tc.id, code, state, ok, tc.code, tc.state, tc.ok)
		}
	}
}

func TestLoadPinsSkipsUnusableRows(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	writeFile(t, filepath.Join(dir, ".config", "ddsonic", pinsFile), `
[[country]]
code = "NO"
name = "Norway"

[[country]]
code = "XX"
name = "Unknown"

[[country]]
name = "No code at all"

[[country]]
code = "de"
`)

	pins := LoadPins()
	if len(pins.Places()) != 2 {
		t.Fatalf("pins = %+v, want 2 usable rows", pins.Places())
	}
	// A row with a code but no name falls back to the code, upper-cased.
	if got := pins.Places()[1]; got.Code != "DE" || got.Name != "DE" {
		t.Errorf("second pin = %+v, want code and name DE", got)
	}
}

// ddsonic (#302, owner 7676577809): an existing radio_countries.toml keeps
// its places, in the file's order with a region distinct from its country,
// and nothing that reads it writes it back.
func TestLegacyPinsFileIsReadInOrderAndNeverRewritten(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	path := filepath.Join(dir, ".config", "ddsonic", pinsFile)
	const legacy = `# pinned by an earlier version
[[country]]
code = "NO"
name = "Oslo, Norway"
state = "Oslo"

[[country]]
code="de"
name = "Germany"
[[country]]
code = "NO"
name = "Norway"
`
	writeFile(t, path, legacy)
	stamp := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(path, stamp, stamp); err != nil {
		t.Fatal(err)
	}

	pins := LoadPins()
	var ids []string
	for _, place := range pins.Places() {
		ids = append(ids, place.ID())
	}
	if want := []string{"NO/Oslo", "DE", "NO"}; !slices.Equal(ids, want) {
		t.Fatalf("pins = %v, want %v", ids, want)
	}
	if !pins.Contains("NO/Oslo") || !pins.Contains("NO") || pins.Contains("SE") {
		t.Fatalf("Contains disagrees with %v", ids)
	}

	p := New(Options{Country: "SE"})
	if _, err := p.Playlists(); err != nil {
		t.Fatal(err)
	}
	for _, genre := range p.DirectoryGenres(provider.DirectoryCountries, []provider.DirectoryFacet{{Value: "NO", Stations: 1}, {Value: "DE", Stations: 1}, {Value: "JP", Stations: 1}}) {
		if want := genre.ID != "JP"; genre.Favorite != want {
			t.Errorf("country %s favorite = %v, want %v", genre.ID, genre.Favorite, want)
		}
	}
	p.SetHomeCountry("NO")
	p.SetHomeCountry("")

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != legacy || !info.ModTime().Equal(stamp) {
		t.Fatalf("radio_countries.toml was rewritten: mtime %v, content %q", info.ModTime(), data)
	}
}

// The legacy writer is retired with its last caller: Radio no longer
// offers a genre favorite toggle, and Pins has no way to change the file.
func TestRadioOffersNoLegacyPinWriter(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	var p any = New(Options{})
	if _, ok := p.(interface {
		ToggleGenreFavorite(string) (bool, error)
	}); ok {
		t.Error("Radio still toggles legacy pins")
	}
	var pins any = LoadPins()
	if _, ok := pins.(interface{ Toggle(Place) (bool, error) }); ok {
		t.Error("Pins still writes radio_countries.toml")
	}
}
