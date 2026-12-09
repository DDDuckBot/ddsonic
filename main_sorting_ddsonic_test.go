package main

// ddsonic (Homeward §16): album_sort, from config.toml to the library's
// Albums lists, and Settings → Sorting → Albums back to it.

import (
	"errors"
	"testing"

	"github.com/bjarneo/cliamp/config"
	"github.com/bjarneo/cliamp/library"
)

// Each album_sort value is the Albums order of its name; an unknown one is
// Album A–Z.
func TestAlbumSortReadsEachOrder(t *testing.T) {
	for value, want := range map[string]library.Sort{
		"album_az": library.SortAZ, "album_za": library.SortZA,
		"artist_az": library.SortArtistAZ, "artist_za": library.SortArtistZA,
		"newest_release": library.SortMost, "oldest_release": library.SortLeast,
		"recently_added": library.SortRecentlyAdded, "oldest_added": library.SortOldestAdded,
		"": library.SortAZ, "most_played": library.SortAZ,
	} {
		if got := albumSort(value); got != want {
			t.Errorf("albumSort(%q) = %v, want %v", value, got, want)
		}
	}
	for _, s := range library.AlbumSorts() {
		if albumSort(albumSortValue(s)) != s {
			t.Errorf("order %v does not come back from %q", s, albumSortValue(s))
		}
	}
}

// The saver writes the order's album_sort value; a failed write is
// returned as it is.
func TestAlbumSortSaverWritesTheValue(t *testing.T) {
	var saved []string
	save := albumSortSaver(func(v string) error { saved = append(saved, v); return nil })
	if err := save(library.SortRecentlyAdded); err != nil || len(saved) != 1 || saved[0] != config.AlbumSortRecentlyAdded {
		t.Errorf("saved %q, err %v; want recently_added", saved, err)
	}
	full := errors.New("disk full")
	if err := albumSortSaver(func(string) error { return full })(library.SortZA); !errors.Is(err, full) {
		t.Errorf("err %v, want the write's", err)
	}
}
