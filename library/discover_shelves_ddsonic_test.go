package library

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

// discoverWithDirectory is Radio → Discover with dir as the persistent
// directory.
func discoverWithDirectory(t *testing.T, dir StationDirectory) Level {
	t.Helper()
	prov := &discoverRadio{fakeRadio: fakeRadio{fakeProvider{name: "Radio"}}}
	return child(t, radio(prov, nil, nil, dir), "Discover")
}

// Discover's shelves read the imported directory alone: before an import,
// and when the directory cannot say, Discover is as it was.
func TestDiscoverShelvesAppearOnceTheDirectoryIsImported(t *testing.T) {
	online := []string{"Trending Stations", "Surprise Me"}
	if got := titles(load(t, discoverWithDirectory(t, nil))); !slices.Equal(got, online) {
		t.Fatalf("without a directory Discover = %q, want %q", got, online)
	}
	dir := &fakeDirectory{size: 10}
	d := discoverWithDirectory(t, dir)
	if got := titles(load(t, d)); !slices.Equal(got, online) {
		t.Errorf("before an import Discover = %q, want %q", got, online)
	}
	dir.imported, dir.err = true, errors.New("database is locked")
	if got := titles(load(t, d)); !slices.Equal(got, online) {
		t.Errorf("with the directory failing Discover = %q, want %q", got, online)
	}
	dir.err = nil
	if got, want := titles(load(t, d)), append(slices.Clone(online), "Genres & Moods"); !slices.Equal(got, want) {
		t.Errorf("after an import Discover = %q, want %q", got, want)
	}
	if len(dir.calls) != 0 {
		t.Errorf("listing Discover read stations %q; a shelf reads them only when opened", dir.calls)
	}
}

// A Genres & Moods shelf is read locally a page at a time, A–Z, and S
// turns it Z–A: it decides no popularity. (The tag-only High-Fidelity
// shelf is gone: Lossless and High Quality ask what the directory reports
// for each station's codec.)
func TestGenresAndMoodsShelvesPageLocally(t *testing.T) {
	dir := &fakeDirectory{names: []string{"Alpha", "Beta", "Gamma"}, size: 2, imported: true}
	jazz := child(t, child(t, discoverWithDirectory(t, dir), "Genres & Moods"), "Jazz")

	pl, ok := jazz.(PagedLevel)
	if !ok {
		t.Fatal("Jazz is not a PagedLevel")
	}
	first, next, err := pl.LoadPage(context.Background(), SortAZ, "")
	if err != nil || !slices.Equal(titles(first), []string{"Alpha", "Beta"}) || next == "" {
		t.Fatalf("first page = %q, %q, %v", titles(first), next, err)
	}
	if want := "az{jazz}:"; !slices.Equal(dir.calls, []string{want}) {
		t.Errorf("Jazz read %q, want %q", dir.calls, want)
	}
	if sl, ok := jazz.(SortableLevel); !ok || !slices.Equal(sl.Sorts(), []Sort{SortAZ, SortZA}) {
		t.Errorf("Jazz sorts = %v, want A–Z and Z–A", sl)
	}
	if _, ok := child(t, discoverWithDirectory(t, dir), "Genres & Moods").(PagedLevel); ok {
		t.Error("the Genres & Moods menu pages")
	}
}

// Genres & Moods is a curated menu: each entry lists the stations carrying
// any of its explicit tags, which its note shows exactly as matched.
func TestGenresAndMoodsAreCuratedExplicitTags(t *testing.T) {
	dir := &fakeDirectory{names: []string{"Alpha"}, size: 10, imported: true}
	gm := child(t, discoverWithDirectory(t, dir), "Genres & Moods")
	shelves := load(t, gm)
	if len(shelves) == 0 {
		t.Fatal("Genres & Moods is empty")
	}
	if got := titles(shelves); !slices.IsSorted(got) {
		t.Errorf("Genres & Moods = %q, want A–Z", got)
	}

	chill := child(t, gm, "Chill")
	if got := titles(load(t, chill)); !slices.Equal(got, []string{"Alpha"}) {
		t.Errorf("Chill = %q", got)
	}
	if want := "az{chill,chillout,lounge}:"; !slices.Equal(dir.calls, []string{want}) {
		t.Errorf("Chill read %q, want %q", dir.calls, want)
	}
	nl, ok := chill.(NotedLevel)
	if note := ""; !ok {
		t.Error("Chill has no note")
	} else if note = strings.Join(nl.Note(false), " "); !strings.Contains(note, "chill, chillout, lounge") {
		t.Errorf("Chill note = %q, want its tags", note)
	}

	// Every shelf asks for at least one tag, each as the directory stores
	// tags: lower case, trimmed, no commas.
	for _, e := range shelves {
		dir.calls = nil
		load(t, e.Open)
		if len(dir.calls) != 1 {
			t.Errorf("%q read %q, want one page", e.Title, dir.calls)
			continue
		}
		call := dir.calls[0]
		open, end := strings.Index(call, "{"), strings.Index(call, "}")
		if open < 0 || end <= open+1 {
			t.Errorf("%q read %q, want its tags", e.Title, call)
			continue
		}
		for _, tag := range strings.Split(call[open+1:end], ",") {
			if tag != strings.ToLower(strings.TrimSpace(tag)) || tag == "" {
				t.Errorf("%q tag %q is not a stored tag", e.Title, tag)
			}
		}
	}
}
