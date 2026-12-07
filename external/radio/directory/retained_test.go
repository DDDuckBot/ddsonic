package directory

import (
	"context"
	"os"
	"testing"
	"time"
)

// retainedSHA256 identifies the export retained from the December 2026
// verification (Ducklab Report 9d956375fc7c): 70,289 stations.
const retainedSHA256 = "4426121c8a91ed01bbcdda0969308211f6d51d45dcf001b4711d3d0f9523e105"

// TestRetainedExport imports the retained production export when
// DDSONIC_RADIO_EXPORT names it. It is not in the repository; the test
// skips without it and refuses any other file.
func TestRetainedExport(t *testing.T) {
	path := os.Getenv("DDSONIC_RADIO_EXPORT")
	if path == "" {
		t.Skip("DDSONIC_RADIO_EXPORT is not set")
	}
	ctx := context.Background()
	s, dbPath := openTemp(t, Options{})
	importFile := func() (Result, time.Duration) {
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		start := time.Now()
		res, err := s.Replace(ctx, f, Source{URL: "https://backups.radio-browser.info/radiobrowser_stations_latest.json.gz",
			ETag: `"6b14c878-62cda3"`, LastModified: "Sun, 06 Dec 2026 02:29:12 GMT"})
		if err != nil {
			t.Fatalf("Replace(retained export) error = %v", err)
		}
		return res, time.Since(start)
	}

	first, took := importFile()
	st, err := s.Status(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if st.SHA256 != retainedSHA256 {
		t.Fatalf("export SHA-256 = %s, want the retained export %s", st.SHA256, retainedSHA256)
	}
	if first.Stations != 70_289 || first.Skipped != 0 || first.Added != 70_289 {
		t.Errorf("first import = %+v, want all 70,289 stations accepted", first)
	}
	t.Logf("first import %v: %+v", took, first)

	again, took := importFile()
	if again.Stations != 70_289 || again.Added != 0 || again.Removed != 0 || again.Generation != 2 {
		t.Errorf("same-export replacement = %+v, want generation 2 with nothing added or removed", again)
	}
	t.Logf("replacement %v: %+v", took, again)
	if fi, err := os.Stat(dbPath); err == nil {
		t.Logf("database %d bytes (%.1f MiB)", fi.Size(), float64(fi.Size())/(1<<20))
	}

	for _, order := range []Order{OrderName, OrderNameDesc} {
		start := time.Now()
		var seen int
		q := Query{Order: order, Limit: MaxLimit}
		for {
			p := query(t, s, q)
			seen += len(p.Stations)
			if p.Next == "" {
				break
			}
			q.After = p.Next
		}
		if seen != 70_289 {
			t.Errorf("paging order %d saw %d stations, want 70,289", order, seen)
		}
		t.Logf("paged the whole directory in order %d in %v", order, time.Since(start))
	}

	for _, q := range []Query{
		{Text: "jazz"}, {Text: "radio paradise", Order: OrderRelevance}, {Country: "DE"},
		{Tag: "pop"}, {Tag: Unclassified}, {Country: Unclassified}, {Text: "r"},
	} {
		start := time.Now()
		p := query(t, s, q)
		if len(p.Stations) == 0 {
			t.Errorf("Query(%+v) found nothing", q)
		}
		t.Logf("Query(%+v): %d stations in %v, first %q", q, len(p.Stations), time.Since(start), p.Stations[0].DisplayName())
	}
	countries, err := s.Countries(ctx)
	if err != nil || len(countries) < 100 {
		t.Errorf("Countries() = %d facets, %v", len(countries), err)
	}
	tags, err := s.Tags(ctx, 10)
	if err != nil || len(tags) != 10 {
		t.Errorf("Tags(10) = %v, %v", tags, err)
	}
	t.Logf("top tags %v", tags)
}
