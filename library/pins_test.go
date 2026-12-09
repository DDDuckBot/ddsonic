package library

import (
	"slices"
	"testing"

	"github.com/bjarneo/cliamp/catalog"
)

// sections is each entry's section, in order.
func sections(entries []Entry) []string {
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.Section
	}
	return out
}

func TestRootListsPinsFirstAndSettingsLast(t *testing.T) {
	pins := NewPins([]Pin{
		{Source: SoundsSource, Dest: DestAmbientSounds},
		{Source: catalog.Spotify, Dest: DestFavorites},
		{Source: catalog.Radio},
	})
	src := Sources{Spotify: &fakeSpotify{fakeProvider{name: "Spotify"}}, Radio: &fakeProvider{name: "Radio"}, Sounds: true, Settings: true, Pins: pins}
	entries := load(t, Root(src))

	want := []string{"Ambient Sounds", "Favorites", "Radio", "Spotify", "Radio", "Sounds", "Search", "Settings"}
	if got := titles(entries); !slices.Equal(got, want) {
		t.Fatalf("root = %v, want %v", got, want)
	}
	wantSections := []string{"Pinned", "Pinned", "Pinned", "Library", "Library", "Library", "Library", "Library"}
	if got := sections(entries); !slices.Equal(got, wantSections) {
		t.Fatalf("sections = %v, want %v", got, wantSections)
	}
	// A pin names its source beside it and keeps the source's identity.
	if e := entries[1]; e.Detail != "Spotify" || e.Source != catalog.Spotify || e.Open == nil || e.Open.Title() != "Favorites" {
		t.Errorf("Spotify Favorites pin = %+v", e)
	}
	if e := entries[0]; e.Detail != "Sounds" || e.Source != SoundsSource || e.Open == nil {
		t.Errorf("Ambient Sounds pin = %+v", e)
	}
	if e := entries[2]; e.Source != catalog.Radio || e.Open == nil || e.Open.Title() != "Radio" {
		t.Errorf("Radio pin = %+v", e)
	}
	for _, e := range entries[:3] {
		if p, ok := PinOf(e); !ok || e.ID == "" {
			t.Errorf("pin row %q: PinOf = %v, %v", e.Title, p, ok)
		}
	}
}

func TestRootWithoutPinsHasNoSection(t *testing.T) {
	src := Sources{Radio: &fakeProvider{name: "Radio"}, Settings: true, Pins: NewPins(nil)}
	entries := load(t, Root(src))
	if got := titles(entries); !slices.Equal(got, []string{"Radio", "Settings"}) {
		t.Fatalf("root = %v", got)
	}
	for _, e := range entries {
		if e.Section != "" {
			t.Errorf("%q has section %q, want none", e.Title, e.Section)
		}
	}
}

func TestRootHidesPinsOfDisabledSourcesAndKeepsThem(t *testing.T) {
	saved := []Pin{{Source: catalog.Spotify, Dest: DestAlbums}, {Source: catalog.Local}, {Source: SoundsSource, Dest: DestAmbientSounds}}
	pins := NewPins(saved)
	// Spotify and Local are off: only the Sounds pin can show.
	entries := load(t, Root(Sources{Sounds: true, Settings: true, Pins: pins}))
	if got := titles(entries); !slices.Equal(got, []string{"Ambient Sounds", "Sounds", "Settings"}) { // no catalog: nothing for Search
		t.Fatalf("root = %v", got)
	}
	if got := pins.List(); !slices.Equal(got, saved) {
		t.Errorf("pins = %v, want them all kept: %v", got, saved)
	}
}

func TestPinKeysRoundTrip(t *testing.T) {
	for _, p := range []Pin{{Source: catalog.Local, Dest: DestRecentlyPlayed}, {Source: catalog.Radio}} {
		got, ok := ParsePin(p.Key())
		if !ok || got != p {
			t.Errorf("ParsePin(%q) = %v, %v; want %v", p.Key(), got, ok, p)
		}
	}
	// Only the approved destinations: no items, paths or unknown names.
	for _, s := range []string{"", "local/", "/albums", "local/albums/rock", "local/playlists", "nowhere/albums", "radio/genre:rock"} {
		if p, ok := ParsePin(s); ok {
			t.Errorf("ParsePin(%q) = %v, want refused", s, p)
		}
	}
	// Saved lists keep the first five unique pins.
	list := NewPins([]Pin{{Source: "radio"}, {Source: "radio"}, {Source: "local"}, {Source: "sounds"}, {Source: "spotify"}, {Source: "local", Dest: DestAlbums}, {Source: "local", Dest: DestArtists}}).List()
	if len(list) != MaxPins || list[1] != (Pin{Source: "local"}) {
		t.Errorf("NewPins kept %v", list)
	}
}
