package favorites

// ddsonic: the inherited favorites.toml's Local tracks in Local Music
// favorites (#324). Written in favorites.toml's own format, with entries of
// every kind it can hold; it is only ever read.

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// legacyFixture is a favorites.toml as the virtual Favorites playlist's f
// wrote it, newest first: two local files the library has, one it does
// not, a radio stream, a Navidrome track's URL and a Spotify track.
const legacyFixture = `[[entry]]
favorited_at = "2026-03-04T10:00:00Z"
path = "/m/Holst/Planets/02 Venus.flac"
title = "Venus"
artist = "Holst"

[[entry]]
favorited_at = "2026-03-03T10:00:00Z"
path = "https://radio.example.invalid/stream.mp3"
title = "Some Radio"

[[entry]]
favorited_at = "2026-03-02T10:00:00Z"
path = "https://navidrome.example.invalid/rest/stream?id=9"
title = "Remote Song"
provider_meta.navidrome.id = "9"

[[entry]]
favorited_at = "2026-03-01T10:00:00Z"
path = "spotify:track:0000000000000000000000"
title = "A Spotify Song"

[[entry]]
favorited_at = "2026-02-02T10:00:00Z"
path = "/m/Gone/01 Moved Away.mp3"
title = "Moved Away"

[[entry]]
favorited_at = "2026-02-01T10:00:00Z"
path = "/m/Holst/Planets/01 Mars, the \"Bringer\" of War.flac"
title = "Mars"
artist = "Holst"
`

const (
	venus = "/m/Holst/Planets/02 Venus.flac"
	mars  = "/m/Holst/Planets/01 Mars, the \"Bringer\" of War.flac"
	moved = "/m/Gone/01 Moved Away.mp3"
)

type legacyHome struct {
	legacy, local, recorded string
	library                 map[string]bool // the Local tracks the catalog has
	asked                   [][]string
}

func newLegacyHome(t *testing.T) *legacyHome {
	t.Helper()
	dir := t.TempDir()
	h := &legacyHome{
		legacy:   filepath.Join(dir, "favorites.toml"),
		local:    filepath.Join(dir, LocalFile),
		recorded: filepath.Join(dir, LegacyImportedFile),
		library:  map[string]bool{venus: true, mars: true},
	}
	if err := os.WriteFile(h.legacy, []byte(legacyFixture), 0o644); err != nil {
		t.Fatal(err)
	}
	return h
}

func (h *legacyHome) find(paths []string) (map[string]LocalItem, error) {
	h.asked = append(h.asked, slices.Clone(paths))
	out := map[string]LocalItem{}
	for _, p := range paths {
		if h.library[p] {
			out[p] = LocalItem{Kind: LocalTrack, ID: p, Title: "catalog " + filepath.Base(p), Artist: "Holst"}
		}
	}
	return out, nil
}

func (h *legacyHome) importNow(t *testing.T, l *Local) LegacyImport {
	t.Helper()
	res, err := l.ImportLegacy(NewAt(h.legacy), h.recorded, h.find)
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	return res
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// The Local tracks are added once each, before the favorites there were,
// oldest first; everything else stays in favorites.toml, which is never
// written; a favorite already there is not repeated.
func TestImportLegacyAddsLocalTracksOnce(t *testing.T) {
	h := newLegacyHome(t)
	existing := LocalItem{Kind: LocalAlbum, ID: "/m/Ravel\x00bolero", Title: "Boléro", Artist: "Ravel"}
	l := LoadLocalAt(h.local)
	for _, it := range []LocalItem{existing, {Kind: LocalTrack, ID: venus, Title: "Venus (mine)", Artist: "Holst"}} {
		if _, err := l.Toggle(it); err != nil {
			t.Fatal(err)
		}
	}

	res := h.importNow(t, l)
	if res != (LegacyImport{Added: 1, Present: 1, Unmapped: 4}) {
		t.Errorf("first import = %+v, want 1 added, 1 present, 4 unmapped", res)
	}
	// Only local absolute paths are looked up in the library.
	if len(h.asked) != 1 || !slices.Equal(h.asked[0], []string{venus, moved, mars}) {
		t.Errorf("looked up %q", h.asked)
	}
	reread := LoadLocalAt(h.local)
	if got := localIDs(t, reread, LocalTrack); !slices.Equal(got, []string{mars, venus}) {
		t.Errorf("favorite tracks = %q, want Mars added before the Venus already there", got)
	}
	tracks, _ := reread.Items(LocalTrack)
	if tracks[1].Title != "Venus (mine)" {
		t.Errorf("an existing favorite was rewritten: %+v", tracks[1])
	}
	if got := localIDs(t, reread, LocalAlbum); !slices.Equal(got, []string{existing.ID}) {
		t.Errorf("favorite albums = %q", got)
	}
	if !l.Contains(LocalTrack, mars) {
		t.Error("the running instance does not have the added favorite")
	}
	if got := readFile(t, h.legacy); !bytes.Equal(got, []byte(legacyFixture)) {
		t.Error("favorites.toml was written")
	}

	// Another startup adds nothing and writes nothing; only the entry the
	// library did not have is looked up again.
	before := readFile(t, h.local)
	res = h.importNow(t, LoadLocalAt(h.local))
	if res != (LegacyImport{Unmapped: 4}) {
		t.Errorf("second import = %+v", res)
	}
	if !slices.Equal(h.asked[1], []string{moved}) {
		t.Errorf("second lookup = %q, want only the file the library lacked", h.asked[1])
	}
	if !bytes.Equal(readFile(t, h.local), before) {
		t.Error("a repeated startup rewrote the favorites")
	}
}

// A favorite the listener removed after it was added stays removed; an
// entry the library gains later is added then, once.
func TestImportLegacyKeepsRemovalsAndAddsLater(t *testing.T) {
	h := newLegacyHome(t)
	l := LoadLocalAt(h.local)
	h.importNow(t, l)
	if on, err := l.Toggle(LocalItem{Kind: LocalTrack, ID: mars}); err != nil || on {
		t.Fatalf("remove Mars = %v, %v", on, err)
	}

	h.library[moved] = true // the file is back in the music folder, indexed
	l = LoadLocalAt(h.local)
	res := h.importNow(t, l)
	if res != (LegacyImport{Added: 1, Unmapped: 3}) {
		t.Errorf("import after the file came back = %+v", res)
	}
	if got := localIDs(t, LoadLocalAt(h.local), LocalTrack); !slices.Equal(got, []string{moved, venus}) {
		t.Errorf("favorite tracks = %q, want the returned file and Venus, Mars still removed", got)
	}
	for range 3 {
		h.importNow(t, LoadLocalAt(h.local))
	}
	if got := localIDs(t, LoadLocalAt(h.local), LocalTrack); !slices.Equal(got, []string{moved, venus}) {
		t.Errorf("after more startups = %q", got)
	}
}

// Storage that cannot be read adds and records nothing; no favorites.toml
// adds nothing.
func TestImportLegacyFailsSafe(t *testing.T) {
	h := newLegacyHome(t)
	if err := os.Mkdir(h.recorded, 0o755); err != nil { // the record cannot be read
		t.Fatal(err)
	}
	if _, err := LoadLocalAt(h.local).ImportLegacy(NewAt(h.legacy), h.recorded, h.find); err == nil {
		t.Error("an unreadable record was taken for none")
	}
	if _, err := os.Stat(h.local); !os.IsNotExist(err) {
		t.Errorf("favorites written despite the unreadable record: %v", err)
	}

	h = newLegacyHome(t)
	if err := os.Mkdir(h.local, 0o755); err != nil { // the favorites cannot be read
		t.Fatal(err)
	}
	if _, err := LoadLocalAt(h.local).ImportLegacy(NewAt(h.legacy), h.recorded, h.find); err == nil {
		t.Error("unreadable favorites were taken for none")
	}
	if _, err := os.Stat(h.recorded); !os.IsNotExist(err) {
		t.Errorf("recorded although nothing was added: %v", err)
	}

	h = newLegacyHome(t)
	if err := os.Remove(h.legacy); err != nil {
		t.Fatal(err)
	}
	if res := h.importNow(t, LoadLocalAt(h.local)); res != (LegacyImport{}) || len(h.asked) != 0 {
		t.Errorf("without favorites.toml = %+v, asked %q", res, h.asked)
	}
	for _, p := range []string{h.local, h.recorded} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Errorf("%s written without favorites.toml", filepath.Base(p))
		}
	}
}
