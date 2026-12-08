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

// Genres & Moods separates musical genres from listening intentions:
// Genres, then Moods, each a curated A–Z menu. Every entry lists the
// stations carrying any of its explicit tags, which its note shows exactly
// as matched.
func TestGenresAndMoodsAreCuratedExplicitTags(t *testing.T) {
	dir := &fakeDirectory{names: []string{"Alpha"}, size: 10, imported: true}
	gm := child(t, discoverWithDirectory(t, dir), "Genres & Moods")
	if got := titles(load(t, gm)); !slices.Equal(got, []string{"Genres", "Moods"}) {
		t.Fatalf("Genres & Moods = %q, want Genres then Moods", got)
	}
	if len(dir.calls) != 0 {
		t.Errorf("listing Genres & Moods read stations %q", dir.calls)
	}

	// Moods are the approved listening intentions and their exact tags.
	moods := child(t, gm, "Moods")
	wantMoods := []struct{ title, call, tags string }{
		{"Chill", "az{chill,chillout,chill out}:", "chill, chillout, chill out"},
		{"Focus", "az{focus,study,concentration}:", "focus, study, concentration"},
		{"Meditation", "az{meditation}:", "meditation"},
		{"Relaxation", "az{relax,relaxing,relaxation}:", "relax, relaxing, relaxation"},
		{"Sleep", "az{sleep,sleep music,sleeping}:", "sleep, sleep music, sleeping"},
	}
	var moodTitles []string
	for _, w := range wantMoods {
		moodTitles = append(moodTitles, w.title)
	}
	if got := titles(load(t, moods)); !slices.Equal(got, moodTitles) {
		t.Errorf("Moods = %q, want %q", got, moodTitles)
	}
	for _, w := range wantMoods {
		dir.calls = nil
		shelf := child(t, moods, w.title)
		if got := titles(load(t, shelf)); !slices.Equal(got, []string{"Alpha"}) {
			t.Errorf("%s = %q", w.title, got)
		}
		if !slices.Equal(dir.calls, []string{w.call}) {
			t.Errorf("%s read %q, want %q", w.title, dir.calls, w.call)
		}
		nl, ok := shelf.(NotedLevel)
		if !ok {
			t.Errorf("%s has no note", w.title)
		} else if note := strings.Join(nl.Note(false), " "); note != "Stations tagged "+w.tags+" in the station directory." {
			t.Errorf("%s note = %q, want its tags alone", w.title, note)
		}
	}

	// Genres are musical styles: none is a mood or lists a mood's tag.
	genres := load(t, child(t, gm, "Genres"))
	if got := titles(genres); len(got) == 0 || !slices.IsSorted(got) {
		t.Errorf("Genres = %q, want a curated A–Z list", got)
	}
	moodTags := map[string]bool{}
	for _, w := range wantMoods {
		for _, tag := range strings.Split(strings.Trim(w.call[2:], "{}:"), ",") {
			moodTags[tag] = true
		}
	}
	for _, want := range []string{"Jazz", "Rock", "Lounge"} {
		if !slices.Contains(titles(genres), want) {
			t.Errorf("Genres has no %q", want)
		}
	}
	for _, e := range genres {
		if slices.Contains(moodTitles, e.Title) {
			t.Errorf("Genres lists the mood %q", e.Title)
		}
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
		// Each tag as the directory stores tags: lower case, trimmed, no
		// commas; and none of them a mood's.
		for _, tag := range strings.Split(call[open+1:end], ",") {
			if tag != strings.ToLower(strings.TrimSpace(tag)) || tag == "" {
				t.Errorf("%q tag %q is not a stored tag", e.Title, tag)
			}
			if moodTags[tag] {
				t.Errorf("genre %q lists the mood tag %q", e.Title, tag)
			}
		}
	}
}
