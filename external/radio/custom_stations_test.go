// ddsonic: tests for the listener's own stations (custom_stations.go).

package radio

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/playlist"
)

func customTitles(tracks []playlist.Track) []string {
	out := make([]string, len(tracks))
	for i, t := range tracks {
		out[i] = t.Title + " " + t.Path
	}
	return out
}

// The listener's own stations are radios.toml's, in file order, as live
// streams; the built-in cliamp radio listing is not one of them.
func TestCustomStationTracksAreRadiosToml(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLIAMP_CONFIG_DIR", dir)
	writeFile(t, filepath.Join(dir, "radios.toml"), "# mine\n[[station]]\nname = \"Zebra FM\"\nurl = \"http://127.0.0.1/zebra\"\n\n[[station]]\nname = \"No URL\"\n")
	p := New(Options{Favorites: &Favorites{byURL: map[string]struct{}{}}})
	got := p.CustomStationTracks()
	if want := []string{"Zebra FM http://127.0.0.1/zebra"}; !slices.Equal(customTitles(got), want) {
		t.Fatalf("custom stations = %v, want %v", customTitles(got), want)
	}
	if !got[0].Stream || !got[0].Realtime {
		t.Errorf("custom station = %+v, want a live stream", got[0])
	}
	if local := p.LocalStationTracks(); len(local) != 2 || local[0].Path != BuiltinURL {
		t.Errorf("local stations = %v, want the built-in station, then radios.toml's", customTitles(local))
	}
}

// An added station is appended to radios.toml, whose lines stay as they
// were, comments and all; it is one of the listener's stations at once, in
// file order, and the observer hears of it so the catalog follows. The
// file's own changes since start are kept and read back too.
func TestAddStationAppendsToRadiosToml(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLIAMP_CONFIG_DIR", dir)
	path := filepath.Join(dir, "radios.toml")
	original := "# my stations\n[[station]]\nname = \"Zebra FM\"\nurl = \"http://127.0.0.1/zebra\""
	writeFile(t, path, original)
	p := New(Options{Favorites: &Favorites{byURL: map[string]struct{}{}}})
	notified := 0
	p.OnFavoritesToggled(func() { notified++ })

	// Edited by hand while ddsonic runs.
	edited := original + "\n[[station]]\nname = \"By Hand\"\nurl = \"https://hand.example/live\"\n"
	writeFile(t, path, edited)

	track, err := p.AddStation("  Quote \"Jazz\" FM ", " https://jazz.example/stream.mp3 ")
	if err != nil {
		t.Fatal(err)
	}
	if track.Title != `Quote "Jazz" FM` || track.Path != "https://jazz.example/stream.mp3" || !track.Stream || !track.Realtime {
		t.Errorf("added = %+v, want the trimmed station as a live stream", track)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(data), edited) {
		t.Errorf("radios.toml = %q, want it to start with the file as it was", data)
	}
	want := []string{"Zebra FM http://127.0.0.1/zebra", "By Hand https://hand.example/live", `Quote "Jazz" FM https://jazz.example/stream.mp3`}
	if got := customTitles(p.CustomStationTracks()); !slices.Equal(got, want) {
		t.Errorf("custom stations = %v, want %v", got, want)
	}
	if notified != 1 {
		t.Errorf("observer calls = %d, want 1", notified)
	}
	// A fresh start reads the same stations from the file.
	again := New(Options{Favorites: &Favorites{byURL: map[string]struct{}{}}})
	if got := customTitles(again.CustomStationTracks()); !slices.Equal(got, want) {
		t.Errorf("after restart = %v, want %v", got, want)
	}
}

// A station is added only with a name and a direct http or https address
// that no station of the listener's has yet. A refusal leaves the file and
// the stations as they were and tells no one.
func TestAddStationRefusals(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLIAMP_CONFIG_DIR", dir)
	path := filepath.Join(dir, "radios.toml")
	original := "[[station]]\nname = \"Zebra FM\"\nurl = \"http://127.0.0.1/zebra\"\n"
	writeFile(t, path, original)
	p := New(Options{Favorites: &Favorites{byURL: map[string]struct{}{}}})
	notified := 0
	p.OnFavoritesToggled(func() { notified++ })

	for _, c := range []struct {
		name, url string
		want      error
	}{
		{"", "https://a.example/s", ErrStationName},
		{"   ", "https://a.example/s", ErrStationName},
		{"Two\nLines", "https://a.example/s", ErrStationName},
		{"A", "", ErrStationURL},
		{"A", "a.example/stream", ErrStationURL},
		{"A", "ftp://a.example/stream", ErrStationURL},
		{"A", "file:///home/me/song.mp3", ErrStationURL},
		{"A", "https:///nohost", ErrStationURL},
		{"A", "https://a.example/my stream", ErrStationURL},
		{"A", "https://soundcloud.com/someone/live", ErrStationURL},
		{"A", "https://www.youtube.com/watch?v=x", ErrStationURL},
		{"Again", "http://127.0.0.1/zebra", ErrStationExists},
	} {
		if _, err := p.AddStation(c.name, c.url); !errors.Is(err, c.want) {
			t.Errorf("AddStation(%q, %q) = %v, want %v", c.name, c.url, err, c.want)
		}
	}
	if data, _ := os.ReadFile(path); string(data) != original {
		t.Errorf("radios.toml = %q, want it unchanged", data)
	}
	if got := len(p.CustomStationTracks()); got != 1 || notified != 0 {
		t.Errorf("custom stations = %d, observer calls = %d; want 1, 0", got, notified)
	}
}

// With no radios.toml yet, the first station added creates it.
func TestAddStationCreatesRadiosToml(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "config")
	t.Setenv("CLIAMP_CONFIG_DIR", dir)
	p := New(Options{Favorites: &Favorites{byURL: map[string]struct{}{}}})
	if _, err := p.AddStation("First", "http://first.example/live"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "radios.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if want := "[[station]]\nname = \"First\"\nurl = \"http://first.example/live\"\n"; string(data) != want {
		t.Errorf("radios.toml = %q, want %q", data, want)
	}
}

// Removing a station takes its [[station]] section out of radios.toml and
// leaves every other byte as it was: comments, hand edits and the other
// sections. A station just added and then removed leaves the file exactly
// as it was before. The observer hears of it so the catalog follows.
func TestRemoveStationKeepsTheRestOfRadiosToml(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLIAMP_CONFIG_DIR", dir)
	path := filepath.Join(dir, "radios.toml")
	original := "# my stations\n[[station]]\nname = \"Zebra FM\"\nurl = \"http://127.0.0.1/zebra\"\n\n# keep me\n[[station]]\n  name = \"Mid\" \n  url = \"https://mid.example/live\"\n\n[[station]]\nname = \"Last\"\nurl = \"https://last.example/s\"\n"
	writeFile(t, path, original)
	p := New(Options{Favorites: &Favorites{byURL: map[string]struct{}{}}})
	notified := 0
	p.OnFavoritesToggled(func() { notified++ })

	if _, err := p.AddStation("Added", "https://added.example/s"); err != nil {
		t.Fatal(err)
	}
	if err := p.RemoveStation("https://added.example/s"); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); string(data) != original {
		t.Fatalf("radios.toml after add and remove = %q, want %q", data, original)
	}

	if err := p.RemoveStation("https://mid.example/live"); err != nil {
		t.Fatal(err)
	}
	want := "# my stations\n[[station]]\nname = \"Zebra FM\"\nurl = \"http://127.0.0.1/zebra\"\n\n# keep me\n[[station]]\nname = \"Last\"\nurl = \"https://last.example/s\"\n"
	if data, _ := os.ReadFile(path); string(data) != want {
		t.Errorf("radios.toml = %q, want %q", data, want)
	}
	if err := p.RemoveStation("http://127.0.0.1/zebra"); err != nil {
		t.Fatal(err)
	}
	want = "# my stations\n# keep me\n[[station]]\nname = \"Last\"\nurl = \"https://last.example/s\"\n"
	if data, _ := os.ReadFile(path); string(data) != want {
		t.Errorf("radios.toml = %q, want %q", data, want)
	}
	if got := customTitles(p.CustomStationTracks()); !slices.Equal(got, []string{"Last https://last.example/s"}) {
		t.Errorf("custom stations = %v, want the last one", got)
	}
	if notified != 4 {
		t.Errorf("observer calls = %d, want 4", notified)
	}
	if err := p.RemoveStation("http://127.0.0.1/zebra"); !errors.Is(err, ErrStationGone) {
		t.Errorf("removing it again = %v, want ErrStationGone", err)
	}
	if notified != 4 {
		t.Errorf("observer calls after a refusal = %d, want 4", notified)
	}
}

// Editing a station rewrites the values of its name and url lines and no
// other byte: spacing, CRLF lines, comments and the other sections stay.
// A radios.toml that is a symlink stays one, and its target is changed.
// Sections that repeat the stream, listed once, change with it.
func TestEditStationChangesOnlyItsValues(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLIAMP_CONFIG_DIR", dir)
	target := filepath.Join(t.TempDir(), "my-radios.toml")
	original := "# mine\r\n[[station]]\r\n  name   =  \"Zebra FM\"  \r\nurl=\"http://127.0.0.1/zebra\"\r\n# after\r\n\r\n[[station]]\nname = \"Other\"\nurl = \"https://other.example/s\"\n[[station]]\nname = \"Zebra again\"\nurl = \"http://127.0.0.1/zebra\"\n"
	writeFile(t, target, original)
	link := filepath.Join(dir, "radios.toml")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	p := New(Options{Favorites: &Favorites{byURL: map[string]struct{}{}}})
	notified := 0
	p.OnFavoritesToggled(func() { notified++ })

	track, err := p.EditStation("http://127.0.0.1/zebra", " Zebra \"Live\" ", " https://zebra.example/hq ")
	if err != nil {
		t.Fatal(err)
	}
	if track.Title != `Zebra "Live"` || track.Path != "https://zebra.example/hq" || !track.Stream || !track.Realtime {
		t.Errorf("edited = %+v, want the trimmed station as a live stream", track)
	}
	want := "# mine\r\n[[station]]\r\n  name   =  \"Zebra \\\"Live\\\"\"  \r\nurl=\"https://zebra.example/hq\"\r\n# after\r\n\r\n[[station]]\nname = \"Other\"\nurl = \"https://other.example/s\"\n[[station]]\nname = \"Zebra \\\"Live\\\"\"\nurl = \"https://zebra.example/hq\"\n"
	if data, _ := os.ReadFile(target); string(data) != want {
		t.Errorf("radios.toml = %q, want %q", data, want)
	}
	if fi, err := os.Lstat(link); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Errorf("radios.toml is no longer a symlink: %v, %v", fi, err)
	}
	wantTracks := []string{`Zebra "Live" https://zebra.example/hq`, "Other https://other.example/s", `Zebra "Live" https://zebra.example/hq`}
	if got := customTitles(p.CustomStationTracks()); !slices.Equal(got, wantTracks) {
		t.Errorf("custom stations = %v, want %v", got, wantTracks)
	}
	again := New(Options{Favorites: &Favorites{byURL: map[string]struct{}{}}})
	if got := customTitles(again.CustomStationTracks()); !slices.Equal(got, wantTracks) {
		t.Errorf("after restart = %v, want %v", got, wantTracks)
	}
	if notified != 1 {
		t.Errorf("observer calls = %d, want 1", notified)
	}

	// Keeping the address and changing the name alone is an edit too.
	if _, err := p.EditStation("https://other.example/s", "Renamed", "https://other.example/s"); err != nil {
		t.Fatal(err)
	}
	if got := customTitles(p.CustomStationTracks())[1]; got != "Renamed https://other.example/s" {
		t.Errorf("renamed = %q", got)
	}
}

// An edit is refused, leaving the file and the stations alone and telling
// no one, for a name or address AddStation would refuse, an address
// another station has, or a station radios.toml no longer has.
func TestEditStationRefusals(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLIAMP_CONFIG_DIR", dir)
	path := filepath.Join(dir, "radios.toml")
	original := "[[station]]\nname = \"One\"\nurl = \"http://127.0.0.1/one\"\n\n[[station]]\nname = \"Two\"\nurl = \"http://127.0.0.1/two\"\n"
	writeFile(t, path, original)
	p := New(Options{Favorites: &Favorites{byURL: map[string]struct{}{}}})
	notified := 0
	p.OnFavoritesToggled(func() { notified++ })
	for _, c := range []struct {
		url, name, newURL string
		want              error
	}{
		{"http://127.0.0.1/one", "", "http://127.0.0.1/one", ErrStationName},
		{"http://127.0.0.1/one", "Two\nLines", "http://127.0.0.1/one", ErrStationName},
		{"http://127.0.0.1/one", "One", "one.example/live", ErrStationURL},
		{"http://127.0.0.1/one", "One", "https://www.youtube.com/watch?v=x", ErrStationURL},
		{"http://127.0.0.1/one", "One", "http://127.0.0.1/two", ErrStationExists},
		{"http://127.0.0.1/gone", "Gone", "http://127.0.0.1/gone", ErrStationGone},
	} {
		if _, err := p.EditStation(c.url, c.name, c.newURL); !errors.Is(err, c.want) {
			t.Errorf("EditStation(%q, %q, %q) = %v, want %v", c.url, c.name, c.newURL, err, c.want)
		}
	}
	if data, _ := os.ReadFile(path); string(data) != original {
		t.Errorf("radios.toml = %q, want it unchanged", data)
	}
	if notified != 0 {
		t.Errorf("observer calls = %d, want 0", notified)
	}
}
