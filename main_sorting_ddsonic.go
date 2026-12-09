package main

// ddsonic: Settings → Sorting → Albums (Homeward §16), album_sort from
// config.toml to the library's Albums lists and back.

import (
	"slices"

	"github.com/bjarneo/cliamp/config"
	"github.com/bjarneo/cliamp/library"
)

// albumSort is album_sort as an Albums order: config.AlbumSorts and
// library.AlbumSorts list them in the same order. An unknown value is
// Album A–Z.
func albumSort(value string) library.Sort {
	if i := slices.Index(config.AlbumSorts, value); i >= 0 {
		return library.AlbumSorts()[i]
	}
	return library.SortAZ
}

// albumSortValue is Albums order s as album_sort holds it.
func albumSortValue(s library.Sort) string {
	if i := slices.Index(library.AlbumSorts(), s); i >= 0 {
		return config.AlbumSorts[i]
	}
	return config.AlbumSortAlbumAZ
}

// albumSortSaver is Settings → Sorting → Albums' save: save writes the
// order's album_sort value. Albums lists opened afterwards open in it.
func albumSortSaver(save func(string) error) func(library.Sort) error {
	return func(s library.Sort) error { return save(albumSortValue(s)) }
}
