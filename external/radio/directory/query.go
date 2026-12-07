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
)

// Page bounds.
const (
	DefaultLimit = 100
	MaxLimit     = 500
)

// Query selects a page of stations. Filters combine; the zero Query is the
// first page of the whole directory A–Z.
type Query struct {
	// Text matches every word as a prefix of a word in the station's
	// display name or tags, folding case and accents.
	Text    string
	Country string // ISO 3166-1 alpha-2, any case, or Unclassified
	Tag     string // one tag, any case, or Unclassified
	Order   Order
	Limit   int // DefaultLimit when <= 0, at most MaxLimit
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
	order := q.Order
	if match == "" {
		order = OrderName
	}
	country := strings.ToUpper(strings.TrimSpace(q.Country))
	tag := strings.ToLower(cleanText(q.Tag))
	fingerprint := fmt.Sprintf("%d\x00%s\x00%s\x00%s", order, match, country, tag)

	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return Page{}, fmt.Errorf("radio directory query: %w", err)
	}
	defer tx.Rollback()
	var gen int64
	if err := tx.QueryRowContext(ctx, `SELECT generation FROM directory_state WHERE id = 1`).Scan(&gen); err != nil {
		return Page{}, fmt.Errorf("radio directory query: %w", err)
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
	selects, orderBy := stationColumns+`, 0`, `s.sort_name, s.uuid`
	if order == OrderRelevance {
		selects, orderBy = stationColumns+`, f.rank`, `f.rank, s.id`
		if q.After != "" {
			where = append(where, `(f.rank > ? OR (f.rank = ? AND s.id > ?))`)
			args = append(args, after.Rank, after.Rank, after.ID)
		}
	} else if q.After != "" {
		where = append(where, `(s.sort_name, s.uuid) > (?, ?)`)
		args = append(args, after.SortName, after.UUID)
	}
	stmt := `SELECT ` + selects + ` FROM ` + from
	if len(where) > 0 {
		stmt += ` WHERE ` + strings.Join(where, ` AND `)
	}
	stmt += ` ORDER BY ` + orderBy + ` LIMIT ?`
	args = append(args, limit+1)

	rows, err := tx.QueryContext(ctx, stmt, args...)
	if err != nil {
		return Page{}, fmt.Errorf("radio directory query: %w", err)
	}
	defer rows.Close()
	page := Page{Generation: gen}
	var last cursorData
	for rows.Next() {
		if len(page.Stations) == limit {
			page.Next = last.encode()
			break
		}
		st, key, err := scanStation(rows, &last.Rank)
		if err != nil {
			return Page{}, fmt.Errorf("radio directory query: %w", err)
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
	if err := rows.Err(); err != nil {
		return Page{}, fmt.Errorf("radio directory query: %w", err)
	}
	return page, nil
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
