package directory

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// row is one export object as the Radio Browser backup writes it. Fields
// left nil are omitted, so tests can exercise missing keys.
type row map[string]any

func station(uuid, name string) row {
	return row{
		"stationuuid": uuid, "name": name,
		"url_stream":   "https://stream.example/" + uuid,
		"url_homepage": "https://home.example/" + uuid,
		"url_favicon":  "", "tags": "", "iso_3166_1": "DE", "iso_3166_2": nil,
		"iso_639": nil, "geo_lat": nil, "geo_long": nil,
	}
}

// uuidN is a valid, distinct station UUID for n.
func uuidN(n int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012x", n) }

// stations is n synthetic stations named "Station 0001"….
func stations(n int) []row {
	out := make([]row, n)
	for i := range out {
		out[i] = station(uuidN(i+1), fmt.Sprintf("Station %04d", i+1))
	}
	return out
}

func gz(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return gzBytes(t, raw)
}

func gzBytes(t *testing.T, raw []byte) []byte {
	t.Helper()
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	if _, err := w.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// testOptions accept small synthetic exports.
func testOptions() Options {
	return Options{MinStations: 3, Now: func() time.Time { return time.UnixMilli(1_800_000_000_000) }}
}

func openTemp(t *testing.T, opts Options) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "state", "radio-directory.db")
	s, err := Open(context.Background(), path, opts)
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s, path
}

func replace(t *testing.T, s *Store, rows []row, src Source) Result {
	t.Helper()
	res, err := s.Replace(context.Background(), bytes.NewReader(gz(t, rows)), src)
	if err != nil {
		t.Fatalf("Replace() error = %v", err)
	}
	return res
}

func names(p Page) []string {
	out := make([]string, len(p.Stations))
	for i, st := range p.Stations {
		out[i] = st.DisplayName()
	}
	return out
}

func query(t *testing.T, s *Store, q Query) Page {
	t.Helper()
	p, err := s.Query(context.Background(), q)
	if err != nil {
		t.Fatalf("Query(%+v) error = %v", q, err)
	}
	return p
}

func TestRejectedReplacementKeepsLastKnownGood(t *testing.T) {
	s, _ := openTemp(t, testOptions())
	ctx := context.Background()
	good := replace(t, s, stations(5), Source{ETag: `"v1"`, LastModified: "Sun, 06 Dec 2026 02:29:12 GMT"})

	dup := stations(5)
	dup[4]["stationuuid"] = dup[0]["stationuuid"]
	_, err := s.Replace(ctx, bytes.NewReader(gz(t, dup)), Source{ETag: `"v2"`})
	if !errors.Is(err, ErrRejected) {
		t.Fatalf("Replace(duplicate UUID) error = %v, want ErrRejected", err)
	}

	p := query(t, s, Query{})
	if len(p.Stations) != 5 || p.Generation != good.Generation {
		t.Fatalf("after rejected replacement: %d stations, generation %d; want 5 from generation %d",
			len(p.Stations), p.Generation, good.Generation)
	}
	st, err := s.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.Validators.ETag != `"v1"` || st.Generation != good.Generation || st.Stations != 5 {
		t.Errorf("Status() = %+v, want the first generation's validators and count", st)
	}
	if st.Failure == "" || st.FailedAt.IsZero() {
		t.Errorf("Status() failure = %q at %v, want the rejection recorded", st.Failure, st.FailedAt)
	}
}

func TestReplacementRemovesAbsentStationsAndKeepsValidators(t *testing.T) {
	s, path := openTemp(t, testOptions())
	ctx := context.Background()
	replace(t, s, stations(5), Source{ETag: `"v1"`})

	next := stations(6)[1:] // drops station 1, adds station 6
	res := replace(t, s, next, Source{URL: "https://backups.example/latest.json.gz",
		ETag: `"v2"`, LastModified: "Mon, 07 Dec 2026 02:29:12 GMT"})
	if res.Generation != 2 || res.Stations != 5 || res.Added != 1 || res.Removed != 1 {
		t.Errorf("Replace() = %+v, want generation 2, 5 stations, 1 added, 1 removed", res)
	}
	if _, ok, err := s.Station(ctx, uuidN(1)); ok || err != nil {
		t.Errorf("Station(removed) = found %v, %v; want absent", ok, err)
	}
	if st, ok, err := s.Station(ctx, strings.ToUpper(uuidN(6))); !ok || err != nil || st.Name != "Station 0006" {
		t.Errorf("Station(added, upper case) = %+v, %v, %v", st, ok, err)
	}

	// The generation, validators and freshness survive reopening.
	s.Close()
	s2, err := Open(ctx, path, testOptions())
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	st, err := s2.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	now := testOptions().Now()
	want := Status{Generation: 2, Stations: 5, ImportedAt: now, CheckedAt: now,
		Validators: Validators{ETag: `"v2"`, LastModified: "Mon, 07 Dec 2026 02:29:12 GMT"},
		SourceURL:  "https://backups.example/latest.json.gz", SHA256: st.SHA256, Seed: st.Seed}
	if !reflect.DeepEqual(st, want) || len(st.SHA256) != 64 {
		t.Errorf("Status() after reopen = %+v, want %+v", st, want)
	}
}

func TestRejectedExportsLeaveDirectoryUnchanged(t *testing.T) {
	full := gz(t, stations(8))
	tests := []struct {
		name string
		data []byte
		opts func(*Options)
	}{
		{"truncated gzip", full[:len(full)-12], nil},
		{"corrupt checksum", corruptCRC(full), nil},
		{"not gzip", []byte(`[{"stationuuid":"x"}]`), nil},
		{"not an array", gz(t, map[string]any{"stations": stations(8)}), nil},
		{"trailing data", gzBytes(t, append(mustJSON(t, stations(8)), []byte(" []")...)), nil},
		{"wrong field type", gz(t, append(stations(7), row{"stationuuid": uuidN(99), "url_stream": "https://x.example/", "tags": 5})), nil},
		{"missing uuid", gz(t, append(stations(7), row{"name": "No ID", "url_stream": "https://x.example/"})), nil},
		{"invalid uuid", gz(t, append(stations(7), station("9605d694-0601-11e8-ae97", "Short"))), nil},
		{"below minimum", gz(t, stations(2)), nil},
		{"sharp shrink", gz(t, stations(5)), nil}, // 8 → 5 is 37.5% fewer
		{"too many skipped", gz(t, withStream(stations(8), 0, "rtsp://x.example/")), nil},
		{"decoded too large", full, func(o *Options) { o.MaxDecoded = 1000 }},
		{"compressed too large", full, func(o *Options) { o.MaxCompressed = 100 }},
		{"too many stations", full, func(o *Options) { o.MaxStations = 7 }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts := testOptions()
			s, _ := openTemp(t, opts)
			ctx := context.Background()
			replace(t, s, stations(8), Source{ETag: `"good"`})
			if tt.opts != nil {
				tt.opts(&s.opts)
			}
			_, err := s.Replace(ctx, bytes.NewReader(tt.data), Source{ETag: `"bad"`})
			if !errors.Is(err, ErrRejected) {
				t.Fatalf("Replace() error = %v, want ErrRejected", err)
			}
			p := query(t, s, Query{})
			st, _ := s.Status(ctx)
			if len(p.Stations) != 8 || p.Generation != 1 || st.Validators.ETag != `"good"` || st.Failure == "" {
				t.Errorf("after rejection: %d stations, generation %d, status %+v; want the good generation and a recorded failure",
					len(p.Stations), p.Generation, st)
			}
		})
	}
}

// corruptCRC flips a bit of the gzip footer's CRC-32: the JSON decodes
// completely, so only the checksum shows the damage.
func corruptCRC(data []byte) []byte {
	out := bytes.Clone(data)
	out[len(out)-8] ^= 1
	return out
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func withStream(rows []row, i int, stream string) []row {
	rows[i]["url_stream"] = stream
	return rows
}

// errReader fails after its data, as a dropped download would.
type errReader struct {
	r   io.Reader
	err error
}

func (e errReader) Read(p []byte) (int, error) {
	n, err := e.r.Read(p)
	if err == io.EOF {
		return n, e.err
	}
	return n, err
}

func TestInputReadFailureIsNotARejection(t *testing.T) {
	s, _ := openTemp(t, testOptions())
	replace(t, s, stations(4), Source{})
	data := gz(t, stations(4))
	broken := errReader{r: bytes.NewReader(data[:len(data)/2]), err: errors.New("connection reset")}
	_, err := s.Replace(context.Background(), broken, Source{})
	if err == nil || errors.Is(err, ErrRejected) || !strings.Contains(err.Error(), "connection reset") {
		t.Fatalf("Replace(failing reader) error = %v, want the read error, not a rejection", err)
	}
	if p := query(t, s, Query{}); len(p.Stations) != 4 {
		t.Errorf("after read failure: %d stations, want 4", len(p.Stations))
	}
}

func TestMissingAndUnusableFieldsAreTolerated(t *testing.T) {
	s, _ := openTemp(t, testOptions())
	ctx := context.Background()
	rows := stations(200)
	rows[0] = row{"stationuuid": uuidN(1), "url_stream": "https://nameless.example/live", // keys missing
		"url_homepage": "http://www.home.example/"}
	rows[1]["name"], rows[1]["iso_3166_1"], rows[1]["tags"] = "  \x1b[31mRed\u202e  FM\n", "", " Jazz,jazz, ,-,Smooth Jazz "
	rows[2]["url_favicon"], rows[2]["geo_lat"], rows[2]["geo_long"] = "data:image/png;base64,AAAA", 999.0, 10.0
	rows[3]["iso_3166_1"], rows[3]["iso_639"], rows[3]["iso_3166_2"] = "de", "EN,de", "de-by"
	rows[4]["url_stream"] = "not a url" // skipped: 1 of 200 is within the 1% allowance
	res := replace(t, s, rows, Source{})
	if res.Stations != 199 || res.Skipped != 1 {
		t.Fatalf("Replace() = %+v, want 199 stored and 1 skipped", res)
	}

	nameless, _, _ := s.Station(ctx, uuidN(1))
	if nameless.Name != "" || nameless.DisplayName() != "www.home.example" || nameless.Country != "" || nameless.Tags != nil {
		t.Errorf("nameless station = %+v (display %q)", nameless, nameless.DisplayName())
	}
	red, _, _ := s.Station(ctx, uuidN(2))
	if red.Name != "[31mRed FM" || !reflect.DeepEqual(red.Tags, []string{"jazz", "smooth jazz"}) {
		t.Errorf("cleaned station = name %q, tags %q", red.Name, red.Tags)
	}
	third, _, _ := s.Station(ctx, uuidN(3))
	if third.Favicon != "" || third.Lat != nil || third.Long != nil {
		t.Errorf("unusable favicon and coordinates kept: %+v", third)
	}
	fourth, _, _ := s.Station(ctx, uuidN(4))
	if fourth.Country != "DE" || fourth.Subdivision != "DE-BY" || !reflect.DeepEqual(fourth.Languages, []string{"en", "de"}) {
		t.Errorf("normalized codes = %q %q %q", fourth.Country, fourth.Subdivision, fourth.Languages)
	}
	if _, ok, _ := s.Station(ctx, uuidN(5)); ok {
		t.Error("station with an unusable stream URL was stored")
	}

	unclassified := query(t, s, Query{Country: Unclassified})
	if got := names(unclassified); !reflect.DeepEqual(got, []string{"[31mRed FM", "www.home.example"}) {
		t.Errorf("Query(country unclassified) = %q", got)
	}
	if got := names(query(t, s, Query{Text: "home"})); !reflect.DeepEqual(got, []string{"www.home.example"}) {
		t.Errorf("Query(text matching a derived display name) = %q", got)
	}
}

func TestReadersSeeOneGenerationDuringReplacement(t *testing.T) {
	s, _ := openTemp(t, testOptions())
	ctx := context.Background()
	replace(t, s, stations(6), Source{})
	first := query(t, s, Query{Limit: 2})

	// Stage a replacement that stalls mid-stream with its write transaction
	// open: readers keep the committed generation.
	data := gz(t, stations(7)[1:]) // drops station 1, adds station 7
	pr, pw := io.Pipe()
	done := make(chan error, 1)
	go func() {
		_, err := s.Replace(ctx, pr, Source{})
		done <- err
	}()
	if _, err := pw.Write(data[:len(data)/2]); err != nil {
		t.Fatal(err)
	}
	during := query(t, s, Query{})
	if during.Generation != 1 || len(during.Stations) != 6 || during.Stations[0].UUID != uuidN(1) {
		t.Errorf("query during replacement = generation %d, %q; want generation 1 unchanged", during.Generation, names(during))
	}
	if st, _ := s.Status(ctx); st.Generation != 1 {
		t.Errorf("Status() during replacement = generation %d, want 1", st.Generation)
	}
	if _, err := pw.Write(data[len(data)/2:]); err != nil {
		t.Fatal(err)
	}
	pw.Close()
	if err := <-done; err != nil {
		t.Fatalf("Replace() error = %v", err)
	}

	// A cursor from the replaced generation must restart, never mix pages.
	if _, err := s.Query(ctx, Query{Limit: 2, After: first.Next}); !errors.Is(err, ErrGenerationChanged) {
		t.Errorf("Query(old cursor) error = %v, want ErrGenerationChanged", err)
	}
	after := query(t, s, Query{})
	if after.Generation != 2 || len(after.Stations) != 6 || after.Stations[0].UUID != uuidN(2) {
		t.Errorf("query after replacement = generation %d, %q", after.Generation, names(after))
	}
}

func TestPagingIsDeterministicAndBounded(t *testing.T) {
	s, _ := openTemp(t, testOptions())
	rows := []row{
		station(uuidN(1), "Zebra Radio"), station(uuidN(2), "the Beat"), station(uuidN(3), "Ålesund FM"),
		station(uuidN(4), "alpha"), station(uuidN(5), "Alpha"), station(uuidN(6), "...Beta"),
		station(uuidN(7), ""),
	}
	rows[6]["url_homepage"] = "https://midway.example/"
	replace(t, s, rows, Source{})

	var got []string
	q := Query{Limit: 2}
	for pages := 0; ; pages++ {
		p := query(t, s, q)
		if len(p.Stations) > 2 || pages > 4 {
			t.Fatalf("page %d has %d stations", pages, len(p.Stations))
		}
		got = append(got, names(p)...)
		if p.Next == "" {
			break
		}
		q.After = p.Next
	}
	// Case and accents fold, leading punctuation is ignored, ties break by
	// UUID, and a nameless station sorts by its derived display name.
	want := []string{"Ålesund FM", "alpha", "Alpha", "...Beta", "midway.example", "the Beat", "Zebra Radio"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("paged A–Z = %q, want %q", got, want)
	}

	if p := query(t, s, Query{Limit: 10_000}); len(p.Stations) != 7 {
		t.Errorf("oversized limit returned %d", len(p.Stations))
	}
	first := query(t, s, Query{Limit: 2})
	if _, err := s.Query(context.Background(), Query{Limit: 2, Country: "FR", After: first.Next}); !errors.Is(err, ErrBadCursor) {
		t.Errorf("cursor reused for another query: error = %v, want ErrBadCursor", err)
	}
	if _, err := s.Query(context.Background(), Query{After: "not-a-cursor"}); !errors.Is(err, ErrBadCursor) {
		t.Errorf("malformed cursor: error = %v, want ErrBadCursor", err)
	}
}

func TestSearchAndFilters(t *testing.T) {
	s, _ := openTemp(t, testOptions())
	rows := []row{
		station(uuidN(1), "Dvořák Classics"), station(uuidN(2), "Smooth Jazz Lounge"),
		station(uuidN(3), "Jazz FM"), station(uuidN(4), "Rock Antenne"), station(uuidN(5), "Classic Rock Jazz"),
	}
	rows[0]["tags"], rows[0]["iso_3166_1"] = "classical", "CZ"
	rows[1]["tags"], rows[1]["iso_3166_1"] = "jazz,smooth jazz", "US"
	rows[2]["tags"], rows[2]["iso_3166_1"] = "Jazz", "GB"
	rows[3]["tags"] = "rock,pop"
	rows[4]["tags"], rows[4]["iso_3166_1"] = "", "US"
	replace(t, s, rows, Source{})

	tests := []struct {
		q    Query
		want []string
	}{
		{Query{Text: "dvor"}, []string{"Dvořák Classics"}},       // prefix, accents folded
		{Query{Text: "jaz lou"}, []string{"Smooth Jazz Lounge"}}, // every word a prefix
		{Query{Text: "classical"}, []string{"Dvořák Classics"}},  // tags searched
		{Query{Text: `jazz" OR rock*`}, nil},                     // no FTS syntax passes through
		{Query{Text: "“…” -"}, nil},                              // no words, no match
		{Query{Text: "!?", Order: OrderRelevance}, nil},
		{Query{Text: "   "}, []string{"Classic Rock Jazz", "Dvořák Classics", "Jazz FM", "Rock Antenne", "Smooth Jazz Lounge"}}, // blank: no filter
		{Query{Tag: "JAZZ"}, []string{"Jazz FM", "Smooth Jazz Lounge"}},                                                         // exact tag, any case
		{Query{Tag: "smooth"}, nil},
		{Query{Tag: Unclassified}, []string{"Classic Rock Jazz"}},
		{Query{Country: "us"}, []string{"Classic Rock Jazz", "Smooth Jazz Lounge"}},
		{Query{Country: "US", Tag: "jazz"}, []string{"Smooth Jazz Lounge"}},
		{Query{Text: "jazz", Country: "US"}, []string{"Classic Rock Jazz", "Smooth Jazz Lounge"}},
	}
	for _, tt := range tests {
		if got := names(query(t, s, tt.q)); !reflect.DeepEqual(got, tt.want) && !(len(got) == 0 && len(tt.want) == 0) {
			t.Errorf("Query(%+v) = %q, want %q", tt.q, got, tt.want)
		}
	}

	// The closest name ranks first, and relevance pages continue from their
	// cursor in exactly the unpaged order.
	ranked := names(query(t, s, Query{Text: "jazz", Order: OrderRelevance}))
	if len(ranked) != 3 || ranked[0] != "Jazz FM" {
		t.Errorf("Query(jazz, relevance) = %q, want Jazz FM first of 3", ranked)
	}
	var paged []string
	q := Query{Text: "jazz", Order: OrderRelevance, Limit: 1}
	for {
		p := query(t, s, q)
		paged = append(paged, names(p)...)
		if p.Next == "" {
			break
		}
		q.After = p.Next
	}
	if !reflect.DeepEqual(paged, ranked) {
		t.Errorf("relevance pages = %q, want %q", paged, ranked)
	}

	countries, err := s.Countries(context.Background())
	if want := []Facet{{"CZ", 1}, {"DE", 1}, {"GB", 1}, {"US", 2}}; err != nil || !reflect.DeepEqual(countries, want) {
		t.Errorf("Countries() = %v, %v; want %v", countries, err, want)
	}
	tags, err := s.Tags(context.Background(), 2)
	if want := []Facet{{"jazz", 2}, {"classical", 1}}; err != nil || !reflect.DeepEqual(tags, want) {
		t.Errorf("Tags(2) = %v, %v; want %v", tags, err, want)
	}
}

func TestFreshnessState(t *testing.T) {
	clock := time.UnixMilli(1_800_000_000_000)
	opts := testOptions()
	opts.Now = func() time.Time { return clock }
	s, _ := openTemp(t, opts)
	ctx := context.Background()

	if err := s.MarkNotModified(ctx); err == nil {
		t.Error("MarkNotModified() before any import succeeded")
	}
	if p := query(t, s, Query{}); p.Generation != 0 || len(p.Stations) != 0 {
		t.Errorf("Query() before any import = %+v", p)
	}
	replace(t, s, stations(3), Source{ETag: `"e"`})

	clock = clock.Add(time.Hour)
	retry := clock.Add(30 * time.Minute)
	if err := s.RecordFailure(ctx, "HTTP 503\x1b]0;x\a", retry); err != nil {
		t.Fatal(err)
	}
	st, _ := s.Status(ctx)
	if st.Failure != "HTTP 503]0;x" || !st.FailedAt.Equal(clock) || !st.RetryAt.Equal(retry) || st.Generation != 1 {
		t.Errorf("Status() after failure = %+v", st)
	}

	clock = clock.Add(7 * 24 * time.Hour)
	if err := s.MarkNotModified(ctx); err != nil {
		t.Fatal(err)
	}
	st, _ = s.Status(ctx)
	imported := time.UnixMilli(1_800_000_000_000)
	if !st.CheckedAt.Equal(clock) || !st.ImportedAt.Equal(imported) || st.Failure != "" ||
		!st.FailedAt.IsZero() || !st.RetryAt.IsZero() || st.Validators.ETag != `"e"` || st.Generation != 1 {
		t.Errorf("Status() after not-modified = %+v; want a new check time on the same generation, failure cleared", st)
	}
}

func TestOpenRefusesNewerSchema(t *testing.T) {
	s, path := openTemp(t, testOptions())
	if _, err := s.wdb.Exec(`PRAGMA user_version = 99`); err != nil {
		t.Fatal(err)
	}
	s.Close()
	if _, err := Open(context.Background(), path, testOptions()); !errors.Is(err, ErrSchemaTooNew) {
		t.Errorf("Open(newer schema) error = %v, want ErrSchemaTooNew", err)
	}
}

// pageAll pages q to its end, at most limit stations a page.
func pageAll(t *testing.T, s *Store, q Query) []string {
	t.Helper()
	var got []string
	for pages := 0; ; pages++ {
		p := query(t, s, q)
		if len(p.Stations) > max(q.Limit, 1) || pages > 50 {
			t.Fatalf("page %d has %d stations", pages, len(p.Stations))
		}
		got = append(got, names(p)...)
		if p.Next == "" {
			return got
		}
		q.After = p.Next
	}
}

func TestNameDescendingKeepsLatinNamesFirst(t *testing.T) {
	s, _ := openTemp(t, testOptions())
	rows := []row{
		station(uuidN(1), "Zebra Radio"), station(uuidN(2), "Радио Арктика"), station(uuidN(3), "Ålesund FM"),
		station(uuidN(4), "alpha"), station(uuidN(5), "Alpha"), station(uuidN(6), "Ελληνικό FM"),
		station(uuidN(7), "東京 FM"), station(uuidN(8), "1LIVE"),
	}
	replace(t, s, rows, Source{})

	az := pageAll(t, s, Query{Limit: 3})
	wantAZ := []string{"1LIVE", "Ålesund FM", "alpha", "Alpha", "Zebra Radio", "Ελληνικό FM", "Радио Арктика", "東京 FM"}
	if !reflect.DeepEqual(az, wantAZ) {
		t.Fatalf("A–Z = %q, want %q", az, wantAZ)
	}
	// Z–A reverses the names within the Latin group and within the rest,
	// Latin names first, as the library's in-memory lists do (#297); every
	// page size crosses the group boundary differently.
	wantZA := []string{"Zebra Radio", "Alpha", "alpha", "Ålesund FM", "1LIVE", "東京 FM", "Радио Арктика", "Ελληνικό FM"}
	for _, limit := range []int{1, 2, 3, 5, 8, 9} {
		if za := pageAll(t, s, Query{Order: OrderNameDesc, Limit: limit}); !reflect.DeepEqual(za, wantZA) {
			t.Errorf("Z–A by %d = %q, want %q", limit, za, wantZA)
		}
	}
	if got := pageAll(t, s, Query{Order: OrderNameDesc, Text: "fm", Limit: 1}); !reflect.DeepEqual(got, []string{"Ålesund FM", "東京 FM", "Ελληνικό FM"}) {
		t.Errorf("Z–A search = %q", got)
	}

	first := query(t, s, Query{Order: OrderNameDesc, Limit: 2})
	if _, err := s.Query(context.Background(), Query{Limit: 2, After: first.Next}); !errors.Is(err, ErrBadCursor) {
		t.Errorf("Z–A cursor reused A–Z: error = %v, want ErrBadCursor", err)
	}
}
