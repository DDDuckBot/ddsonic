package directory

import (
	"testing"
)

// A first page says how many stations its whole query selects: exactly the
// stations paging on from it reaches, with the same filters, the same
// Unclassified rules, and each station once however many of a shelf's tags
// it carries (#297).
func TestFirstPageTotalIsTheStationsPagingReaches(t *testing.T) {
	s, _ := openTemp(t, testOptions())
	rows := []row{
		station(uuidN(1), "Dvořák Classics"), station(uuidN(2), "Smooth Jazz Lounge"),
		station(uuidN(3), "Jazz FM"), station(uuidN(4), "Rock Antenne"), station(uuidN(5), "Classic Rock Jazz"),
		station(uuidN(6), "Радио Джаз"), station(uuidN(7), "Chill Both"),
	}
	rows[0]["tags"], rows[0]["iso_3166_1"] = "classical", "CZ"
	rows[1]["tags"], rows[1]["iso_3166_1"] = "jazz,smooth jazz", "US"
	rows[2]["tags"], rows[2]["iso_3166_1"] = "Jazz", "GB"
	rows[3]["tags"] = "rock,pop"
	rows[4]["tags"], rows[4]["iso_3166_1"] = "", "US"
	rows[5]["tags"], rows[5]["iso_3166_1"] = "jazz", ""
	rows[6]["tags"] = "chill,chillout,jazz" // two tags of one shelf: one station
	replace(t, s, rows, Source{})

	for _, q := range []Query{
		{},
		{Order: OrderNameDesc},
		{Country: "us"},
		{Country: Unclassified},
		{Tag: "JAZZ"},
		{Tag: Unclassified},
		{Tag: "jazz", Order: OrderNameDesc},
		{AnyTags: []string{"chill", "chillout", "jazz"}},
		{AnyTags: []string{"chill", "chillout"}, Order: OrderNameDesc},
		{Text: "jazz", Order: OrderRelevance},
		{Text: "jazz"},
		{Text: "jazz", Country: "US"},
		{Tag: "nothing-tagged-this"},
		{Text: "!?"},
		{AnyTags: []string{"", " "}},
	} {
		for _, limit := range []int{1, 2, DefaultLimit} {
			q := q
			q.Limit = limit
			first := query(t, s, q)
			if want := len(pageAll(t, s, q)); first.Total != want {
				t.Errorf("Query(%+v).Total = %d, want %d, the stations its pages list", q, first.Total, want)
			}
		}
	}
}
