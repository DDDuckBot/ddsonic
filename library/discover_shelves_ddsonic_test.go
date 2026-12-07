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
	if got, want := titles(load(t, d)), append(slices.Clone(online), "High-Fidelity", "Genres & Moods"); !slices.Equal(got, want) {
		t.Errorf("after an import Discover = %q, want %q", got, want)
	}
	if len(dir.calls) != 0 {
		t.Errorf("listing Discover read stations %q; a shelf reads them only when opened", dir.calls)
	}
}

// High-Fidelity lists the stations tagged with a lossless format in the
// station directory, which anyone may edit, and says so: the tags are the
// directory's, not the station's own report, and not the stream's codec
// checked, not verified playback, not bit-perfect. Its tags are a fixed,
// visible set; no bitrate tag ranks or admits a station.
func TestHighFidelityIsTheDirectorysLosslessTags(t *testing.T) {
	dir := &fakeDirectory{names: []string{"Alpha", "Beta", "Gamma"}, size: 2, imported: true}
	hifi := child(t, discoverWithDirectory(t, dir), "High-Fidelity")

	pl, ok := hifi.(PagedLevel)
	if !ok {
		t.Fatal("High-Fidelity is not a PagedLevel")
	}
	first, next, err := pl.LoadPage(context.Background(), SortAZ, "")
	if err != nil || !slices.Equal(titles(first), []string{"Alpha", "Beta"}) || next == "" {
		t.Fatalf("first page = %q, %q, %v", titles(first), next, err)
	}
	if want := "az{alac,flac,lossless}:"; !slices.Equal(dir.calls, []string{want}) {
		t.Errorf("High-Fidelity read %q, want %q: the lossless tags alone", dir.calls, want)
	}
	if sl, ok := hifi.(SortableLevel); !ok || !slices.Equal(sl.Sorts(), []Sort{SortAZ, SortZA}) {
		t.Errorf("High-Fidelity sorts = %v, want A–Z and Z–A; it decides no popularity", sl)
	}

	nl, ok := hifi.(NotedLevel)
	if !ok {
		t.Fatal("High-Fidelity has no note")
	}
	note := strings.Join(nl.Note(false), " ")
	for _, want := range []string{"tagged alac, flac, lossless in the station directory", "not verified"} {
		if !strings.Contains(strings.ToLower(note), want) {
			t.Errorf("note %q does not say %q", note, want)
		}
	}
	for _, claim := range []string{"bit-perfect", "kbps", "bitrate", "report", "station's", "own"} {
		if strings.Contains(strings.ToLower(note), claim) {
			t.Errorf("note %q mentions %q", note, claim)
		}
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
