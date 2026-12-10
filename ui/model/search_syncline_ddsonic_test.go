package model

import (
	"strings"
	"testing"
	"time"
)

// ddsonic: #297 with #325. On the Search screen the sync line sits above
// Search's three rows, and the list gives it the row it takes, so the
// screen keeps its height while the line comes and goes.
func TestSyncLineAboveSearchRows(t *testing.T) {
	ticks := syncTicks(t)
	m, _ := newSelectorSearch(t, selectorRows)
	m = resized(t, m, 80, 24)
	m.SetCatalogSync(map[string]CatalogStatus{"local": {LastSuccess: time.Now().Add(-time.Hour)}}, func(string) {})
	m = libEnter(t, m, "Search")
	m = typeText(t, m, "b")
	before := searchBodyLines(m)
	if strings.Contains(before[0], "ync") {
		t.Fatalf("before any sync the first row is %q, want the source selector", before[0])
	}

	m = syncPhase(t, m, "local", CatalogSyncStarted, nil)
	during := searchBodyLines(m)
	if len(during) != len(before) {
		t.Errorf("with the sync line the body is %d lines, want %d as without it", len(during), len(before))
	}
	if !strings.Contains(during[0], "Local ↻ Syncing…") {
		t.Fatalf("first row %q, want the sync line", during[0])
	}
	if got, want := during[1:4], before[0:3]; strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("rows under the sync line %q, want Search's rows %q", got, want)
	}
	if !strings.HasPrefix(strings.TrimSpace(during[2]), "Search: b") {
		t.Errorf("third row %q, want the query", during[2])
	}

	m = syncPhase(t, m, "local", CatalogSyncFinished, nil)
	if len(*ticks) == 0 {
		t.Fatal("no dismissal scheduled after the sync ended")
	}
	m = deliverMsg(t, m, (*ticks)[len(*ticks)-1])
	after := searchBodyLines(m)
	if strings.Join(after, "\n") != strings.Join(before, "\n") {
		t.Errorf("after the line goes the Search body is\n%q\nwant\n%q", after, before)
	}
}
