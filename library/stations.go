package library

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/provider"
)

// sortedByName sorts rows A–Z by the name each shows, the way every other
// library list sorts: catalog.SortKey folds case and accents and drops
// leading punctuation. No locale rules apply; scripts order by code point
// (Latin, then Greek, Cyrillic, Arabic, CJK). Ties fall to the name exactly
// as written, then to id (a stream URL, a channel or tag ID), so the order
// does not depend on the order the rows arrived in; rows equal in both keep
// their arrival order. It returns a new slice: rows, which may be a
// provider's own, is left as it is, and no name is changed.
func sortedByName[T any](rows []T, name, id func(T) string) []T {
	type keyed struct {
		key, name, id string
		row           T
	}
	ks := make([]keyed, len(rows))
	for i, r := range rows {
		n := name(r)
		ks[i] = keyed{catalog.SortKey(n), n, id(r), r}
	}
	slices.SortStableFunc(ks, func(a, b keyed) int {
		return cmp.Or(
			strings.Compare(a.key, b.key),
			strings.Compare(a.name, b.name),
			strings.Compare(a.id, b.id),
		)
	})
	out := make([]T, len(ks))
	for i, k := range ks {
		out[i] = k.row
	}
	return out
}

// sortedStations sorts radio stations A–Z by the name each row shows, then
// by stream URL.
func sortedStations(tracks []playlist.Track) []playlist.Track {
	return sortedByName(tracks, playlist.Track.DisplayName, func(t playlist.Track) string { return t.Path })
}

// stationLimit is implemented by a radio provider whose directory station
// lists (a country's, a tag's, a directory search) hold at most
// StationLimit stations of the directory rather than all of it. A list the
// limit cut then says so, and only so ("Limited to 200 stations"): it names
// no order, which the header does. A provider whose lists hold every
// station (a full directory) reports 0, or does not implement it, and its
// lists say nothing.
type stationLimit interface {
	StationLimit() int
}

// limitOf is the most stations prov's directory lists hold; 0 for none.
func limitOf(prov playlist.Provider) int {
	if sl, ok := prov.(stationLimit); ok {
		return max(sl.StationLimit(), 0)
	}
	return 0
}

// stationsLevel is a list of directory stations, which S sorts by votes
// (SortableLevel), with a note saying it is limited when the provider's
// limit cut it. It has Level's methods, Note, LoadCapped and the sort's
// only: radio providers do not sign in, so no AuthLevel is hidden.
type stationsLevel struct {
	Level
	// limit is the most stations the list holds; 0 when unlimited.
	limit int
	// natural names the order the stations load in, when the list opens
	// in it (SortableLevel.NaturalSort); "" when it opens Most Popular.
	natural string
	// sorts, when set, are the orders S cycles through, the first the one
	// the list opens in; unset, a directory station list's (sortsByRank).
	sorts []Sort
	// load, when set, is the rows and whether the limit cut them; Level's
	// Load is the rows alone. Unset, the list cannot say (Trending). Each
	// is stopped with the load's context (ddsonic, #297).
	load func(context.Context) ([]Entry, bool, error)
}

// Note implements NotedLevel: "Limited to N stations" when the load whose
// rows the list shows said the limit cut them; nothing for a shorter list,
// one not yet loaded, or an unlimited provider's. The order S shows the
// rows in does not change it, and a load the list no longer shows, nor one
// still on its way, has no say: the list keeps no verdict of its own.
func (l *stationsLevel) Note(cut bool) []string {
	if l.limit <= 0 || !cut {
		return nil
	}
	return []string{fmt.Sprintf("Limited to %d stations", l.limit)}
}

// LoadCapped implements CappedLevel.
func (l *stationsLevel) LoadCapped(ctx context.Context) ([]Entry, bool, error) {
	if l.load == nil {
		entries, err := l.Load(ctx)
		return entries, false, err
	}
	return l.load(ctx)
}

// Ranking implements SortableLevel.
func (*stationsLevel) Ranking() Ranking { return RankVotes }

// NaturalSort implements SortableLevel.
func (l *stationsLevel) NaturalSort() string { return l.natural }

// Sorts implements SortableLevel: a directory station list (a country's, a
// tag's, a directory search) opens Most Popular, by the directory's votes,
// the order the directory chose its stations in, unless its own orders are
// set (Discover's lists). The directory ranks a search by votes too: it has
// no relevance order to open in.
func (l *stationsLevel) Sorts() []Sort {
	if l.sorts != nil {
		return l.sorts
	}
	return sortsByRank
}

// directoryStationsLevel lists the directory stations load returns, each
// ranked by its votes (the list opens Most Popular), with a note saying it
// is limited when the provider's limit cut it (stationsLevel.Note): load
// says so (the directory's reply reached the limit, though fewer of its
// stations may be playable), or the stations are as many as the limit.
// The header names the order (SortName).
// The load's context reaches the lookup (ddsonic, #297), so leaving or
// reloading the list stops it.
func directoryStationsLevel(title string, prov playlist.Provider, load stationsLoad) Level {
	return limitedStationsLevel(title, prov, limitOf(prov), load)
}

// limitedStationsLevel is directoryStationsLevel with a limit of its own:
// Popular Stations, which holds more of the directory than a category.
func limitedStationsLevel(title string, prov playlist.Provider, limit int, load stationsLoad) Level {
	l := &stationsLevel{limit: max(limit, 0)}
	l.load = func(ctx context.Context) ([]Entry, bool, error) {
		ranked, cut, err := load(ctx)
		if err != nil {
			return nil, false, err
		}
		cut = l.limit > 0 && (cut || len(ranked) >= l.limit)
		return sortedByName(rankedEntries(ranked), func(e Entry) string { return e.Title }, rowID), cut, nil
	}
	l.Level = providerLevel(title, prov, func(ctx context.Context) ([]Entry, error) {
		entries, _, err := l.load(ctx)
		return entries, err
	})
	return l
}

// stationsLoad is a directory station list's lookup: the stations, each
// ranked by its votes, and whether the directory's limit cut them, stopped
// when ctx ends where the provider can stop it.
type stationsLoad func(ctx context.Context) ([]provider.RankedTrack, bool, error)

// rankedLoad is load as a load that cannot say whether the limit cut it,
// nor be stopped.
func rankedLoad(load func() ([]provider.RankedTrack, error)) stationsLoad {
	return func(context.Context) ([]provider.RankedTrack, bool, error) {
		ranked, err := load()
		return ranked, false, err
	}
}

// rankedEntries is a row for each station, ranked by its votes.
func rankedEntries(ranked []provider.RankedTrack) []Entry {
	entries := make([]Entry, len(ranked))
	for i := range ranked {
		t := &ranked[i].Track
		entries[i] = Entry{Title: t.DisplayName(), Track: t, Rank: ranked[i].Votes, Bitrate: ranked[i].Bitrate}
	}
	return entries
}

// unranked is tracks as stations whose votes are unknown.
func unranked(tracks []playlist.Track) []provider.RankedTrack {
	ranked := make([]provider.RankedTrack, len(tracks))
	for i, t := range tracks {
		ranked[i] = provider.RankedTrack{Track: t}
	}
	return ranked
}

// sortedPlaylists is a provider whose Playlists come A–Z by the name each
// row shows, then by ID: the cliamp radio channels, as Browse Stations
// lists them.
type sortedPlaylists struct{ playlist.Provider }

func (p sortedPlaylists) Playlists() ([]playlist.PlaylistInfo, error) {
	lists, err := p.Provider.Playlists()
	return sortedByName(lists, func(l playlist.PlaylistInfo) string { return l.Name }, func(l playlist.PlaylistInfo) string { return l.ID }), err
}
