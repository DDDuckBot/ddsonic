package directory

import (
	"errors"
	"reflect"
	"testing"
)

// AnyTags lists the stations carrying any one of a curated set of tags,
// each matched exactly as the directory stores it: no stemming, no
// spelling variants, no substring. It powers Discover's High-Fidelity and
// Genres & Moods shelves.
func TestAnyTagsMatchesExactStoredTags(t *testing.T) {
	s, _ := openTemp(t, testOptions())
	rows := []row{
		station(uuidN(1), "Lossless Lounge"), station(uuidN(2), "FLAC Jazz"),
		station(uuidN(3), "Flacky Pop"), station(uuidN(4), "Plain Rock"), station(uuidN(5), "Both Tags"),
		station(uuidN(6), "Untagged"),
	}
	rows[0]["tags"] = "lossless,lounge"
	rows[1]["tags"] = "FLAC,jazz"
	rows[2]["tags"] = "flacky,pop,320kbps" // not flac; a bitrate tag is not a quality claim here
	rows[3]["tags"] = "rock"
	rows[4]["tags"] = "flac,lossless"
	replace(t, s, rows, Source{})

	tests := []struct {
		q    Query
		want []string
	}{
		{Query{AnyTags: []string{"flac", "lossless"}}, []string{"Both Tags", "FLAC Jazz", "Lossless Lounge"}}, // each once
		{Query{AnyTags: []string{" FLAC "}}, []string{"Both Tags", "FLAC Jazz"}},                              // any case, as Tag
		{Query{AnyTags: []string{"flac"}, Order: OrderNameDesc}, []string{"FLAC Jazz", "Both Tags"}},
		{Query{AnyTags: []string{"lossless"}, Tag: "lounge"}, []string{"Lossless Lounge"}}, // filters combine
		{Query{AnyTags: []string{"nothing-tagged-this"}}, nil},
		{Query{AnyTags: []string{"", "  "}}, nil}, // blank tags select nothing, not everything
		{Query{AnyTags: []string{Unclassified}}, nil},
	}
	for _, tt := range tests {
		if got := names(query(t, s, tt.q)); !reflect.DeepEqual(got, tt.want) && !(len(got) == 0 && len(tt.want) == 0) {
			t.Errorf("Query(%+v) = %q, want %q", tt.q, got, tt.want)
		}
	}
}

// A shelf pages like All Stations, and a cursor from one shelf does not
// continue another.
func TestAnyTagsPagesAndCursorBelongsToTheTags(t *testing.T) {
	s, _ := openTemp(t, testOptions())
	rows := stations(5)
	for i := range rows {
		rows[i]["tags"] = "ambient"
	}
	rows[4]["tags"] = "chillout"
	replace(t, s, rows, Source{})

	var paged []string
	q := Query{AnyTags: []string{"ambient", "chillout"}, Limit: 2}
	var first Cursor
	for {
		p := query(t, s, q)
		paged = append(paged, names(p)...)
		if p.Next == "" {
			break
		}
		if first == "" {
			first = p.Next
		}
		q.After = p.Next
	}
	if want := []string{"Station 0001", "Station 0002", "Station 0003", "Station 0004", "Station 0005"}; !reflect.DeepEqual(paged, want) {
		t.Errorf("pages = %q, want %q", paged, want)
	}
	if _, err := s.Query(t.Context(), Query{AnyTags: []string{"ambient"}, Limit: 2, After: first}); !errors.Is(err, ErrBadCursor) {
		t.Errorf("another shelf's cursor: error = %v, want ErrBadCursor", err)
	}
}
