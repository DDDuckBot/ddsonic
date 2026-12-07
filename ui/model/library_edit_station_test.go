package model

// ddsonic: e and x in Radio → Favorites edit and remove a station of the
// listener's own (library_edit_station.go).

import (
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// favoritesWithOwnStations is Radio → Favorites with two stations the
// listener added through a, Uno starred, and Jazz Live playing.
func favoritesWithOwnStations(t *testing.T) Model {
	t.Helper()
	m, _ := newFavModel(t)
	m = libEnter(t, m, "Chile")
	libSelect(t, &m, "Radio Uno [Chile · MP3 128k]")
	m = libPress(t, libPress(t, m, "f"), "esc")
	m = libEnter(t, m, "Radio")
	m = libEnter(t, m, "Favorites")
	add := func(m Model, url, name string) Model {
		m = typeText(t, libPress(t, m, "a"), url)
		return libPress(t, typeText(t, libPress(t, m, "enter"), name), "enter")
	}
	m = add(m, "https://jazz.example/live", "Jazz Live")
	m = add(m, "https://blues.example/live", "Blues Live")
	if got, want := libRowTitles(m), []string{"Blues Live", "Jazz Live", "Radio Uno"}; !slices.Equal(got, want) {
		t.Fatalf("Favorites = %v, want %v", got, want)
	}
	m = libEnter(t, m, "Jazz Live")
	if p := m.player.(*playbackFakeEngine); !slices.Equal(p.playCalls, []string{"https://jazz.example/live"}) || p.stopCalls != 1 {
		t.Fatalf("plays = %v, stops %d; want Jazz Live's stream, after the one stop of starting it", p.playCalls, p.stopCalls)
	}
	return m
}

// playingUntouched fails unless Jazz Live still plays as it started:
// nothing stopped or played since the stop and play that started it.
func playingUntouched(t *testing.T, m Model) {
	t.Helper()
	p := m.player.(*playbackFakeEngine)
	cur, _ := m.playlist.Current()
	if !p.playing || p.stopCalls != 1 || len(p.playCalls) != 1 || cur.Path != "https://jazz.example/live" || cur.Title != "Jazz Live" {
		t.Errorf("playback: playing %v, stops %d, plays %v, current %+v; want Jazz Live untouched", p.playing, p.stopCalls, p.playCalls, cur)
	}
}

// e on a station of the listener's own opens the add form filled with
// its address and name; Enter, Enter saves the change, in Favorites and
// radios.toml, while what plays plays on. e and x are offered on the
// listener's stations alone, not on a starred one.
func TestEditOwnStationFromFavorites(t *testing.T) {
	m := favoritesWithOwnStations(t)
	libSelect(t, &m, "Radio Uno")
	if e, x := keyHint(m, "e"), keyHint(m, "x"); e != "" || x != "" {
		t.Errorf("on a starred station: e %q, x %q; want neither", e, x)
	}
	libSelect(t, &m, "Jazz Live")
	if e, x := keyHint(m, "e"), keyHint(m, "x"); e != "Edit" || x != "Remove" {
		t.Fatalf("on the listener's station: e %q, x %q; want Edit, Remove", e, x)
	}

	m = libPress(t, m, "e")
	if v := m.libraryKeyView(); v.title != "Edit Station" {
		t.Fatalf("key view = %q, want the edit form's", v.title)
	}
	if body := ansi.Strip(m.renderLibraryBody()); !strings.Contains(body, "Stream address: https://jazz.example/live_") {
		t.Fatalf("body = %q, want the address to edit", body)
	}
	m = typeText(t, m, "?hq")
	m = libPress(t, m, "enter")
	if body := ansi.Strip(m.renderLibraryBody()); !strings.Contains(body, "Name: Jazz Live_") {
		t.Fatalf("body = %q, want the name to edit", body)
	}
	m = typeText(t, m, " HQ")
	m = libPress(t, m, "enter")

	if m.lib.adding != nil {
		t.Fatalf("form still open: %+v", m.lib.adding)
	}
	if got, want := libRowTitles(m), []string{"Blues Live", "Jazz Live HQ", "Radio Uno"}; !slices.Equal(got, want) {
		t.Errorf("Favorites = %v, want %v", got, want)
	}
	toml := radiosToml(t)
	if !strings.Contains(toml, "name = \"Jazz Live HQ\"\nurl = \"https://jazz.example/live?hq\"\n") || strings.Contains(toml, "\"https://jazz.example/live\"") {
		t.Errorf("radios.toml = %q, want the edited station", toml)
	}
	playingUntouched(t, m)

	// An address another of the listener's stations has is refused, and the
	// form stays on the address.
	libSelect(t, &m, "Jazz Live HQ")
	m = libPress(t, m, "e")
	m = libPress(t, m, "ctrl+u")
	m = typeText(t, m, "https://blues.example/live")
	m = libPress(t, libPress(t, m, "enter"), "enter")
	if m.lib.adding == nil || m.lib.adding.step != addStepURL || m.lib.adding.err == "" {
		t.Fatalf("form after a taken address = %+v, want it on the address with an error", m.lib.adding)
	}
	before := radiosToml(t)
	m = libPress(t, m, "esc")
	if m.lib.adding != nil || radiosToml(t) != before {
		t.Errorf("after Esc: form %+v, radios.toml changed %v", m.lib.adding, radiosToml(t) != before)
	}
}

// x on a station of the listener's own asks before removing it, as the
// playlist manager does: y removes it from Favorites and radios.toml,
// while it plays on; any other key keeps it.
func TestRemoveOwnStationFromFavorites(t *testing.T) {
	m := favoritesWithOwnStations(t)
	libSelect(t, &m, "Jazz Live")
	before := radiosToml(t)

	m = libPress(t, m, "x")
	if body := ansi.Strip(m.renderLibraryBody()); !strings.Contains(body, `Remove "Jazz Live"? [y/n]`) {
		t.Fatalf("body = %q, want the question", body)
	}
	if v := m.libraryKeyView(); v.title != "Remove Station" || keyHint(m, "y") != "Remove" {
		t.Fatalf("key view = %q, y %q; want the question's", v.title, keyHint(m, "y"))
	}
	m = libPress(t, m, "q") // not Quit: any key but y keeps the station
	if m.quitting || m.lib.removing != nil || radiosToml(t) != before {
		t.Fatalf("after q: quitting %v, question %+v, radios.toml changed %v", m.quitting, m.lib.removing, radiosToml(t) != before)
	}

	m = libPress(t, libPress(t, m, "x"), "y")
	if m.lib.removing != nil {
		t.Fatalf("question still open: %+v", m.lib.removing)
	}
	if got, want := libRowTitles(m), []string{"Blues Live", "Radio Uno"}; !slices.Equal(got, want) {
		t.Errorf("Favorites = %v, want %v", got, want)
	}
	if toml := radiosToml(t); strings.Contains(toml, "jazz") || !strings.Contains(toml, "name = \"Blues Live\"\nurl = \"https://blues.example/live\"\n") {
		t.Errorf("radios.toml = %q, want Blues Live alone", toml)
	}
	playingUntouched(t, m)
}

// A station both starred and the listener's own is listed once, as the
// starred station: removing it from radios.toml by hand leaves the starred
// row, and x is not offered on it.
func TestStarredStationAlsoOwnHasNoRemove(t *testing.T) {
	m, _ := newFavModel(t)
	m = libEnter(t, m, "Chile")
	libSelect(t, &m, "Radio Uno [Chile · MP3 128k]")
	m = libPress(t, libPress(t, m, "f"), "esc")
	m = libEnter(t, m, "Radio")
	m = libEnter(t, m, "Favorites")
	m = typeText(t, libPress(t, m, "a"), "https://uno.example/stream")
	m = libPress(t, typeText(t, libPress(t, m, "enter"), "Uno mine"), "enter")
	if got := libRowTitles(m); !slices.Equal(got, []string{"Radio Uno"}) {
		t.Fatalf("Favorites = %v, want the starred station once", got)
	}
	libSelect(t, &m, "Radio Uno")
	if x := keyHint(m, "x"); x != "" {
		t.Errorf("x on the starred station = %q, want none", x)
	}
	m = libPress(t, m, "x")
	if m.lib.removing != nil || !strings.Contains(radiosToml(t), "Uno mine") {
		t.Errorf("x on the starred station: question %+v, radios.toml %q", m.lib.removing, radiosToml(t))
	}
}
