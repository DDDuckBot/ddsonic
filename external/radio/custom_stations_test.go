// ddsonic: tests for the listener's own stations (custom_stations.go).

package radio

import (
	"path/filepath"
	"slices"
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
