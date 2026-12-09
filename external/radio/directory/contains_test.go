package directory

import (
	"slices"
	"testing"
)

// stationNames lists the names of the stations of every page of q.
func stationNames(t *testing.T, s *Store, q Query) []string {
	t.Helper()
	return pageAll(t, s, q)
}

// Contains keeps the stations whose name holds it anywhere, case and
// accents folded (ddsonic #329): within the other filters, in the order
// asked for, paged and counted like any query. Tags do not match it, a
// SQL wildcard is a plain character, and a blank Contains keeps every
// station.
func TestContainsNarrowsByNameSubstring(t *testing.T) {
	s, _ := openTemp(t, testOptions())
	rows := []row{
		station(uuidN(1), "Meridian Vale Radio"), station(uuidN(2), "Radio Meridiana"),
		station(uuidN(3), "Dvořák Klassik"), station(uuidN(4), "Радио Москва"),
		station(uuidN(5), "100% Hits"), station(uuidN(6), "Jazz Lounge"), station(uuidN(7), "Smooth Sounds"),
	}
	rows[0]["iso_3166_1"], rows[1]["iso_3166_1"] = "US", "IT"
	rows[6]["tags"] = "meridian"
	replace(t, s, rows, Source{})

	for _, c := range []struct {
		q    Query
		want []string
	}{
		{Query{Contains: "MERIDIAN"}, []string{"Meridian Vale Radio", "Radio Meridiana"}},
		{Query{Contains: "meridian", Order: OrderNameDesc}, []string{"Radio Meridiana", "Meridian Vale Radio"}},
		{Query{Contains: "meridian", Country: "it"}, []string{"Radio Meridiana"}},
		{Query{Contains: "dvorak"}, []string{"Dvořák Klassik"}},
		{Query{Contains: "москв"}, []string{"Радио Москва"}},
		{Query{Contains: "0%"}, []string{"100% Hits"}},
		{Query{Contains: "_"}, nil},
		{Query{Contains: "ale ra"}, []string{"Meridian Vale Radio"}},
		{Query{Contains: "nothing like it"}, nil},
	} {
		for _, limit := range []int{1, DefaultLimit} {
			q := c.q
			q.Limit = limit
			if got := stationNames(t, s, q); !slices.Equal(got, c.want) {
				t.Errorf("Query(%+v) = %q, want %q", q, got, c.want)
			}
			if first := query(t, s, q); first.Total != len(c.want) {
				t.Errorf("Query(%+v).Total = %d, want %d", q, first.Total, len(c.want))
			}
		}
	}
	if got := query(t, s, Query{Contains: "  "}).Total; got != len(rows) {
		t.Errorf("a blank Contains selects %d stations, want all %d", got, len(rows))
	}
}

// A cursor belongs to its Contains: a page token of one filter does not
// continue another.
func TestContainsCursorBelongsToItsQuery(t *testing.T) {
	s, _ := openTemp(t, testOptions())
	replace(t, s, []row{station(uuidN(1), "Alpha One"), station(uuidN(2), "Alpha Two"), station(uuidN(3), "Beta")}, Source{})
	first := query(t, s, Query{Contains: "alpha", Limit: 1})
	if first.Next == "" {
		t.Fatal("no next page")
	}
	if _, err := s.Query(t.Context(), Query{Contains: "beta", Limit: 1, After: first.Next}); err != ErrBadCursor {
		t.Fatalf("another filter's cursor: %v, want ErrBadCursor", err)
	}
}
