package radio

// ddsonic: Radio Browser responses are read up to a fixed cap.

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// paddedJSON returns doc followed by whitespace to exactly size bytes, a
// valid document whose only fault can be its length.
func paddedJSON(doc string, size int) string {
	return doc + strings.Repeat(" ", size-len(doc))
}

func TestDecodeBoundedBoundary(t *testing.T) {
	const limit = 64
	var v []int
	if err := decodeBounded(strings.NewReader(paddedJSON(`[1,2]`, limit)), limit, &v); err != nil {
		t.Fatalf("body of exactly limit bytes: %v", err)
	}
	if len(v) != 2 {
		t.Fatalf("decoded %v, want [1 2]", v)
	}
	err := decodeBounded(strings.NewReader(paddedJSON(`[1,2]`, limit+1)), limit, &v)
	if err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("body of limit+1 bytes: err = %v, want exceeds", err)
	}
}

func catalogServerBody(t *testing.T, body string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	installCatalogClient(t, srv.URL)
}

func TestStationsAtCatalogCap(t *testing.T) {
	catalogServerBody(t, paddedJSON(`[{"name":"Jazz FM","url_resolved":"https://example.test/jazz"}]`, maxCatalogBody))
	stations, err := Stations(StationQuery{Name: "jazz"})
	if err != nil {
		t.Fatalf("Stations at cap: %v", err)
	}
	if len(stations) != 1 || stations[0].Name != "Jazz FM" {
		t.Fatalf("stations = %+v", stations)
	}
}

func TestStationsOverCatalogCap(t *testing.T) {
	catalogServerBody(t, paddedJSON(`[]`, maxCatalogBody+1))
	_, err := Stations(StationQuery{Name: "jazz"})
	if err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("Stations over cap: err = %v, want exceeds", err)
	}
}
