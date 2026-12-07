// ddsonic: All Stations, the full persistent station directory (#297). Kept
// in its own file so upstream merges stay conflict-free.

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
	// All Stations has stations to list.
	Imported(ctx context.Context) (bool, error)
	// Stations returns the page of stations after the page token after
	// ("" for the first) by name, A–Z or, with desc, Z–A, and the token of
	// the next page ("" after the last). A token from a directory since
	// replaced fails with ErrPageExpired.
	Stations(ctx context.Context, desc bool, after string) (DirectoryPage, error)
}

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

// LoadPage implements PagedLevel. Each row plays its own station alone
// (PlayFrom): the rows loaded are wherever the list was scrolled to, not
// a queue anyone chose.
func (l *allStationsLevel) LoadPage(ctx context.Context, s Sort, after string) ([]Entry, string, error) {
	page, err := l.dir.Stations(ctx, s == SortZA, after)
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
