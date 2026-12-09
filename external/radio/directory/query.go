package directory

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/bjarneo/cliamp/catalog"
)

// Station is one directory station. Name may be empty: the export carries
// blank names, so lists show DisplayName. Tags and Languages are lower-case
// and empty when unclassified; Country is an upper-case ISO 3166-1 alpha-2
// code or "" when unclassified. Lat and Long are both set or both nil.
type Station struct {
	UUID        string
	Name        string
	StreamURL   string
	Homepage    string
	Favicon     string
	Tags        []string
	Country     string
	Subdivision string // ISO 3166-2, or ""
	Languages   []string
	Lat, Long   *float64
}

// DisplayName is the station's name, or for a nameless station the host of
// its homepage, or else of its stream.
func (s Station) DisplayName() string {
	if s.Name != "" {
		return s.Name
	}
	for _, raw := range []string{s.Homepage, s.StreamURL} {
		if u, err := url.Parse(raw); err == nil && u.Hostname() != "" {
			return u.Hostname()
		}
	}
	return s.UUID
}

// Unclassified, as Query.Country or Query.Tag, selects stations without a
// country or without tags; Countries reports such stations under it.
const Unclassified = "-"

// Order is the order of a query's results.
type Order int

const (
	// OrderName lists stations A–Z by display name, case and accents
	// folded, ties broken by UUID.
	OrderName Order = iota
	// OrderRelevance ranks text matches best first, names outweighing tags,
	// ties broken by storage order. Without Text it is OrderName.
	OrderRelevance
	// OrderNameDesc lists stations Z–A by display name, case and accents
	// folded, ties broken by UUID descending, with the Latin names first:
	// Z–A runs through the names before latinBoundary, then through the
	// rest (Greek, Cyrillic, CJK…), as the library's in-memory lists keep
	// Latin names first in Z–A (#297).
	OrderNameDesc
)

// latinBoundary splits the folded sort names into the Latin group, which
// both name orders list first, and the rest. Folded names start with a
// letter or a digit, and Latin letters fold below Greek, the first script
// after them, so a name sorts before it exactly when it starts with a
// digit or a Latin letter. The in-memory lists group by first letter
// instead, so they differ only for a name whose digits are followed by
// another script ("1 Радио"), or with no letter or digit at all.
const latinBoundary = "\u0370"

// Page bounds.
const (
	DefaultLimit = 100
	MaxLimit     = 500
)

// Query selects a page of stations. Filters combine; the zero Query is the
// first page of the whole directory A–Z.
type Query struct {
	// Text matches every word as a prefix of a word in the station's
	// display name or tags, folding case and accents. A text without
	// words (punctuation alone) matches no station.
	Text    string
	Country string // ISO 3166-1 alpha-2, any case, or Unclassified
	Tag     string // one tag, any case, or Unclassified
	// AnyTags, when set, keeps the stations carrying at least one of these
	// tags, each matched exactly as stored (any case), like Tag: a
	// curated shelf's explicit tags (#297). Blank tags and Unclassified
	// match nothing, so a set without a usable tag selects no station.
	// At most maxTags are read.
	AnyTags []string
	// Contains, when it holds more than spaces, keeps the stations whose
	// display name holds it anywhere, case and accents folded as sort_name
	// is (catalog.Fold): the library's inline filter (ddsonic #329). Every
	// character is literal.
	Contains string
	Order    Order
	Limit    int // DefaultLimit when <= 0, at most MaxLimit
	// After continues from a previous page's Next, for the same query.
	After Cursor
}

// Cursor continues a query after a page. It is opaque and is valid only for
// the query and the generation that produced it.
type Cursor string

// Page is one page of results, all read from one committed generation.
// Next is empty on the last page.
type Page struct {
	Stations   []Station
	Next       Cursor
	Generation int64
	// Total, on a first page (a Query without After), is how many stations
	// the whole query selects in this generation: the stations its pages
	// list, each once, with the same filters (#297). It is 0 on the pages
	// after, which continue the first's generation and so its total.
	Total int
}

var (
	// ErrGenerationChanged means a cursor's generation was replaced; start
	// the query again from its first page.
	ErrGenerationChanged = errors.New("radio directory changed since this page")
	// ErrBadCursor means a cursor is malformed or belongs to another query.
	ErrBadCursor = errors.New("radio directory cursor does not match the query")
)

type cursorData struct {
	Generation int64   `json:"g"`
	Query      string  `json:"q"`
	SortName   string  `json:"k,omitempty"`
	UUID       string  `json:"u,omitempty"`
	Rank       float64 `json:"r,omitempty"`
	ID         int64   `json:"i,omitempty"`
}

func (c cursorData) encode() Cursor {
	b, _ := json.Marshal(c)
	return Cursor(base64.RawURLEncoding.EncodeToString(b))
}

func decodeCursor(c Cursor) (cursorData, error) {
	b, err := base64.RawURLEncoding.DecodeString(string(c))
	if err != nil {
		return cursorData{}, ErrBadCursor
	}
	var d cursorData
	if err := json.Unmarshal(b, &d); err != nil {
		return cursorData{}, ErrBadCursor
	}
	return d, nil
}

const stationColumns = `s.id, s.uuid, s.name, s.sort_name, s.url_stream, s.url_homepage, s.url_favicon,
	s.tags, s.country, s.subdivision, s.languages, s.geo_lat, s.geo_long`

// Query returns one page of stations from the committed generation. Before
// the first import it returns an empty page of generation 0.
func (s *Store) Query(ctx context.Context, q Query) (Page, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = DefaultLimit
	}
	limit = min(limit, MaxLimit)
	match := matchExpr(q.Text)
	// No word to match is no match, not the whole directory.
	none := match == "" && strings.TrimSpace(q.Text) != ""
	order := q.Order
	if match == "" && order == OrderRelevance {
		order = OrderName
	}
	country := strings.ToUpper(strings.TrimSpace(q.Country))
	tag := strings.ToLower(cleanText(q.Tag))
	anyTags := shelfTags(q.AnyTags)
	none = none || (len(q.AnyTags) > 0 && len(anyTags) == 0)
	contains := ""
	if strings.TrimSpace(q.Contains) != "" {
		contains = catalog.Fold(q.Contains)
	}
	fingerprint := fmt.Sprintf("%d\x00%s\x00%s\x00%s\x00%s", order, match, country, tag, strings.Join(anyTags, ","))
	if contains != "" { // a cursor of the whole list stays valid as it was
		fingerprint += "\x00" + contains
	}

	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return Page{}, fmt.Errorf("radio directory query: %w", err)
	}
	defer tx.Rollback()
	var gen int64
	if err := tx.QueryRowContext(ctx, `SELECT generation FROM directory_state WHERE id = 1`).Scan(&gen); err != nil {
		return Page{}, fmt.Errorf("radio directory query: %w", err)
	}

	if none {
		return Page{Generation: gen}, nil
	}
	var after cursorData
	if q.After != "" {
		if after, err = decodeCursor(q.After); err != nil {
			return Page{}, err
		}
		if after.Query != fingerprint {
			return Page{}, ErrBadCursor
		}
		if after.Generation != gen {
			return Page{}, ErrGenerationChanged
		}
	}

	var where []string
	var args []any
	from := `stations s`
	switch {
	case order == OrderRelevance:
		from = `stations_fts f JOIN stations s ON s.id = f.rowid`
		where = append(where, `stations_fts MATCH ?`)
		args = append(args, match)
	case match != "":
		where = append(where, `s.id IN (SELECT rowid FROM stations_fts WHERE stations_fts MATCH ?)`)
		args = append(args, match)
	}
	switch country {
	case "":
	case Unclassified:
		where = append(where, `s.country = ''`)
	default:
		where = append(where, `s.country = ?`)
		args = append(args, country)
	}
	switch tag {
	case "":
	case Unclassified:
		where = append(where, `s.tags = ''`)
	default:
		where = append(where, `s.id IN (SELECT station_id FROM station_tags WHERE tag = ?)`)
		args = append(args, tag)
	}
	if contains != "" {
		w, a := containsWhere(contains)
		where = append(where, w)
		args = append(args, a...)
	}
	if len(anyTags) > 0 {
		where = append(where, `s.id IN (SELECT station_id FROM station_tags WHERE tag IN (?`+
			strings.Repeat(`, ?`, len(anyTags)-1)+`))`)
		for _, t := range anyTags {
			args = append(args, t)
		}
	}

	// Each part is one range of the order, read with one statement; a page
	// reads them in turn until it has limit+1 rows (the extra one says
	// there is a next page). Only Z–A has two: the Latin names, then the
	// rest.
	type part struct {
		where   []string
		args    []any
		orderBy string
	}
	selects := stationColumns + `, 0`
	var parts []part
	switch order {
	case OrderRelevance:
		selects = stationColumns + `, f.rank`
		p := part{orderBy: `f.rank, s.id`}
		if q.After != "" {
			p.where = []string{`(f.rank > ? OR (f.rank = ? AND s.id > ?))`}
			p.args = []any{after.Rank, after.Rank, after.ID}
		}
		parts = []part{p}
	case OrderNameDesc:
		latin := part{where: []string{`s.sort_name < ?`}, args: []any{latinBoundary}, orderBy: `s.sort_name DESC, s.uuid DESC`}
		rest := part{where: []string{`s.sort_name >= ?`}, args: []any{latinBoundary}, orderBy: latin.orderBy}
		switch {
		case q.After == "":
			parts = []part{latin, rest}
		case after.SortName < latinBoundary:
			// The cursor bounds the range below latinBoundary already;
			// one bound lets the index seek straight to it.
			latin.where = []string{`(s.sort_name, s.uuid) < (?, ?)`}
			latin.args = []any{after.SortName, after.UUID}
			parts = []part{latin, rest}
		default:
			rest.where = append(rest.where, `(s.sort_name, s.uuid) < (?, ?)`)
			rest.args = append(rest.args, after.SortName, after.UUID)
			parts = []part{rest}
		}
	default:
		p := part{orderBy: `s.sort_name, s.uuid`}
		if q.After != "" {
			p.where = []string{`(s.sort_name, s.uuid) > (?, ?)`}
			p.args = []any{after.SortName, after.UUID}
		}
		parts = []part{p}
	}

	page := Page{Generation: gen}
	if q.After == "" {
		// The pages' own FROM and WHERE: what is counted is what is listed.
		stmt := `SELECT COUNT(*) FROM ` + from
		if len(where) > 0 {
			stmt += ` WHERE ` + strings.Join(where, ` AND `)
		}
		if err := tx.QueryRowContext(ctx, stmt, args...).Scan(&page.Total); err != nil {
			return Page{}, fmt.Errorf("radio directory query: %w", err)
		}
	}
	var last cursorData
	for _, p := range parts {
		w := append(append([]string{}, where...), p.where...)
		stmt := `SELECT ` + selects + ` FROM ` + from
		if len(w) > 0 {
			stmt += ` WHERE ` + strings.Join(w, ` AND `)
		}
		stmt += ` ORDER BY ` + p.orderBy + ` LIMIT ?`
		a := append(append(append([]any{}, args...), p.args...), limit+1-len(page.Stations))
		full, err := func() (bool, error) {
			rows, err := tx.QueryContext(ctx, stmt, a...)
			if err != nil {
				return false, err
			}
			defer rows.Close()
			for rows.Next() {
				if len(page.Stations) == limit {
					page.Next = last.encode()
					return true, nil
				}
				st, key, err := scanStation(rows, &last.Rank)
				if err != nil {
					return false, err
				}
				last = cursorData{Generation: gen, Query: fingerprint, SortName: key.sortName, UUID: st.UUID,
					Rank: last.Rank, ID: key.id}
				if order != OrderRelevance {
					last.Rank, last.ID = 0, 0
				} else {
					last.SortName, last.UUID = "", ""
				}
				page.Stations = append(page.Stations, st)
			}
			return false, rows.Err()
		}()
		if err != nil {
			return Page{}, fmt.Errorf("radio directory query: %w", err)
		}
		if full {
			break
		}
	}
	return page, nil
}

// shelfTags is Query.AnyTags as the stored tags it can match: each
// lower-cased and cleaned as Tag is, without blanks, Unclassified or
// repeats, at most maxTags.
func shelfTags(tags []string) []string {
	var out []string
	for _, t := range tags {
		t = strings.ToLower(cleanText(t))
		if t == "" || t == Unclassified || contains(out, t) {
			continue
		}
		out = append(out, t)
		if len(out) == maxTags {
			break
		}
	}
	return out
}

type rowKey struct {
	id       int64
	sortName string
}

func scanStation(rows *sql.Rows, extra ...any) (Station, rowKey, error) {
	var st Station
	var k rowKey
	var tags, langs string
	dest := append([]any{&k.id, &st.UUID, &st.Name, &k.sortName, &st.StreamURL, &st.Homepage, &st.Favicon,
		&tags, &st.Country, &st.Subdivision, &langs, &st.Lat, &st.Long}, extra...)
	if err := rows.Scan(dest...); err != nil {
		return Station{}, rowKey{}, err
	}
	st.Tags, st.Languages = list(tags), list(langs)
	return st, k, nil
}

func list(s string) []string {
	if s == "" {
		return nil
	}
	return strings.Split(s, ",")
}

// matchExpr turns free text into an FTS5 query requiring every word as a
// prefix. Words are runs of letters and digits, quoted, so no FTS syntax
// passes through. It is "" when the text has no words.
func matchExpr(text string) string {
	words := strings.FieldsFunc(text, func(r rune) bool { return !isWordRune(r) })
	for i, w := range words {
		words[i] = `"` + w + `"*`
	}
	return strings.Join(words, " ")
}

// Station returns the committed station with the given UUID, if present.
func (s *Store) Station(ctx context.Context, uuid string) (Station, bool, error) {
	u, ok := canonicalUUID(strings.TrimSpace(uuid))
	if !ok {
		return Station{}, false, nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+stationColumns+` FROM stations s WHERE s.uuid = ?`, u)
	if err != nil {
		return Station{}, false, fmt.Errorf("radio directory station: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		return Station{}, false, rows.Err()
	}
	st, _, err := scanStation(rows)
	if err != nil {
		return Station{}, false, fmt.Errorf("radio directory station: %w", err)
	}
	return st, true, nil
}

// Facet is one filter value and how many committed stations carry it.
type Facet struct {
	Value string
	Count int
}

// Countries lists every country code in the directory with its station
// count, by code, with stations lacking one counted under Unclassified.
func (s *Store) Countries(ctx context.Context) ([]Facet, error) {
	return s.facets(ctx, `SELECT CASE country WHEN '' THEN '`+Unclassified+`' ELSE country END, COUNT(*)
		FROM stations GROUP BY country ORDER BY country`)
}

// Tags lists up to limit tags (at most MaxLimit) carried by the most
// stations, most first, then by name.
func (s *Store) Tags(ctx context.Context, limit int) ([]Facet, error) {
	if limit <= 0 {
		limit = DefaultLimit
	}
	return s.facets(ctx, `SELECT tag, COUNT(*) AS n FROM station_tags GROUP BY tag
		ORDER BY n DESC, tag LIMIT ?`, min(limit, MaxLimit))
}

// AllTags lists every tag in the directory with how many committed
// stations carry it, most first, then by name: the whole index, which no
// limit cuts. A station counts once for a tag, however often its export
// repeated it.
func (s *Store) AllTags(ctx context.Context) ([]Facet, error) {
	return s.facets(ctx, `SELECT tag, COUNT(*) AS n FROM station_tags GROUP BY tag ORDER BY n DESC, tag`)
}

func (s *Store) facets(ctx context.Context, q string, args ...any) ([]Facet, error) {
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("radio directory facets: %w", err)
	}
	defer rows.Close()
	var out []Facet
	for rows.Next() {
		var f Facet
		if err := rows.Scan(&f.Value, &f.Count); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}
