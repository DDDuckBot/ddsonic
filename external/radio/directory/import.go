package directory

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/bjarneo/cliamp/catalog"
)

// ErrRejected wraps every reason an export was refused as a whole: it is
// malformed, truncated, too large, too small, sharply smaller than the
// current generation, or carries a missing, invalid or repeated UUID.
var ErrRejected = errors.New("radio directory export rejected")

func reject(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrRejected, fmt.Sprintf(format, args...))
}

// Source describes where an export came from. Its validators and URL are
// stored with the generation it becomes.
type Source struct {
	URL          string
	ETag         string
	LastModified string
}

// Result summarizes a committed replacement.
type Result struct {
	Generation int64
	Stations   int // accepted and stored
	Skipped    int // station objects without a usable stream URL
	Added      int // UUIDs not in the previous generation
	Removed    int // UUIDs of the previous generation absent from this one
}

// maxSkippedPercent rejects an export when more than this share of its
// station objects lack a usable stream URL: the measured export had none.
const maxSkippedPercent = 1

// Replace imports the gzip-compressed Radio Browser JSON export read from
// r and commits it as the next generation, replacing the whole directory:
// stations absent from the export are removed. The export is decoded as a
// stream within the Store's size bounds and validated in full before the
// commit. If anything fails, the committed generation stays exactly as it
// was, readers never see a partial import, and the failure is recorded in
// Status unless ctx was canceled. Errors that reject the export itself wrap
// ErrRejected.
//
// The write transaction lasts as long as reading r, so callers should pass
// a downloaded file rather than a network stream.
func (s *Store) Replace(ctx context.Context, r io.Reader, src Source) (Result, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.replace(ctx, r, src)
	if err != nil {
		if ctx.Err() == nil {
			if ferr := s.recordFailure(ctx, err.Error(), time.Time{}); ferr != nil {
				err = errors.Join(err, ferr)
			}
		}
		return Result{}, err
	}
	// Return the WAL's space now that the import is committed. Best effort:
	// a reader can hold the checkpoint back, and SQLite retries it later.
	_, _ = s.wdb.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`)
	return res, nil
}

func (s *Store) replace(ctx context.Context, r io.Reader, src Source) (Result, error) {
	tx, err := s.wdb.BeginTx(ctx, nil) // BEGIN IMMEDIATE
	if err != nil {
		return Result{}, fmt.Errorf("radio directory replace: begin: %w", err)
	}
	defer tx.Rollback()

	var prevGen int64
	var prevCount int
	if err := tx.QueryRowContext(ctx, `SELECT generation, station_count FROM directory_state WHERE id = 1`).
		Scan(&prevGen, &prevCount); err != nil {
		return Result{}, fmt.Errorf("radio directory replace: %w", err)
	}
	previous, err := currentUUIDs(ctx, tx)
	if err != nil {
		return Result{}, err
	}
	if _, err := tx.ExecContext(ctx, dataTables); err != nil {
		return Result{}, fmt.Errorf("radio directory replace: stage: %w", err)
	}

	ins, err := newInserter(ctx, tx)
	if err != nil {
		return Result{}, err
	}
	defer ins.close()

	res := Result{Generation: prevGen + 1}
	seen := make(map[string]struct{}, max(len(previous), 1024))
	total := 0
	sum, err := decodeExport(r, s.opts, func(e exportRow) error {
		total++
		if total > s.opts.MaxStations {
			return reject("more than %d stations", s.opts.MaxStations)
		}
		st, ok, err := e.station(total)
		if err != nil {
			return err
		}
		if _, dup := seen[st.UUID]; dup {
			return reject("station %d repeats UUID %s", total, st.UUID)
		}
		seen[st.UUID] = struct{}{}
		if !ok {
			res.Skipped++
			return nil
		}
		if _, had := previous[st.UUID]; !had {
			res.Added++
		}
		res.Stations++
		return ins.insert(ctx, st)
	})
	if err != nil {
		return Result{}, err
	}

	if res.Skipped*100 > total*maxSkippedPercent {
		return Result{}, reject("%d of %d stations have no usable stream URL", res.Skipped, total)
	}
	if res.Stations < s.opts.MinStations {
		return Result{}, reject("%d stations, fewer than the minimum %d", res.Stations, s.opts.MinStations)
	}
	if prevCount > 0 && res.Stations*100 < prevCount*(100-s.opts.MaxShrinkPercent) {
		return Result{}, reject("%d stations, more than %d%% fewer than the current %d",
			res.Stations, s.opts.MaxShrinkPercent, prevCount)
	}
	res.Removed = len(previous) - (res.Stations - res.Added)
	ins.close()
	if _, err := tx.ExecContext(ctx, dataIndexes); err != nil {
		return Result{}, fmt.Errorf("radio directory replace: index: %w", err)
	}
	if err := checkIntegrity(ctx, tx, res.Stations); err != nil {
		return Result{}, err
	}

	now := s.opts.Now().UnixMilli()
	if _, err := tx.ExecContext(ctx, `UPDATE directory_state SET generation = ?, station_count = ?,
			imported_at = ?, checked_at = ?, etag = ?, last_modified = ?, source_url = ?, source_sha256 = ?,
			failed_at = 0, failure = '', retry_at = 0, failures = 0
		WHERE id = 1`, res.Generation, res.Stations, now, now,
		src.ETag, src.LastModified, src.URL, sum); err != nil {
		return Result{}, fmt.Errorf("radio directory replace: record generation: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Result{}, fmt.Errorf("radio directory replace: commit: %w", err)
	}
	return res, nil
}

func currentUUIDs(ctx context.Context, tx *sql.Tx) (map[string]struct{}, error) {
	rows, err := tx.QueryContext(ctx, `SELECT uuid FROM stations`)
	if err != nil {
		return nil, fmt.Errorf("radio directory replace: read current: %w", err)
	}
	defer rows.Close()
	out := map[string]struct{}{}
	for rows.Next() {
		var u string
		if err := rows.Scan(&u); err != nil {
			return nil, err
		}
		out[u] = struct{}{}
	}
	return out, rows.Err()
}

// checkIntegrity verifies the staged generation before it is committed: the
// database structure, the search index against the stations it indexes, and
// that every accepted station was stored.
func checkIntegrity(ctx context.Context, tx *sql.Tx, want int) error {
	var verdict string
	if err := tx.QueryRowContext(ctx, `PRAGMA quick_check`).Scan(&verdict); err != nil {
		return fmt.Errorf("radio directory integrity: %w", err)
	}
	if verdict != "ok" {
		return fmt.Errorf("radio directory integrity: %s", verdict)
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO stations_fts (stations_fts, rank) VALUES ('integrity-check', 1)`); err != nil {
		return fmt.Errorf("radio directory search index integrity: %w", err)
	}
	var stored int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM stations`).Scan(&stored); err != nil {
		return fmt.Errorf("radio directory integrity: %w", err)
	}
	if stored != want {
		return fmt.Errorf("radio directory integrity: stored %d of %d stations", stored, want)
	}
	return nil
}

type inserter struct {
	station, tag *sql.Stmt
}

func newInserter(ctx context.Context, tx *sql.Tx) (*inserter, error) {
	var ins inserter
	var err error
	prepare := func(q string) *sql.Stmt {
		if err != nil {
			return nil
		}
		var st *sql.Stmt
		st, err = tx.PrepareContext(ctx, q)
		return st
	}
	ins.station = prepare(`INSERT INTO stations (uuid, name, sort_name, url_stream, url_homepage, url_favicon,
		tags, country, subdivision, languages, geo_lat, geo_long) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	ins.tag = prepare(`INSERT INTO station_tags (tag, station_id) VALUES (?, ?)`)
	if err != nil {
		ins.close()
		return nil, fmt.Errorf("radio directory replace: prepare: %w", err)
	}
	return &ins, nil
}

func (ins *inserter) close() {
	for _, st := range []*sql.Stmt{ins.station, ins.tag} {
		if st != nil {
			st.Close()
		}
	}
	ins.station, ins.tag = nil, nil
}

func (ins *inserter) insert(ctx context.Context, st Station) error {
	r, err := ins.station.ExecContext(ctx, st.UUID, st.Name, catalog.SortKey(st.DisplayName()), st.StreamURL,
		st.Homepage, st.Favicon, strings.Join(st.Tags, ","), st.Country, st.Subdivision,
		strings.Join(st.Languages, ","), st.Lat, st.Long)
	if err != nil {
		return fmt.Errorf("radio directory replace: store %s: %w", st.UUID, err)
	}
	id, err := r.LastInsertId()
	if err != nil {
		return err
	}
	for _, tag := range st.Tags {
		if _, err := ins.tag.ExecContext(ctx, tag, id); err != nil {
			return fmt.Errorf("radio directory replace: tag %s: %w", st.UUID, err)
		}
	}
	return nil
}

// exportRow is one station object of the export. Every field but the UUID
// may be missing or null; the measured export had blank names, countries
// and tags, and null subdivisions, languages and coordinates. Unknown keys
// are ignored. A field of the wrong JSON type rejects the export.
type exportRow struct {
	UUID        *string  `json:"stationuuid"`
	Name        *string  `json:"name"`
	Stream      *string  `json:"url_stream"`
	Homepage    *string  `json:"url_homepage"`
	Favicon     *string  `json:"url_favicon"`
	Tags        *string  `json:"tags"`
	Country     *string  `json:"iso_3166_1"`
	Subdivision *string  `json:"iso_3166_2"`
	Languages   *string  `json:"iso_639"`
	Lat         *float64 `json:"geo_lat"`
	Long        *float64 `json:"geo_long"`
}

// Field bounds. The measured export's longest values were a 399-character
// name, a 932-byte stream URL, a 1,514-byte homepage and 891 bytes of tags;
// favicons ran to 7,795 bytes (inline data, which is not kept).
const (
	maxName     = 512 // runes
	maxURL      = 4096
	maxTags     = 64
	maxTagLen   = 100
	maxLangs    = 16
	maxLangLen  = 16
	maxCodeLen  = 8
	maxUUIDDesc = 64
)

// station validates and normalizes one export object, the n-th. ok is false
// when it has no usable stream URL, so it is skipped; an invalid UUID
// rejects the export.
func (e exportRow) station(n int) (st Station, ok bool, err error) {
	if e.UUID == nil {
		return Station{}, false, reject("station %d has no UUID", n)
	}
	u, valid := canonicalUUID(*e.UUID)
	if !valid {
		return Station{}, false, reject("station %d has invalid UUID %q", n, truncateUTF8(*e.UUID, maxUUIDDesc))
	}
	st.UUID = u
	stream, ok := httpURL(str(e.Stream))
	if !ok {
		return st, false, nil
	}
	st.StreamURL = stream
	st.Homepage, _ = httpURL(str(e.Homepage))
	st.Favicon, _ = httpURL(str(e.Favicon))
	st.Name = truncateRunes(cleanText(str(e.Name)), maxName)
	st.Tags = splitList(str(e.Tags), maxTags, maxTagLen)
	if c := strings.ToUpper(strings.TrimSpace(str(e.Country))); isCountryCode(c) {
		st.Country = c
	}
	if sub := strings.ToUpper(strings.TrimSpace(str(e.Subdivision))); len(sub) <= maxCodeLen && isCode(sub) {
		st.Subdivision = sub
	}
	st.Languages = splitList(str(e.Languages), maxLangs, maxLangLen)
	if e.Lat != nil && e.Long != nil && *e.Lat >= -90 && *e.Lat <= 90 && *e.Long >= -180 && *e.Long <= 180 {
		st.Lat, st.Long = e.Lat, e.Long
	}
	return st, true, nil
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// canonicalUUID accepts the 8-4-4-4-12 hex form and returns it lower-cased.
func canonicalUUID(s string) (string, bool) {
	if len(s) != 36 {
		return "", false
	}
	b := []byte(strings.ToLower(s))
	for i, c := range b {
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return "", false
			}
		default:
			if !('0' <= c && c <= '9' || 'a' <= c && c <= 'f') {
				return "", false
			}
		}
	}
	return string(b), true
}

// httpURL returns s trimmed if it is a bounded absolute HTTP or HTTPS URL
// with a host.
func httpURL(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > maxURL {
		return "", false
	}
	u, err := url.Parse(s)
	if err != nil || u.Hostname() == "" || strings.ContainsAny(s, " \t") {
		return "", false
	}
	if scheme := strings.ToLower(u.Scheme); scheme != "http" && scheme != "https" {
		return "", false
	}
	return s, true
}

func isCountryCode(s string) bool {
	return len(s) == 2 && s[0] >= 'A' && s[0] <= 'Z' && s[1] >= 'A' && s[1] <= 'Z'
}

func isCode(s string) bool {
	for _, c := range []byte(s) {
		if !(c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}

// splitList splits a comma-separated list into its distinct, cleaned,
// lower-case entries in order, dropping over-long ones and ones without a
// letter or digit (so no entry can be Unclassified), and keeping at most
// limit.
func splitList(s string, limit, maxLen int) []string {
	var out []string
	for part := range strings.SplitSeq(s, ",") {
		v := strings.ToLower(cleanText(part))
		if len(v) > maxLen || !strings.ContainsFunc(v, isWordRune) || contains(out, v) {
			continue
		}
		out = append(out, v)
		if len(out) == limit {
			break
		}
	}
	return out
}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

// cleanText drops control and bidirectional-formatting characters, which a
// terminal would interpret, collapses whitespace, and trims the result.
func cleanText(s string) string {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "")
	}
	var b strings.Builder
	space := false
	for _, r := range s {
		switch {
		case unicode.IsSpace(r):
			space = b.Len() > 0
			continue
		case unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r):
			continue
		}
		if space {
			b.WriteByte(' ')
			space = false
		}
		b.WriteRune(r)
	}
	return b.String()
}

func truncateRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return strings.TrimSpace(string([]rune(s)[:n]))
}

// truncateUTF8 cuts s to at most n bytes without splitting a character.
func truncateUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// decodeExport streams the gzip-compressed JSON array from r, calling fn
// for each station object in order, and returns the SHA-256 of the
// compressed input. It reads the gzip stream to its end, so a truncated or
// corrupted file fails its checksum, and rejects input past the Store's
// compressed or decoded bounds and anything after the array.
func decodeExport(r io.Reader, opts Options, fn func(exportRow) error) (string, error) {
	h := sha256.New()
	compressed := newBounded(io.TeeReader(r, h), opts.MaxCompressed, "compressed export")
	zr, err := gzip.NewReader(compressed)
	if err != nil {
		return "", wrapDecode(err, compressed)
	}
	defer zr.Close()
	decoded := newBounded(zr, opts.MaxDecoded, "decoded export")
	dec := json.NewDecoder(decoded)
	if tok, err := dec.Token(); err != nil {
		return "", wrapDecode(err, compressed, decoded)
	} else if tok != json.Delim('[') {
		return "", reject("export is not a JSON array")
	}
	for n := 1; dec.More(); n++ {
		var e exportRow
		if err := dec.Decode(&e); err != nil {
			return "", wrapDecode(fmt.Errorf("station %d: %w", n, err), compressed, decoded)
		}
		if err := fn(e); err != nil {
			return "", err
		}
	}
	if _, err := dec.Token(); err != nil {
		return "", wrapDecode(err, compressed, decoded)
	}
	// Only whitespace may follow the array, and reading it to EOF makes gzip
	// verify its checksum and length.
	rest := io.MultiReader(dec.Buffered(), decoded)
	if err := onlyWhitespace(rest); err != nil {
		return "", wrapDecode(err, compressed, decoded)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func onlyWhitespace(r io.Reader) error {
	buf := make([]byte, 32<<10)
	for {
		n, err := r.Read(buf)
		for _, c := range buf[:n] {
			if c != ' ' && c != '\t' && c != '\n' && c != '\r' {
				return errors.New("data after the station array")
			}
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// wrapDecode classifies a decoding failure. A bound exceeded, a truncated
// or corrupt gzip stream, or malformed JSON rejects the export; a failure of
// the input reader itself is returned as such.
func wrapDecode(err error, input *boundedReader, decoded ...*boundedReader) error {
	for _, b := range append([]*boundedReader{input}, decoded...) {
		if b.exceeded {
			return reject("%s larger than %d bytes", b.what, b.max)
		}
	}
	if input.readErr != nil && !errors.Is(input.readErr, io.EOF) {
		return fmt.Errorf("radio directory: read export: %w", input.readErr)
	}
	return fmt.Errorf("%w: %v", ErrRejected, err)
}

// boundedReader fails, rather than truncating, once more than max bytes
// are read, and remembers why reading stopped.
type boundedReader struct {
	r        io.Reader
	left     int64
	max      int64
	what     string
	exceeded bool
	readErr  error
}

func newBounded(r io.Reader, max int64, what string) *boundedReader {
	return &boundedReader{r: r, left: max, max: max, what: what}
}

func (b *boundedReader) Read(p []byte) (int, error) {
	if b.exceeded {
		return 0, errBound
	}
	if int64(len(p)) > b.left+1 {
		p = p[:b.left+1]
	}
	n, err := b.r.Read(p)
	b.left -= int64(n)
	if b.left < 0 {
		b.exceeded = true
		return n, errBound
	}
	if err != nil {
		b.readErr = err
	}
	return n, err
}

var errBound = errors.New("size bound exceeded")
