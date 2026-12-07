package directory

import (
	"context"
	"fmt"
	"reflect"
	"testing"
)

// Every tag of the directory is indexed, with its distinct station count,
// however many tags there are: no limit cuts the index (local indexes).
func TestAllTagsListsEveryTagWithItsStations(t *testing.T) {
	s, _ := openTemp(t, testOptions())
	const n = 1203
	rows := stations(n)
	for i := range rows {
		// Station i carries its own tag, and every third one "pop"; a
		// repeated tag counts its station once.
		tags := fmt.Sprintf("tag %04d,Tag %04d", i, i)
		if i%3 == 0 {
			tags += ",pop,POP"
		}
		rows[i]["tags"] = tags
	}
	rows[0]["tags"] = ""
	replace(t, s, rows, Source{})

	tags, err := s.AllTags(context.Background())
	if err != nil {
		t.Fatalf("AllTags() error = %v", err)
	}
	if len(tags) != n { // n-1 own tags and pop
		t.Fatalf("AllTags() = %d tags, want %d", len(tags), n)
	}
	seen := map[string]bool{}
	for _, f := range tags {
		if seen[f.Value] {
			t.Fatalf("AllTags() repeats %q", f.Value)
		}
		seen[f.Value] = true
	}
	if want := []Facet{{"pop", 400}, {"tag 0001", 1}, {"tag 0002", 1}}; !reflect.DeepEqual(tags[:3], want) {
		t.Errorf("AllTags()[:3] = %v, want %v", tags[:3], want)
	}
	if last := tags[len(tags)-1]; last != (Facet{"tag 1202", 1}) {
		t.Errorf("AllTags() last = %v", last)
	}
}
