// ddsonic: All Stations, the full persistent station directory, and its
// search (#297). Kept in its own file so upstream merges stay
// conflict-free.

package library

import (
	"context"
	"errors"

	"github.com/bjarneo/cliamp/playlist"
)

// StationDirectory is the persistent copy of the radio station directory:
// every station it lists, kept locally and read a page at a time. Until a
// directory has been imported, Radio browses the directory online only.
type StationDirectory interface {
	// Imported reports whether a directory has been imported, so that
	// All Stations has stations to list and search's radio directory row
	// searches it instead of the directory online.
	Imported(ctx context.Context) (bool, error)
	// Stations returns the page of stations q selects, and the token of
	// the next page ("" after the last). A token from a directory since
	// replaced fails with ErrPageExpired.
	Stations(ctx context.Context, q DirectoryQuery) (DirectoryPage, error)
}

// DirectoryQuery selects a StationDirectory's stations, a page at a time.
type DirectoryQuery struct {
	// Text, when set, keeps the stations with each of its words as the
	// start of a word of their name or tags, case and accents folded. A
	// text without words keeps none.
	Text string
	// AnyTags, when set, keeps the stations carrying at least one of
	// these tags, each matched exactly as the directory stores it: a
	// Discover shelf's (#297).
	AnyTags []string
	Order   DirectoryOrder
	// After is the page token of the page before ("" for the first), read
	// for the same query.
	After string
}

// DirectoryOrder is the order of a StationDirectory's stations.
type DirectoryOrder int

const (
	// DirectoryByName is A–Z by name.
	DirectoryByName DirectoryOrder = iota
	// DirectoryByNameDesc is Z–A by name.
	DirectoryByNameDesc
	// DirectoryByRelevance is a text's best matches first; A–Z without
	// one.
	DirectoryByRelevance
)

// DirectoryPage is one page of a StationDirectory.
type DirectoryPage struct {
	Stations []DirectoryStation
	Next     string
}

// DirectoryStation is one station of a StationDirectory: ID is its
// identity in the directory, which outlasts a change of name or stream.
type DirectoryStation struct {
	ID    string
	Track playlist.Track
}

// ErrPageExpired means a page token's list changed since the page was
// read: the list starts again from its first page.
var ErrPageExpired = errors.New("the list changed since it was read")

// PagedLevel is implemented by levels too long to load at once: the full
// station directory. The UI loads the first page, then the next each time
// the cursor nears the end of the rows it has, so a list holds the rows
// looked at, not the whole directory. Load is LoadPage's first page in the
// opening order (SortableLevel), for callers that want one.
//
// A paged level that is a SortableLevel lists its rows in order s as
// LoadPage reads them: S reads the list again, from its first page, in its
// next order, instead of sorting the rows loaded.
type PagedLevel interface {
	Level
	// LoadPage returns the rows after the page token after ("" for the
	// first) in order s, and the token of the next page ("" after the
	// last). It fails with ErrPageExpired when the list changed since
	// after was read.
	LoadPage(ctx context.Context, s Sort, after string) (entries []Entry, next string, err error)
}

// directoryEntryPrefix makes a directory station's Entry.ID, which keeps
// the cursor on the station across reloads.
const directoryEntryPrefix = "radio-directory:"

// allStationsLevel is All Stations: every station of the directory, A–Z
// or Z–A by name (S), a page at a time. It says nothing of a limit (no
// NotedLevel): it lists the whole directory.
type allStationsLevel struct{ dir StationDirectory }

func (*allStationsLevel) Title() string { return "All Stations" }

// Load implements Level: the first page, A–Z.
func (l *allStationsLevel) Load(ctx context.Context) ([]Entry, error) {
	entries, _, err := l.LoadPage(ctx, SortAZ, "")
	return entries, err
}

// LoadPage implements PagedLevel.
func (l *allStationsLevel) LoadPage(ctx context.Context, s Sort, after string) ([]Entry, string, error) {
	order := DirectoryByName
	if s == SortZA {
		order = DirectoryByNameDesc
	}
	return directoryPage(ctx, l.dir, DirectoryQuery{Order: order, After: after})
}

// directoryPage is the rows of the page of dir that q selects, and the
// token of the next page. Each row plays its own station alone (PlayFrom):
// the rows loaded are wherever the list was scrolled to, not a queue
// anyone chose.
func directoryPage(ctx context.Context, dir StationDirectory, q DirectoryQuery) ([]Entry, string, error) {
	page, err := dir.Stations(ctx, q)
	if err != nil {
		return nil, "", err
	}
	entries := make([]Entry, len(page.Stations))
	for i := range page.Stations {
		st := page.Stations[i]
		track := &st.Track
		entries[i] = Entry{
			ID: directoryEntryPrefix + st.ID, Title: track.DisplayName(), Track: track,
			PlayFrom: func(context.Context) ([]playlist.Track, int, error) {
				return []playlist.Track{*track}, 0, nil
			},
		}
	}
	return entries, page.Next, nil
}

// Ranking implements SortableLevel.
func (*allStationsLevel) Ranking() Ranking { return RankVotes }

// NaturalSort implements SortableLevel.
func (*allStationsLevel) NaturalSort() string { return "" }

// Sorts implements SortableLevel: A–Z, and S turns it Z–A and back. The
// directory keeps no votes to rank by.
func (*allStationsLevel) Sorts() []Sort { return sortsAlphabetical }

// withAllStations is Browse Stations, entries, led by All Stations once
// dir has a directory imported. Until then, and when dir cannot say, it is
// entries alone: the directory's online lists, each saying when its limit
// cut it.
func withAllStations(entries []Entry, dir StationDirectory) Level {
	if dir == nil {
		return Menu("Browse Stations", entries...)
	}
	all := Entry{Title: "All Stations", Open: &allStationsLevel{dir: dir}}
	return NewLevel("Browse Stations", func(ctx context.Context) ([]Entry, error) {
		if ok, err := dir.Imported(ctx); err != nil || !ok {
			return entries, nil
		}
		return append([]Entry{all}, entries...), nil
	})
}

// importedDirectory is the persistent station directory the radio
// directory row searches: s's, once it is imported. It is nil before, when
// the directory cannot say, and when Radio cannot search the directory at
// all, so the row searches online as it always did, or is not there.
func (s *catalogView) importedDirectory(ctx context.Context) StationDirectory {
	if _, ok := s.radioProv.(stationSearcher); !ok || s.radioDir == nil {
		return nil
	}
	if ok, err := s.radioDir.Imported(ctx); err != nil || !ok {
		return nil
	}
	return s.radioDir
}

// directorySearchLevel is the persistent directory's stations matching
// text, a page at a time: the search's radio directory row once a
// directory is imported. It opens best match first, which the directory
// ranks; S turns it A–Z, then Z–A. Like All Stations it says nothing of a
// limit (no NotedLevel): it lists every match.
type directorySearchLevel struct {
	dir  StationDirectory
	text string
}

// Title is the online search's, which this search stands in for.
func (*directorySearchLevel) Title() string { return "Radio directory" }

// Load implements Level: the first page, best match first.
func (l *directorySearchLevel) Load(ctx context.Context) ([]Entry, error) {
	entries, _, err := l.LoadPage(ctx, SortNatural, "")
	return entries, err
}

// LoadPage implements PagedLevel.
func (l *directorySearchLevel) LoadPage(ctx context.Context, s Sort, after string) ([]Entry, string, error) {
	order := DirectoryByRelevance
	switch s {
	case SortAZ:
		order = DirectoryByName
	case SortZA:
		order = DirectoryByNameDesc
	}
	return directoryPage(ctx, l.dir, DirectoryQuery{Text: l.text, Order: order, After: after})
}

// Ranking implements SortableLevel.
func (*directorySearchLevel) Ranking() Ranking { return RankVotes }

// NaturalSort implements SortableLevel: the order the directory ranks a
// search's matches in.
func (*directorySearchLevel) NaturalSort() string { return "Best Match" }

// Sorts implements SortableLevel: best match, then A–Z and Z–A. The
// directory keeps no votes to rank by.
func (*directorySearchLevel) Sorts() []Sort { return sortsBestMatchFirst }

// sortsBestMatchFirst opens a search best match first, then cycles A–Z and
// Z–A: the persistent directory's search, which has no votes.
var sortsBestMatchFirst = []Sort{SortNatural, SortAZ, SortZA}
