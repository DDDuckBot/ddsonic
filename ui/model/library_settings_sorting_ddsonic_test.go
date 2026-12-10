package model

// ddsonic (Homeward §16, #301): Settings → Sorting → Albums. Its value is
// Albums' default order; Enter lists the orders an Albums list offers,
// and Enter on one saves it and goes back to Sorting.

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/library"
)

// fakeSortSaver records the orders saved, or fails with err.
type fakeSortSaver struct {
	saved []library.Sort
	err   error
}

func (s *fakeSortSaver) save(o library.Sort) error {
	if s.err != nil {
		return s.err
	}
	s.saved = append(s.saved, o)
	return nil
}

// sortingModel is the library with Settings last, Albums' default order
// def saved by s, open at Settings → Sorting.
func sortingModel(t *testing.T, def library.Sort, s *fakeSortSaver) Model {
	t.Helper()
	root := library.Menu("Music",
		library.Entry{Title: "Local", Open: library.Menu("Local")},
		library.Entry{Title: "Settings", Open: library.Settings()},
	)
	m := newLibraryModel(root)
	m.SetAlbumSortSetting(def, s.save)
	m = resized(t, m, 120, 40)
	m = libPress(t, m, "G")
	m = libPress(t, m, "l")
	return openCategory(t, m, "Sorting")
}

// albumsRow is Sorting's Albums row as the screen shows it, its words
// joined by spaces.
func albumsRow(t *testing.T, m Model) string {
	t.Helper()
	for line := range strings.SplitSeq(stripAnsi(m.View().Content), "\n") {
		if row := strings.Join(strings.Fields(strings.Trim(line, "│> ")), " "); strings.HasPrefix(row, "Albums ") && !strings.HasPrefix(row, "Albums lists") {
			return row
		}
	}
	t.Fatalf("no Albums row:\n%s", stripAnsi(m.View().Content))
	return ""
}

// Albums shows Album A–Z by default, and Sorting's note says it is every
// source's and that S is not saved. Enter lists the eight Albums orders in
// S's cycle, the one in effect marked; Enter on one saves it, goes back to
// Sorting, which shows it, and says so.
func TestSortingAlbumsIsChosenInSettings(t *testing.T) {
	s := &fakeSortSaver{}
	m := sortingModel(t, library.SortAZ, s)
	if got := albumsRow(t, m); got != "Albums Album A–Z" {
		t.Errorf("row %q, want Albums Album A–Z", got)
	}
	view := strings.Join(strings.Fields(stripAnsi(m.View().Content)), " ")
	for _, want := range []string{"every source", "S "} {
		if !strings.Contains(view, want) {
			t.Errorf("Sorting's note does not mention %q:\n%s", want, view)
		}
	}

	m = selectRow(t, m, "Albums")
	m = enter(t, m)
	if libCrumb(m) != "Music / Settings / Sorting / Albums" {
		t.Fatalf("at %q", libCrumb(m))
	}
	want := []string{"/ Album A–Z Selected", "/ Album Z–A", "/ Artist A–Z", "/ Artist Z–A",
		"/ Newest Release", "/ Oldest Release", "/ Recently Added", "/ Oldest Added"}
	if got := pickerRows(m); !slices.Equal(got, want) {
		t.Errorf("Albums lists %q, want %q", got, want)
	}

	m = selectRow(t, m, "Newest Release")
	m = enter(t, m)
	if libCrumb(m) != "Music / Settings / Sorting" {
		t.Fatalf("after choosing, at %q", libCrumb(m))
	}
	if !slices.Equal(s.saved, []library.Sort{library.SortMost}) {
		t.Errorf("saved %v, want [Newest Release]", s.saved)
	}
	if got := albumsRow(t, m); got != "Albums Newest Release" {
		t.Errorf("row %q after choosing Newest Release", got)
	}
	if view := stripAnsi(m.View().Content); !strings.Contains(view, "Albums: Newest Release") {
		t.Errorf("no status:\n%s", view)
	}
	m = selectRow(t, m, "Albums")
	m = enter(t, m)
	if got := pickerRows(m); !slices.Contains(got, "/ Newest Release Selected") || slices.Contains(got, "/ Album A–Z Selected") {
		t.Errorf("Albums lists %q, want Newest Release selected", got)
	}
}

// A save that fails keeps the order in effect, and the list, and says why.
func TestSortingAlbumsFailedSaveKeepsTheOrder(t *testing.T) {
	s := &fakeSortSaver{err: errors.New("disk full")}
	m := sortingModel(t, library.SortArtistZA, s)
	if got := albumsRow(t, m); got != "Albums Artist Z–A" {
		t.Errorf("row %q, want Albums Artist Z–A", got)
	}
	m = selectRow(t, m, "Albums")
	m = enter(t, m)
	m = selectRow(t, m, "Recently Added")
	m = enter(t, m)
	if libCrumb(m) != "Music / Settings / Sorting / Albums" {
		t.Errorf("a failed save left the list for %q", libCrumb(m))
	}
	if view := stripAnsi(m.View().Content); !strings.Contains(view, "Albums not changed: disk full") {
		t.Errorf("no error:\n%s", view)
	}
	if m.lib.albumSort.sort != library.SortArtistZA {
		t.Errorf("order in effect %v, want Artist Z–A kept", m.lib.albumSort.sort)
	}
}
