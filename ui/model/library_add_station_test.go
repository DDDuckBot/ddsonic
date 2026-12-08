package model

// ddsonic: a in Radio → Favorites adds a station of the listener's own
// (library_add_station.go).

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// addKeyHint is the key bar's hint for a, or "" when the bar has none.
func addKeyHint(m Model) string {
	v := m.libraryKeyView()
	for _, r := range slices.Concat(v.own, v.pass) {
		if slices.Contains(r.keys, "a") {
			return r.label
		}
	}
	return ""
}

func radiosToml(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(os.Getenv("DDSONIC_CONFIG_DIR"), "radios.toml"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(data)
}

// a in Favorites asks for the stream's address, then its name, each as
// typed or pasted text (q and j are text there, not Quit and Move), and
// adds the station: it is in Favorites, marked as the listener's, and in
// radios.toml. a is offered in Favorites alone.
func TestAddStationFromFavorites(t *testing.T) {
	m, _ := newFavModel(t)
	m = libEnter(t, m, "Chile")
	if hint := addKeyHint(m); hint != "" {
		t.Errorf("a in a directory list = %q, want no hint", hint)
	}
	m = libPress(t, m, "esc")
	m = libEnter(t, m, "Radio")
	m = libEnter(t, m, "Favorites")
	if hint := addKeyHint(m); hint != "Add station" {
		t.Fatalf("a in Favorites = %q, want Add station", hint)
	}

	m = libPress(t, m, "a")
	if v := m.libraryKeyView(); v.title != "Add Station" {
		t.Fatalf("key view = %q, want the form's", v.title)
	}
	updated, cmd := m.Update(tea.PasteMsg{Content: "https://jazz.example/"})
	m = libRun(t, updated.(Model), cmd)
	m = typeText(t, m, "live?q=j")
	if body := ansi.Strip(m.renderLibraryBody()); !strings.Contains(body, "Stream address: https://jazz.example/live?q=j") {
		t.Fatalf("body = %q, want the address being typed", body)
	}
	m = libPress(t, m, "enter")
	m = typeText(t, m, "Jazz Live")
	if body := ansi.Strip(m.renderLibraryBody()); !strings.Contains(body, "Name: Jazz Live") {
		t.Fatalf("body = %q, want the name being typed", body)
	}
	m = libPress(t, m, "enter")

	if m.lib.adding != nil || m.quitting {
		t.Fatalf("after adding: form %+v, quitting %v", m.lib.adding, m.quitting)
	}
	if got := libRowTitles(m); !slices.Equal(got, []string{"Jazz Live"}) {
		t.Fatalf("Favorites = %v, want the added station", got)
	}
	if e := m.libTop().entries[0]; e.Track == nil || e.Track.Path != "https://jazz.example/live?q=j" || e.Detail != "custom station" {
		t.Errorf("added row = %+v, want the listener's station", e)
	}
	if got := radiosToml(t); !strings.Contains(got, "name = \"Jazz Live\"\nurl = \"https://jazz.example/live?q=j\"\n") {
		t.Errorf("radios.toml = %q, want the station", got)
	}
}

// An address that is not a direct http or https stream is refused at
// once, and the form stays on it to be corrected; a stream already among
// the listener's stations is refused when saved; Esc leaves the form
// with nothing saved.
func TestAddStationRefusesAndCancels(t *testing.T) {
	m, _ := newFavModel(t)
	m = libEnter(t, m, "Radio")
	m = libEnter(t, m, "Favorites")

	m = typeText(t, libPress(t, m, "a"), "jazz.example/live")
	m = libPress(t, m, "enter")
	if m.lib.adding == nil || m.lib.adding.step != addStepURL || m.lib.adding.err == "" {
		t.Fatalf("form after a bad address = %+v, want it on the address with an error", m.lib.adding)
	}
	if body := ansi.Strip(m.renderLibraryBody()); !strings.Contains(body, "http or https") {
		t.Errorf("body = %q, want the error shown", body)
	}
	m = libPress(t, m, "esc")
	if m.lib.adding != nil || radiosToml(t) != "" {
		t.Fatalf("after Esc: form %+v, radios.toml %q; want neither", m.lib.adding, radiosToml(t))
	}

	add := func(m Model, url, name string) Model {
		m = typeText(t, libPress(t, m, "a"), url)
		return libPress(t, typeText(t, libPress(t, m, "enter"), name), "enter")
	}
	m = add(m, "http://127.0.0.1/one", "One")
	before := radiosToml(t)
	m = add(m, "http://127.0.0.1/one", "One again")
	if m.lib.adding == nil || m.lib.adding.err == "" || radiosToml(t) != before {
		t.Fatalf("a stream added twice: form %+v, radios.toml %q", m.lib.adding, radiosToml(t))
	}
	m = libPress(t, m, "esc")
	if got := libRowTitles(m); !slices.Equal(got, []string{"One"}) {
		t.Errorf("Favorites = %v, want the one station", got)
	}
}
