// Package directory is ddsonic's persistent copy of the Radio Browser
// station directory: the full static export, kept in its own SQLite
// database apart from the catalog, radio favorites and custom stations.
//
// One Store owns one database file. Replace imports a complete export and
// swaps it in atomically, or rejects it and leaves the last good directory
// in place; Query, Station, Countries and Tags read whichever directory was
// last committed. Status, MarkNotModified and RecordFailure carry the
// freshness and validator state a synchronizer needs. The package performs
// no network access and runs no background work.
package directory

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite" // registers the "sqlite" driver
)

// schemaVersion is the database's PRAGMA user_version for this schema.
const schemaVersion = 3

// ErrSchemaTooNew means a newer ddsonic created the database.
var ErrSchemaTooNew = errors.New("radio directory database was created by a newer version")

// stateSchema is created once: directory_state is one row describing the
// committed generation and its synchronization state. failures counts the
// refreshes that failed since the last success; install_seed, random and
// positive, spreads this install's schedule (Jitter). held_at is the last
// time a valid export was held back as a contraction, and the shrink_
// columns are the pending contraction's evidence (Contraction).
const stateSchema = `
CREATE TABLE directory_state (
    id            INTEGER PRIMARY KEY CHECK (id = 1),
    generation    INTEGER NOT NULL DEFAULT 0,
    station_count INTEGER NOT NULL DEFAULT 0,
    imported_at   INTEGER NOT NULL DEFAULT 0,
    checked_at    INTEGER NOT NULL DEFAULT 0,
    etag          TEXT    NOT NULL DEFAULT '',
    last_modified TEXT    NOT NULL DEFAULT '',
    source_url    TEXT    NOT NULL DEFAULT '',
    source_sha256 TEXT    NOT NULL DEFAULT '',
    failed_at     INTEGER NOT NULL DEFAULT 0,
    failure       TEXT    NOT NULL DEFAULT '',
    retry_at      INTEGER NOT NULL DEFAULT 0,
    failures      INTEGER NOT NULL DEFAULT 0,
    install_seed  INTEGER NOT NULL DEFAULT 0,
    held_at         INTEGER NOT NULL DEFAULT 0,
    shrink_stations INTEGER NOT NULL DEFAULT 0,
    shrink_first_at INTEGER NOT NULL DEFAULT 0,
    shrink_seen_at  INTEGER NOT NULL DEFAULT 0,
    shrink_cycles   INTEGER NOT NULL DEFAULT 0
);
INSERT INTO directory_state (id, install_seed) VALUES (1, 1 + (random() & 9223372036854775806));
`

// migrateV1 adds version 2's schedule state to a version 1 database (the
// first candidate's, never released), keeping its generation.
const migrateV1 = `
ALTER TABLE directory_state ADD COLUMN failures INTEGER NOT NULL DEFAULT 0;
ALTER TABLE directory_state ADD COLUMN install_seed INTEGER NOT NULL DEFAULT 0;
UPDATE directory_state SET install_seed = 1 + (random() & 9223372036854775806);
`

// migrateV2 adds version 3's contraction state to a version 2 database,
// keeping its generation and schedule; nothing is pending after it.
const migrateV2 = `
ALTER TABLE directory_state ADD COLUMN held_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE directory_state ADD COLUMN shrink_stations INTEGER NOT NULL DEFAULT 0;
ALTER TABLE directory_state ADD COLUMN shrink_first_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE directory_state ADD COLUMN shrink_seen_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE directory_state ADD COLUMN shrink_cycles INTEGER NOT NULL DEFAULT 0;
`

// clearContraction is the SET clause that drops a pending contraction.
const clearContraction = `shrink_stations = 0, shrink_first_at = 0, shrink_seen_at = 0, shrink_cycles = 0`

// A generation is the committed result of one successful Replace. Replace
// stages the next one inside a single write transaction: it drops the data
// tables, recreates them with dataTables, loads the export, then builds
// dataIndexes and validates before committing. Readers keep the previous
// generation until the commit, and a crash rolls the whole stage back.
//
// id is assigned afresh by each import; uuid is the station's identity.
// sort_name is catalog.SortKey of the display name; tags and languages are
// normalized and comma-joined, empty when the export gave none.
const dataTables = `
DROP TABLE IF EXISTS stations_fts;
DROP TABLE IF EXISTS station_tags;
DROP TABLE IF EXISTS stations;
CREATE TABLE stations (
    id           INTEGER PRIMARY KEY,
    uuid         TEXT NOT NULL,
    name         TEXT NOT NULL,
    sort_name    TEXT NOT NULL,
    url_stream   TEXT NOT NULL,
    url_homepage TEXT NOT NULL,
    url_favicon  TEXT NOT NULL,
    tags         TEXT NOT NULL,
    country      TEXT NOT NULL,
    subdivision  TEXT NOT NULL,
    languages    TEXT NOT NULL,
    geo_lat      REAL,
    geo_long     REAL
);
CREATE TABLE station_tags (
    tag        TEXT    NOT NULL,
    station_id INTEGER NOT NULL
);
`

// dataIndexes are built in bulk once a generation is loaded. The search
// index reads the stations table (external content, rowid = stations.id)
// with the catalog search's tokenizer, so directory search folds case and
// accents the same way; sort_name is the display name for this purpose.
const dataIndexes = `
CREATE UNIQUE INDEX stations_uuid    ON stations (uuid);
CREATE INDEX        stations_name    ON stations (sort_name, uuid);
CREATE INDEX        stations_country ON stations (country, sort_name, uuid);
CREATE UNIQUE INDEX station_tags_tag ON station_tags (tag, station_id);
CREATE VIRTUAL TABLE stations_fts USING fts5(
    sort_name, tags,
    content = 'stations', content_rowid = 'id',
    tokenize = 'unicode61 remove_diacritics 2', prefix = '2 3'
);
INSERT INTO stations_fts (stations_fts, rank) VALUES ('rank', 'bm25(10.0, 2.0)');
INSERT INTO stations_fts (stations_fts) VALUES ('rebuild');
`

// Read and write handles mirror the catalog's: WAL lets queries run while a
// replacement is staged, and the single writer connection takes the write
// lock when its transaction begins.
const (
	baseParams       = "_journal_mode=WAL&_foreign_keys=on&_synchronous=NORMAL"
	readBusyTimeout  = 5000
	writeBusyTimeout = 60000
)

// Default import guards. The measured export (December 2026) held 70,289
// stations in 6.18 MiB compressed and 26.35 MiB decoded.
const (
	DefaultMinStations      = 20_000
	DefaultMaxShrinkPercent = 25
	DefaultMaxStations      = 1_000_000
	DefaultMaxCompressed    = 64 << 20
	DefaultMaxDecoded       = 128 << 20
)

// Options tune a Store. Zero fields take the defaults above.
type Options struct {
	// MinStations rejects an export with fewer accepted stations.
	MinStations int
	// MaxShrinkPercent rejects an export that accepts more than this
	// percentage fewer stations than the current generation holds.
	MaxShrinkPercent int
	// MaxStations rejects an export with more station objects.
	MaxStations int
	// MaxCompressed and MaxDecoded bound the gzip input and the JSON it
	// decodes to, in bytes.
	MaxCompressed, MaxDecoded int64
	// Now is the clock; time.Now when nil.
	Now func() time.Time
}

func (o Options) withDefaults() Options {
	if o.MinStations <= 0 {
		o.MinStations = DefaultMinStations
	}
	if o.MaxShrinkPercent <= 0 {
		o.MaxShrinkPercent = DefaultMaxShrinkPercent
	}
	if o.MaxStations <= 0 {
		o.MaxStations = DefaultMaxStations
	}
	if o.MaxCompressed <= 0 {
		o.MaxCompressed = DefaultMaxCompressed
	}
	if o.MaxDecoded <= 0 {
		o.MaxDecoded = DefaultMaxDecoded
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return o
}

// Store is the persistent directory. Its methods are safe for concurrent
// use; replacements and state updates are serialized.
type Store struct {
	db   *sql.DB // reads
	wdb  *sql.DB // writes; one connection
	opts Options
	mu   sync.Mutex // serializes writers in this process
}

// Open opens, creating if needed, the directory database at path.
func Open(ctx context.Context, path string, opts Options) (*Store, error) {
	if strings.ContainsAny(path, "?#") {
		return nil, fmt.Errorf("radio directory path %q: must not contain ? or #", path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("create radio directory folder: %w", err)
	}
	if err := securePrivateFiles(path); err != nil {
		return nil, err
	}
	dsn := path + "?" + baseParams + "&_busy_timeout="
	wdb, err := sql.Open("sqlite", dsn+strconv.Itoa(writeBusyTimeout)+"&_txlock=immediate")
	if err != nil {
		return nil, fmt.Errorf("open radio directory %s: %w", path, err)
	}
	wdb.SetMaxOpenConns(1)
	if err := initSchema(ctx, wdb); err != nil {
		wdb.Close()
		return nil, err
	}
	db, err := sql.Open("sqlite", dsn+strconv.Itoa(readBusyTimeout))
	if err != nil {
		wdb.Close()
		return nil, fmt.Errorf("open radio directory %s: %w", path, err)
	}
	return &Store{db: db, wdb: wdb, opts: opts.withDefaults()}, nil
}

// securePrivateFiles creates the database private to the user and makes an
// existing one and its WAL files private too.
func securePrivateFiles(path string) error {
	f, err := os.OpenFile(path, os.O_RDONLY|os.O_CREATE, 0o600)
	if err != nil {
		return fmt.Errorf("create radio directory %s: %w", path, err)
	}
	f.Close()
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		if err := os.Chmod(p, 0o600); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("secure radio directory file: %w", err)
		}
	}
	return nil
}

// initSchema creates the schema in a new database, under the write lock so
// two processes opening one new file cannot both create it.
func initSchema(ctx context.Context, wdb *sql.DB) error {
	tx, err := wdb.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("radio directory schema: begin: %w", err)
	}
	defer tx.Rollback()
	var version int
	if err := tx.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&version); err != nil {
		return fmt.Errorf("radio directory schema: %w", err)
	}
	switch {
	case version == schemaVersion:
		return nil
	case version > schemaVersion:
		return fmt.Errorf("%w (database v%d, supported v%d)", ErrSchemaTooNew, version, schemaVersion)
	case version == 1 || version == 2:
		if version == 1 {
			if _, err := tx.ExecContext(ctx, migrateV1); err != nil {
				return fmt.Errorf("radio directory schema: migrate v1: %w", err)
			}
		}
		if _, err := tx.ExecContext(ctx, migrateV2); err != nil {
			return fmt.Errorf("radio directory schema: migrate v2: %w", err)
		}
	case version != 0:
		return fmt.Errorf("radio directory schema: unknown version %d", version)
	default:
		for _, q := range []string{stateSchema, dataTables, dataIndexes} {
			if _, err := tx.ExecContext(ctx, q); err != nil {
				return fmt.Errorf("radio directory schema: %w", err)
			}
		}
	}
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d`, schemaVersion)); err != nil {
		return fmt.Errorf("radio directory schema: %w", err)
	}
	return tx.Commit()
}

// Close closes the database.
func (s *Store) Close() error { return errors.Join(s.db.Close(), s.wdb.Close()) }

// Validators are the HTTP cache validators of the export a generation was
// imported from, for a conditional request.
type Validators struct {
	ETag         string
	LastModified string
}

// Status is the committed generation and its synchronization state.
// Generation is 0 and Stations 0 before the first successful import.
type Status struct {
	Generation int64
	Stations   int
	// ImportedAt is when the generation was committed; CheckedAt is the last
	// time the source confirmed it current (an import or a not-modified
	// response), so CheckedAt is never before ImportedAt.
	ImportedAt, CheckedAt time.Time
	Validators            Validators
	SourceURL             string
	SHA256                string // of the compressed export
	// FailedAt and Failure describe the most recent failed refresh, cleared
	// by the next success. RetryAt, when set, is the earliest time the
	// source asked to be contacted again.
	FailedAt time.Time
	Failure  string
	RetryAt  time.Time
	// Failures counts the refreshes that failed since the last success.
	Failures int
	// Seed is a positive number chosen when the database was created, for
	// this install's schedule offset (Jitter).
	Seed int64
	// HeldAt is the last time a check downloaded a valid export and held it
	// back as a contraction; the schedule counts it as a check (NextAttempt).
	HeldAt time.Time
	// Contraction is the pending contraction's evidence; zero when none.
	Contraction Contraction
}

// Contraction is the evidence for a sharply smaller export: one that passed
// every check but accepted more than MaxShrinkPercent fewer stations than the
// committed generation. Such an export is held back, keeping the last good
// directory, and committed only once ContractionCycles distinct scheduled
// checks have seen a comparable one (see Store.Replace).
type Contraction struct {
	// Stations is the first counted export's accepted stations, against
	// which later ones are compared.
	Stations int
	// FirstAt and SeenAt are when the first and the latest counted exports
	// were checked.
	FirstAt, SeenAt time.Time
	// Cycles counts the scheduled checks that saw it.
	Cycles int
}

// Status reports the committed generation and synchronization state.
func (s *Store) Status(ctx context.Context) (Status, error) {
	var st Status
	var imported, checked, failed, retry, held, first, seen int64
	err := s.db.QueryRowContext(ctx, `SELECT generation, station_count, imported_at, checked_at,
			etag, last_modified, source_url, source_sha256, failed_at, failure, retry_at,
			failures, install_seed, held_at, shrink_stations, shrink_first_at, shrink_seen_at, shrink_cycles
		FROM directory_state WHERE id = 1`).Scan(&st.Generation, &st.Stations, &imported, &checked,
		&st.Validators.ETag, &st.Validators.LastModified, &st.SourceURL, &st.SHA256,
		&failed, &st.Failure, &retry, &st.Failures, &st.Seed,
		&held, &st.Contraction.Stations, &first, &seen, &st.Contraction.Cycles)
	if err != nil {
		return Status{}, fmt.Errorf("radio directory status: %w", err)
	}
	st.ImportedAt, st.CheckedAt = millis(imported), millis(checked)
	st.FailedAt, st.RetryAt = millis(failed), millis(retry)
	st.HeldAt = millis(held)
	st.Contraction.FirstAt, st.Contraction.SeenAt = millis(first), millis(seen)
	return st, nil
}

// MarkNotModified records that the source confirmed the committed
// generation current, as after an HTTP 304, without rewriting it. It clears
// any recorded failure and the failure count, and a pending contraction,
// which the source no longer stands by.
func (s *Store) MarkNotModified(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.wdb.ExecContext(ctx, `UPDATE directory_state
		SET checked_at = ?, failed_at = 0, failure = '', retry_at = 0, failures = 0, `+clearContraction+`
		WHERE id = 1 AND generation > 0`, s.opts.Now().UnixMilli())
	if err != nil {
		return fmt.Errorf("radio directory: record check: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("radio directory: not modified, but no generation is committed")
	}
	return nil
}

// maxFailure bounds a stored failure reason.
const maxFailure = 500

// RecordFailure records a failed refresh that never reached Replace, such
// as a transport error, and counts it in Status.Failures. retryAt, if not
// zero, is the earliest time the source should be contacted again. The
// committed generation and a pending contraction are unchanged: a failure
// says nothing about the export.
func (s *Store) RecordFailure(ctx context.Context, reason string, retryAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.recordFailure(ctx, reason, retryAt, false)
}

// recordFailure records a failure; reset also clears a pending contraction,
// as a rejected export does.
func (s *Store) recordFailure(ctx context.Context, reason string, retryAt time.Time, reset bool) error {
	reason = cleanText(reason)
	if len(reason) > maxFailure {
		reason = truncateUTF8(reason, maxFailure)
	}
	var retry int64
	if !retryAt.IsZero() {
		retry = retryAt.UnixMilli()
	}
	q := `UPDATE directory_state SET failed_at = ?, failure = ?, retry_at = ?, failures = failures + 1`
	if reset {
		q += `, ` + clearContraction
	}
	if _, err := s.wdb.ExecContext(ctx, q+` WHERE id = 1`, s.opts.Now().UnixMilli(), reason, retry); err != nil {
		return fmt.Errorf("radio directory: record failure: %w", err)
	}
	return nil
}

func millis(ms int64) time.Time {
	if ms == 0 {
		return time.Time{}
	}
	return time.UnixMilli(ms)
}
