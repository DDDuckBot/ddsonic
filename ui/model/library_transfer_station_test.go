package model

// ddsonic: I and E in Radio → Favorites import stations from a file and
// export Favorites' stations to one (library_transfer_station.go). All
// files and addresses are synthetic.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/bjarneo/cliamp/external/radio"
)

// I in Favorites asks for a file, reads it and adds its new stations as
// the listener's own: Favorites lists them and radios.toml has them. The
// status says how many were added, already there or left out, and never
// the file's contents. A starred station keeps its place and name.
// I and E are offered in Favorites alone.
func TestImportStationsIntoFavorites(t *testing.T) {
	m, fx := newFavModel(t)
	if _, err := fx.favs.Toggle(fx.uno); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "list.m3u")
	if err := os.WriteFile(file, []byte("#EXTM3U\n#EXTINF:-1,Other name\n"+fx.uno.URL+"\n#EXTINF:-1,Imported One\nhttps://one.example/live\nhttps://one.example/live\nftp://secret.example/x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m = libEnter(t, m, "Chile")
	if keyHint(m, "I") != "" || keyHint(m, "E") != "" {
		t.Errorf("I/E in a directory list = %q/%q, want no hints", keyHint(m, "I"), keyHint(m, "E"))
	}
	m = libEnter(t, libPress(t, m, "esc"), "Radio")
	m = libEnter(t, m, "Favorites")
	if keyHint(m, "I") != "Import" || keyHint(m, "E") != "Export" {
		t.Fatalf("I/E in Favorites = %q/%q, want Import/Export", keyHint(m, "I"), keyHint(m, "E"))
	}

	m = libPress(t, m, "I")
	if v := m.libraryKeyView(); v.title != "Import Stations" {
		t.Fatalf("key view = %q, want the import prompt's", v.title)
	}
	m = libPress(t, typeText(t, m, file), "enter")
	if m.lib.adding != nil {
		t.Fatalf("after importing: prompt %+v, want it closed", m.lib.adding)
	}
	if got := libRowTitles(m); !slices.Equal(got, []string{"Imported One", "Radio Uno"}) {
		t.Errorf("Favorites = %v, want the imported station beside the starred one", got)
	}
	status := m.status.text
	if !strings.Contains(status, "Imported 1 station") || !strings.Contains(status, "2 duplicates skipped") || !strings.Contains(status, "1 entry not a stream") {
		t.Errorf("status = %q, want the counts", status)
	}
	if strings.Contains(status, "example") || strings.Contains(status, file) {
		t.Errorf("status = %q, quotes the file or its contents", status)
	}
	if got := radiosToml(t); !strings.Contains(got, "name = \"Imported One\"\nurl = \"https://one.example/live\"\n") || strings.Contains(got, fx.uno.URL) {
		t.Errorf("radios.toml = %q, want the new station alone", got)
	}

	// The same file again changes nothing, and says so.
	before := radiosToml(t)
	m = libPress(t, typeText(t, libPress(t, m, "I"), file), "enter")
	if radiosToml(t) != before || !strings.Contains(m.status.text, "No new stations") {
		t.Errorf("second import: status %q, radios.toml changed %v", m.status.text, radiosToml(t) != before)
	}
}

// A file that cannot be imported keeps the prompt with the reason, which
// names neither the file nor its contents, and saves nothing; Esc leaves.
func TestImportStationsRefusalKeepsPrompt(t *testing.T) {
	m, _ := newFavModel(t)
	m = libEnter(t, libEnter(t, m, "Radio"), "Favorites")
	dir := t.TempDir()
	for _, path := range []string{filepath.Join(dir, "missing.pls"), filepath.Join(dir, "notes.txt"), "relative.m3u"} {
		m = libPress(t, typeText(t, libPress(t, m, "I"), path), "enter")
		if m.lib.adding == nil || m.lib.adding.err == "" {
			t.Fatalf("%s: prompt %+v, want it open with an error", path, m.lib.adding)
		}
		if body := ansi.Strip(m.renderLibraryBody()); strings.Contains(m.lib.adding.err, dir) || strings.Contains(m.lib.adding.err, "relative") || !strings.Contains(body, m.lib.adding.err) {
			t.Errorf("%s: error %q, want it shown without the path", path, m.lib.adding.err)
		}
		m = libPress(t, m, "esc")
	}
	if m.lib.adding != nil || radiosToml(t) != "" {
		t.Errorf("after refusals: prompt %+v, radios.toml %q", m.lib.adding, radiosToml(t))
	}
}

// E in Favorites asks for a new file and writes every station Favorites
// lists, starred and the listener's own, without credentials; a favorite
// channel is no stream, so it is left out, and the status says so. An
// existing file is refused and kept.
func TestExportFavorites(t *testing.T) {
	m, fx := newFavModel(t)
	if _, err := fx.favs.Toggle(fx.uno); err != nil {
		t.Fatal(err)
	}
	if _, err := fx.chans.Toggle(radio.ChannelFavorite{ID: "lofi", Name: "Lofi channel"}); err != nil {
		t.Fatal(err)
	}
	m = libEnter(t, libEnter(t, m, "Radio"), "Favorites")
	m = libPress(t, typeText(t, libPress(t, m, "a"), "https://listener:pw@mine.example/live?token=abc&fmt=aac"), "enter")
	m = libPress(t, typeText(t, m, "Mine"), "enter")

	out := filepath.Join(t.TempDir(), "favorites.m3u")
	m = libPress(t, libPress(t, m, "E"), "ctrl+u") // the prompt may offer a name
	m = libPress(t, typeText(t, m, out), "enter")
	if m.lib.adding != nil {
		t.Fatalf("after exporting: prompt %+v (%s), want it closed", m.lib.adding, m.lib.adding.err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	want := "#EXTM3U\n#EXTINF:-1,Mine\nhttps://mine.example/live?fmt=aac\n#EXTINF:-1,Radio Uno\n" + fx.uno.URL + "\n"
	if string(data) != want {
		t.Errorf("export =\n%s\nwant\n%s", data, want)
	}
	status := m.status.text
	if !strings.Contains(status, "Exported 2 stations") || !strings.Contains(status, "1 channel not exported") || !strings.Contains(status, "1 address without its credentials") {
		t.Errorf("status = %q, want the counts", status)
	}
	if strings.Contains(status, "example") || strings.Contains(status, out) {
		t.Errorf("status = %q, quotes the file or an address", status)
	}

	m = libPress(t, typeText(t, libPress(t, libPress(t, m, "E"), "ctrl+u"), out), "enter")
	if m.lib.adding == nil || !strings.Contains(m.lib.adding.err, "already exists") {
		t.Errorf("export over a file: prompt %+v, want it refused", m.lib.adding)
	}
	if again, _ := os.ReadFile(out); string(again) != want {
		t.Error("the existing export was changed")
	}
}
