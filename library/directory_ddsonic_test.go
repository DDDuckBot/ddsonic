package library

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/playlist"
)

// fakeDirectory is a StationDirectory of names, paged by size, A–Z as
// given and Z–A reversed. A query's text keeps the names holding each of
// its words, in any case; by relevance they come in the order given. The
// page token is the index of the next station.
type fakeDirectory struct {
	names    []string
	size     int
	imported bool
	err      error
	// calls records each Stations call's order, text and token.
	calls []string
}

func (d *fakeDirectory) Imported(context.Context) (bool, error) { return d.imported, d.err }

func (d *fakeDirectory) Stations(ctx context.Context, q DirectoryQuery) (DirectoryPage, error) {
	order := map[DirectoryOrder]string{DirectoryByName: "az", DirectoryByNameDesc: "za", DirectoryByRelevance: "rel"}[q.Order]
	if q.Text != "" {
		order += "[" + q.Text + "]"
	}
	if len(q.AnyTags) > 0 {
		order += "{" + strings.Join(q.AnyTags, ",") + "}"
	}
	d.calls = append(d.calls, order+":"+q.After)
	if err := ctx.Err(); err != nil {
		return DirectoryPage{}, err
	}
	if q.After == "expired" {
		return DirectoryPage{}, ErrPageExpired
	}
	var names []string
	for _, n := range d.names {
		if matchesWords(n, q.Text) {
			names = append(names, n)
		}
	}
	if q.Order == DirectoryByNameDesc {
		slices.Reverse(names)
	}
	from := 0
	if q.After != "" {
		from, _ = strconv.Atoi(q.After)
	}
	to := min(from+d.size, len(names))
	var page DirectoryPage
	for i := from; i < to; i++ {
		page.Stations = append(page.Stations, DirectoryStation{
			ID:    "uuid-" + names[i],
			Track: playlist.Track{Path: "https://stream.example/" + names[i], Title: names[i], Stream: true, Realtime: true},
		})
	}
	if to < len(names) {
		page.Next = strconv.Itoa(to)
	}
	if q.After == "" {
		page.Total = len(names) // as the store: the first page counts the query
	}
	return page, nil
}

// matchesWords reports whether name holds each word of text, in any case.
func matchesWords(name, text string) bool {
	for _, w := range strings.Fields(text) {
		if !strings.Contains(strings.ToLower(name), strings.ToLower(w)) {
			return false
		}
	}
	return true
}

// Browse Stations lists All Stations only once a directory is imported:
// before, and when the directory cannot say, it is the online lists as
// they were.
func TestAllStationsAppearsOnceTheDirectoryIsImported(t *testing.T) {
	prov := &shuffledRadio{fakeProvider: fakeProvider{name: "Radio"}, stations: unsortedStations}
	online := titles(load(t, child(t, radio(prov, nil, nil, nil), "Browse Stations")))

	dir := &fakeDirectory{names: []string{"Alpha"}, size: 10}
	browse := child(t, radio(prov, nil, nil, dir), "Browse Stations")
	if got := titles(load(t, browse)); !slices.Equal(got, online) {
		t.Errorf("before an import Browse Stations = %q, want the online lists %q", got, online)
	}
	dir.err = errors.New("database is locked")
	dir.imported = true
	if got := titles(load(t, browse)); !slices.Equal(got, online) {
		t.Errorf("with the directory failing Browse Stations = %q, want the online lists %q", got, online)
	}
	dir.err = nil
	if got, want := titles(load(t, browse)), append([]string{"All Stations"}, online...); !slices.Equal(got, want) {
		t.Errorf("after an import Browse Stations = %q, want %q", got, want)
	}
	// The online lists keep their limit note (TestStationListNoteFollowsTheLimit).
	if _, ok := child(t, browse, "All Stations").(NotedLevel); ok {
		t.Error("All Stations has a note; it lists the whole directory")
	}
}

// All Stations reads the directory a page at a time, A–Z or Z–A as S
// asks, each row keeping the station's directory identity and playing
// that station alone.
func TestAllStationsPagesTheDirectory(t *testing.T) {
	dir := &fakeDirectory{names: []string{"Alpha", "Beta", "Gamma"}, size: 2, imported: true}
	l := child(t, radio(&fakeProvider{name: "Radio"}, nil, nil, dir), "Browse Stations")
	all := child(t, l, "All Stations")
	pl, ok := all.(PagedLevel)
	if !ok {
		t.Fatal("All Stations is not a PagedLevel")
	}
	sl, ok := all.(SortableLevel)
	if !ok || !slices.Equal(sl.Sorts(), []Sort{SortAZ, SortZA}) {
		t.Fatalf("All Stations sorts = %v, want A–Z and Z–A", sl)
	}

	ctx := context.Background()
	first, next, err := pl.LoadPage(ctx, SortAZ, "")
	if err != nil || !slices.Equal(titles(first), []string{"Alpha", "Beta"}) || next == "" {
		t.Fatalf("first page = %q, %q, %v", titles(first), next, err)
	}
	rest, next, err := pl.LoadPage(ctx, SortAZ, next)
	if err != nil || !slices.Equal(titles(rest), []string{"Gamma"}) || next != "" {
		t.Fatalf("last page = %q, %q, %v", titles(rest), next, err)
	}
	za, _, err := pl.LoadPage(ctx, SortZA, "")
	if err != nil || !slices.Equal(titles(za), []string{"Gamma", "Beta"}) {
		t.Fatalf("Z–A first page = %q, %v", titles(za), err)
	}
	if got := titles(load(t, all)); !slices.Equal(got, []string{"Alpha", "Beta"}) {
		t.Errorf("Load = %q, want the first page A–Z", got)
	}
	if _, _, err := pl.LoadPage(ctx, SortAZ, "expired"); !errors.Is(err, ErrPageExpired) {
		t.Errorf("expired token: error = %v, want ErrPageExpired", err)
	}

	e := first[1]
	if e.ID != "radio-directory:uuid-Beta" || e.Track == nil || e.Track.Path != "https://stream.example/Beta" {
		t.Fatalf("row = %+v, want the station's identity and stream", e)
	}
	tracks, at, err := e.PlayFrom(ctx)
	if err != nil || at != 0 || len(tracks) != 1 || tracks[0].Path != e.Track.Path {
		t.Errorf("PlayFrom = %v, %d, %v, want the station alone", tracks, at, err)
	}
}
