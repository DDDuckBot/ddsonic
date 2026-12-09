package library

// ddsonic (Homeward owner assembly): a seam between two independently
// reviewed changes, pinned destinations (#319) and sorting a source's
// favorite tracks (#301), each reviewed without the other. A pinned
// Favorites opens the same list the source's menu does, so it sorts the
// same way: Newest First first.

import (
	"testing"

	"github.com/bjarneo/cliamp/catalog"
)

func TestPinnedSpotifyFavoritesSortsAsTheMenuDoes(t *testing.T) {
	pins := NewPins([]Pin{{Source: catalog.Spotify, Dest: DestFavorites}})
	src := Sources{Spotify: &fakeSpotify{fakeProvider{name: "Spotify"}}, Settings: true, Pins: pins}
	entries := load(t, Root(src))
	if len(entries) == 0 || entries[0].Section != "Pinned" || entries[0].Title != "Favorites" {
		t.Fatalf("root = %v, want the Favorites pin first", titles(entries))
	}
	pinned, ok := entries[0].Open.(SortableLevel)
	if !ok {
		t.Fatalf("the Favorites pin opens %T, not a sortable list", entries[0].Open)
	}
	menu, ok := child(t, Spotify(&fakeSpotify{fakeProvider{name: "Spotify"}}), "Favorites").(SortableLevel)
	if !ok {
		t.Fatal("Spotify → Favorites is not sortable")
	}
	if got, want := SortName(pinned, OpeningSort(pinned)), "Newest First"; got != want {
		t.Errorf("the Favorites pin opens %q, want %q", got, want)
	}
	if got, want := SortName(pinned, OpeningSort(pinned)), SortName(menu, OpeningSort(menu)); got != want {
		t.Errorf("the Favorites pin opens %q, the menu's Favorites %q", got, want)
	}
}
