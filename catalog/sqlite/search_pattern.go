package sqlite

// ddsonic: /pattern/ search (#325). A query with a regular expression term
// is answered by reading each kind's rows one by one, the text the
// full-text index holds for it, and matching the pattern in Go: compiled once, with the
// query (catalog.ParseQuery). Ordinary terms beside a pattern still narrow
// the rows by the index, with their usual meaning. The scan keeps only the
// best rows it may return (A–Z), so memory stays bounded whatever matches,
// and it stops when the search's context is cancelled. The matches' rows
// are then read as an ordinary search reads its hits.

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/bjarneo/cliamp/catalog"
)

// patternHit is a scanned row that matched: its id, provider and the text
// it sorts by.
type patternHit struct {
	id       int64
	provider string
	key      string
}

// patternKeep bounds a scan's hits: each group (a provider when searching
// by source, else all) keeps its limit best, A–Z.
type patternKeep struct {
	limit  int
	groups map[string][]patternHit
}

func (k *patternKeep) add(group string, h patternHit) {
	hs := append(k.groups[group], h)
	if len(hs) >= 4*k.limit+64 { // prune now and then: amortized, bounded
		hs = k.best(hs)
	}
	k.groups[group] = hs
}

func (k *patternKeep) best(hs []patternHit) []patternHit {
	slices.SortFunc(hs, func(a, b patternHit) int { return cmp.Or(cmp.Compare(a.key, b.key), cmp.Compare(a.id, b.id)) })
	return slices.Clip(hs[:min(len(hs), k.limit)])
}

// patternScan is how a kind's rows are read for a pattern: its text
// columns, the ones the full-text index holds (searchKind.cols), and its
// sort key, from the kind's own table, so a provider filter uses the
// table's index and Radio's stations are read apart from tracks.
type patternScan struct {
	from string // FROM … with the provider column as p.provider
	cols map[string]int
	any  []int  // the columns an unlimited term matches: every one
	text string // the text columns, in their indexes' order
	sort string // a sort-key column, or "" to fold the first column
}

var patternScans = map[catalog.SearchKind]patternScan{
	catalog.SearchArtist: {from: "artists p", text: "p.name", sort: "p.sort_name",
		cols: map[string]int{catalog.FieldTitle: 0, catalog.FieldArtist: 0}, any: []int{0}},
	catalog.SearchAlbum: {from: "albums p", text: "p.title, p.artist_credit", sort: "p.sort_title",
		cols: map[string]int{catalog.FieldTitle: 0, catalog.FieldAlbum: 0, catalog.FieldArtist: 1}, any: []int{0, 1}},
	catalog.SearchTrack:    trackScan,
	catalog.SearchStation:  trackScan,
	catalog.SearchPlaylist: {from: "playlists p", text: "p.name", cols: map[string]int{catalog.FieldTitle: 0}, any: []int{0}},
}

var trackScan = patternScan{from: "tracks p LEFT JOIN albums al ON al.id = p.album_id",
	text: "p.title, p.artist_credit, COALESCE(al.title, p.album_title), p.genre",
	cols: map[string]int{catalog.FieldTitle: 0, catalog.FieldArtist: 1, catalog.FieldAlbum: 2, catalog.FieldGenre: 3},
	any:  []int{0, 1, 2, 3}}

// searchPattern is searchKind for a query with a /pattern/ term.
func (s *Store) searchPattern(ctx context.Context, kind catalog.SearchKind, q catalog.Query, limit int) ([]catalog.SearchResult, error) {
	spec, ps := searchKinds[kind], patternScans[kind]
	var ordinary []catalog.Term
	type patternTerm struct {
		term catalog.Term
		cols []int
	}
	var patterns []patternTerm
	for _, t := range q.Terms {
		switch col, ok := ps.cols[t.Field]; {
		case t.Pattern == nil:
			ordinary = append(ordinary, t)
		case t.Field == catalog.FieldAny:
			patterns = append(patterns, patternTerm{t, ps.any})
		case !ok:
			return nil, nil // the kind has no such field
		default:
			patterns = append(patterns, patternTerm{t, []int{col}})
		}
	}

	var args []any
	var where []string
	if len(ordinary) > 0 {
		match, ok := ftsMatch(ordinary, spec.cols)
		if !ok {
			return nil, nil
		}
		args = append(args, match)
		where = append(where, "p.id IN (SELECT rowid FROM "+spec.table+" WHERE "+spec.table+" MATCH ?)")
	}
	if spec.where != "" {
		where = append(where, fmt.Sprintf(spec.where, "p.provider"))
	}
	if len(q.Providers) > 0 {
		marks := make([]string, len(q.Providers))
		for i, p := range q.Providers {
			args = append(args, p)
			marks[i] = "?"
		}
		where = append(where, "p.provider IN ("+strings.Join(marks, ", ")+")")
	}
	sortCol := ps.sort
	if sortCol == "" {
		sortCol = "''"
	}
	scan := "SELECT p.id, p.provider, " + sortCol + ", " + ps.text + " FROM " + ps.from
	if len(where) > 0 {
		scan += " WHERE " + strings.Join(where, " AND ")
	}
	rows, err := s.db.QueryContext(ctx, scan, args...)
	if err != nil {
		return nil, fmt.Errorf("catalog pattern scan: %w", err)
	}
	defer rows.Close()

	bySource := q.BySource && len(q.Providers) != 1
	keep := patternKeep{limit: limit, groups: map[string][]patternHit{}}
	var id int64
	var provider, key string
	text := make([]string, len(ps.any)) // an unlimited term reads them all
	dest := []any{&id, &provider, &key}
	for i := range text {
		dest = append(dest, &text[i])
	}
	for n := 0; rows.Next(); n++ {
		if n%1024 == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err := rows.Scan(dest...); err != nil {
			return nil, fmt.Errorf("catalog pattern scan: %w", err)
		}
		if !slices.ContainsFunc(patterns, func(p patternTerm) bool {
			return !slices.ContainsFunc(p.cols, func(i int) bool { return p.term.Pattern.MatchString(text[i]) })
		}) {
			if ps.sort == "" {
				key = catalog.SortKey(text[0])
			}
			group := ""
			if bySource {
				group = provider
			}
			keep.add(group, patternHit{id: id, provider: provider, key: key})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("catalog pattern scan: %w", err)
	}

	var hits []patternHit
	for _, hs := range keep.groups {
		hits = append(hits, keep.best(hs)...)
	}
	if len(hits) == 0 {
		return nil, nil
	}
	slices.SortFunc(hits, func(a, b patternHit) int { return cmp.Or(cmp.Compare(a.key, b.key), cmp.Compare(a.id, b.id)) })
	return s.patternRows(ctx, kind, spec, hits)
}

// patternRows reads hits' rows, in their order (stations' favorites
// first), as an ordinary search reads its hits.
func (s *Store) patternRows(ctx context.Context, kind catalog.SearchKind, spec searchKind, hits []patternHit) ([]catalog.SearchResult, error) {
	// ?1 is the match an ordinary search has and ?2 its exact-title text,
	// which a pattern has neither of; the hits follow.
	args := []any{nil, ""}
	values := make([]string, len(hits))
	for i, h := range hits {
		args = append(args, h.id, i)
		values[i] = fmt.Sprintf("(?%d, ?%d)", len(args)-1, len(args))
	}
	order := "hits.rank"
	if spec.favorite != "" {
		order = spec.favorite + " DESC, hits.rank"
	}
	query := fmt.Sprintf(`WITH hits(id, rank) AS (VALUES %s)
		%s
		ORDER BY %s`, strings.Join(values, ", "), spec.selects, order)
	results, err := queryAll(ctx, s.db, spec.scan, query, args...)
	if err != nil {
		return nil, err
	}
	for i := range results {
		results[i].Kind = kind
		results[i].Provider = resultProvider(results[i])
	}
	return results, nil
}
