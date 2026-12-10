package config

// ddsonic (Homeward §16, #301): Settings → Sorting → Albums is the root
// album_sort, the order every source's Albums list opens in: "album_az"
// (the default), "album_za", "artist_az", "artist_za", "newest_release",
// "oldest_release", "recently_added" or "oldest_added".

import "testing"

// Every order loads, quoted as written or not, any case; anything else
// keeps Album A–Z.
func TestAlbumSortLoads(t *testing.T) {
	if got := defaultDdsonicConfig().AlbumSort; got != AlbumSortAlbumAZ {
		t.Errorf("default = %q, want album_az", got)
	}
	for _, tt := range []struct{ text, want string }{
		{`album_sort = "album_za"`, AlbumSortAlbumZA},
		{`album_sort = "Artist_AZ"`, AlbumSortArtistAZ},
		{`album_sort = "artist_za"`, AlbumSortArtistZA},
		{`album_sort = "newest_release"`, AlbumSortNewestRelease},
		{`album_sort = "oldest_release"`, AlbumSortOldestRelease},
		{`album_sort = "recently_added"`, AlbumSortRecentlyAdded},
		{`album_sort = "oldest_added"`, AlbumSortOldestAdded},
		{`album_sort = "album_az"`, AlbumSortAlbumAZ},
		{`album_sort = "most_played"`, AlbumSortAlbumAZ},
		{`album_sort = 3`, AlbumSortAlbumAZ},
		{`album_sort = ""`, AlbumSortAlbumAZ},
	} {
		if got := loadText(t, tt.text+"\n").Ddsonic.AlbumSort; got != tt.want {
			t.Errorf("%s: loaded %q, want %q", tt.text, got, tt.want)
		}
	}
}

// Saving writes the root entry alone, the rest of the file and its
// comments kept, and the next launch reads it. An unknown order is refused
// and nothing is written.
func TestAlbumSortSaves(t *testing.T) {
	path := writeConfigFile(t, "# mine\nvolume = -3 # quiet\n[radio]\ncountry = \"DE\"\n")
	if err := SaveAlbumSort(AlbumSortRecentlyAdded); err != nil {
		t.Fatal(err)
	}
	want := "# mine\nvolume = -3 # quiet\nalbum_sort = \"recently_added\"\n[radio]\ncountry = \"DE\"\n"
	if got := readFile(t, path); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Ddsonic.AlbumSort != AlbumSortRecentlyAdded {
		t.Errorf("next launch: %q, want recently_added", cfg.Ddsonic.AlbumSort)
	}
	if err := SaveAlbumSort("most_played"); err == nil {
		t.Error(`SaveAlbumSort("most_played") saved`)
	}
	if got := readFile(t, path); got != want {
		t.Errorf("a refused save changed the file:\n%s", got)
	}
	if err := SaveAlbumSort(AlbumSortAlbumAZ); err != nil {
		t.Fatal(err)
	}
	if got, want := readFile(t, path), "# mine\nvolume = -3 # quiet\nalbum_sort = \"album_az\"\n[radio]\ncountry = \"DE\"\n"; got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}
