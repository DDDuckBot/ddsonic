// ddsonic: Radio → Discover's shelves from the persistent station
// directory (#297): High-Fidelity and Genres & Moods. Each is the stations
// carrying any of a fixed, visible set of the directory's own tags, read
// locally a page at a time; nothing is asked of the network. Kept in its
// own file so upstream merges stay conflict-free.

package library

import (
	"context"
	"strings"
)

// highFidelityTags are the directory tags naming a lossless format. The
// directory accepts tags from anyone and the local copy keeps no codec, so
// High-Fidelity says the stream is not verified. A bitrate is never a
// quality claim here.
var highFidelityTags = []string{"alac", "flac", "lossless"}

// curatedShelf is one Genres & Moods shelf: its title and the raw
// directory tags it lists, exactly as stored.
type curatedShelf struct {
	title string
	tags  []string
}

// curatedGenres are Genres & Moods → Genres, A–Z: musical styles. The full
// tag index stays under Browse Stations → Genres & Tags, unchanged.
var curatedGenres = []curatedShelf{
	{"Ambient", []string{"ambient"}},
	{"Blues", []string{"blues"}},
	{"Classical", []string{"classical"}},
	{"Electronic", []string{"electronic"}},
	{"Folk", []string{"folk"}},
	{"Hip-Hop", []string{"hip hop", "hip-hop", "hiphop"}},
	{"Jazz", []string{"jazz"}},
	{"Lo-Fi", []string{"lo-fi", "lofi"}},
	{"Lounge", []string{"lounge"}},
	{"Reggae", []string{"reggae"}},
	{"Rock", []string{"rock"}},
	{"Soul", []string{"soul"}},
}

// curatedMoods are Genres & Moods → Moods, A–Z: what the listener means
// to do, not a style. A station may carry tags of several moods, and of
// genres too, and is listed under each.
var curatedMoods = []curatedShelf{
	{"Chill", []string{"chill", "chillout", "chill out"}},
	{"Focus", []string{"focus", "study", "concentration"}},
	{"Meditation", []string{"meditation"}},
	{"Relaxation", []string{"relax", "relaxing", "relaxation"}},
	{"Sleep", []string{"sleep", "sleep music", "sleeping"}},
}

// shelfMenu is a menu of the curated shelves, each listing dir's stations
// carrying any of its tags under a note that names them.
func shelfMenu(title string, dir StationDirectory, curated []curatedShelf) Level {
	shelves := make([]Entry, len(curated))
	for i, g := range curated {
		shelves[i] = Entry{Title: g.title, Open: &tagShelfLevel{dir: dir, title: g.title, tags: g.tags,
			note: []string{"Stations tagged " + strings.Join(g.tags, ", ") + " in the station directory."}}}
	}
	return Menu(title, shelves...)
}

// withDiscoverShelves is Discover, entries, followed by High-Fidelity and
// Genres & Moods (Genres, then Moods) once dir has a directory imported. Until then, and when
// dir cannot say, it is entries alone.
func withDiscoverShelves(entries []Entry, dir StationDirectory) Level {
	if dir == nil {
		return Menu("Discover", entries...)
	}
	hifi := Entry{Title: "High-Fidelity", Open: &tagShelfLevel{dir: dir, title: "High-Fidelity", tags: highFidelityTags,
		note: []string{
			"Stations tagged " + strings.Join(highFidelityTags, ", ") + " in the station directory.",
			"Not verified: the stream's codec has not been checked.",
		}}}
	more := []Entry{hifi, {Title: "Genres & Moods", Open: Menu("Genres & Moods",
		Entry{Title: "Genres", Open: shelfMenu("Genres", dir, curatedGenres)},
		Entry{Title: "Moods", Open: shelfMenu("Moods", dir, curatedMoods)},
	)}}
	return NewLevel("Discover", func(ctx context.Context) ([]Entry, error) {
		if ok, err := dir.Imported(ctx); err != nil || !ok {
			return entries, nil
		}
		return append(append([]Entry{}, entries...), more...), nil
	})
}

// tagShelfLevel is the directory's stations carrying any of tags, A–Z or
// Z–A by name (S), a page at a time. Its note names the tags, so the list
// says what it is; it ranks nothing by popularity.
type tagShelfLevel struct {
	dir   StationDirectory
	title string
	tags  []string
	note  []string
}

func (l *tagShelfLevel) Title() string { return l.title }

// Note implements NotedLevel: a fixed note.
func (l *tagShelfLevel) Note(bool) []string { return l.note }

// Load implements Level: the first page, A–Z.
func (l *tagShelfLevel) Load(ctx context.Context) ([]Entry, error) {
	entries, _, err := l.LoadPage(ctx, SortAZ, "")
	return entries, err
}

// LoadPage implements PagedLevel.
func (l *tagShelfLevel) LoadPage(ctx context.Context, s Sort, after string) ([]Entry, string, error) {
	order := DirectoryByName
	if s == SortZA {
		order = DirectoryByNameDesc
	}
	return directoryPage(ctx, l.dir, DirectoryQuery{AnyTags: l.tags, Order: order, After: after})
}

// Ranking implements SortableLevel.
func (*tagShelfLevel) Ranking() Ranking { return RankVotes }

// NaturalSort implements SortableLevel.
func (*tagShelfLevel) NaturalSort() string { return "" }

// Sorts implements SortableLevel: A–Z, and S turns it Z–A and back.
func (*tagShelfLevel) Sorts() []Sort { return sortsAlphabetical }
