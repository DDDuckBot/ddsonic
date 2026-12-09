package model

// ddsonic: #297. The sync line: catalog sync status on its own line under
// the breadcrumb while it matters, gone 30 seconds after the last sync ends.

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/theme"
)

// syncTicks captures the sync line's dismissal timers: each is the message
// it would deliver, for the test to deliver when it likes.
func syncTicks(t *testing.T) *[]tea.Msg {
	t.Helper()
	prev := teaTick
	t.Cleanup(func() { teaTick = prev })
	var msgs []tea.Msg
	teaTick = func(d time.Duration, fn func(time.Time) tea.Msg) tea.Cmd {
		msg := fn(time.Now())
		if _, ok := msg.(libSyncDismissMsg); ok {
			if d != 30*time.Second {
				t.Errorf("sync line dismissal after %v, want 30s", d)
			}
			msgs = append(msgs, msg)
		}
		return func() tea.Msg { return msg }
	}
	return &msgs
}

func syncPhase(t *testing.T, m Model, provider string, phase CatalogSyncPhase, err error) Model {
	t.Helper()
	updated, cmd := m.Update(CatalogSyncMsg{Provider: provider, Phase: phase, Err: err})
	return libRun(t, updated.(Model), cmd)
}

func deliverMsg(t *testing.T, m Model, msg tea.Msg) Model {
	t.Helper()
	updated, cmd := m.Update(msg)
	return libRun(t, updated.(Model), cmd)
}

// syncLineText is the sync line as shown, or "" when there is none.
func syncLineText(m Model) string {
	for _, line := range strings.Split(viewText(m), "\n") {
		if strings.Contains(line, "Synced") || strings.Contains(line, "Syncing") || strings.Contains(line, "✓ Current") || strings.Contains(line, " Cached") || strings.Contains(line, "Not synced") || strings.Contains(line, " Unavailable") || strings.Contains(line, "Sync failed") || strings.Contains(line, "Sign-in required") {
			return strings.TrimSpace(strings.Trim(line, "│ "))
		}
	}
	return ""
}

func syncLineModel(t *testing.T, status map[string]CatalogStatus) Model {
	t.Helper()
	m := resized(t, newLibraryModel(testLibraryRoot()), 80, 24)
	m.SetCatalogSync(status, func(string) {})
	return m
}

func TestSyncLineLeavesTheBreadcrumbAndGoesAfterTheLastSync(t *testing.T) {
	ticks := syncTicks(t)
	m := syncLineModel(t, map[string]CatalogStatus{
		"spotify": {LastSuccess: time.Now().Add(-2 * time.Minute)},
		"local":   {LastSuccess: time.Now().Add(-time.Hour)},
	})
	if got := syncLineText(m); got != "" {
		t.Fatalf("before any sync the screen shows %q, want no sync status", got)
	}

	m = syncPhase(t, m, "spotify", CatalogSyncStarted, nil)
	if header := stripAnsi(m.libHeaderLine()); strings.Contains(header, "ync") {
		t.Errorf("breadcrumb line %q shows sync status", header)
	}
	if got := syncLineText(m); got != "Local Cached · Spotify ↻ Syncing…" {
		t.Errorf("while Spotify syncs the sync line is %q", got)
	}

	m = syncPhase(t, m, "spotify", CatalogSyncFinished, nil)
	if got := syncLineText(m); got != "Local Cached · Spotify ✓ Synced" {
		t.Errorf("after the sync the sync line is %q", got)
	}
	if len(*ticks) != 1 {
		t.Fatalf("%d dismissals pending after the last sync ended, want 1", len(*ticks))
	}
	m = deliverMsg(t, m, (*ticks)[0])
	if got := syncLineText(m); got != "" {
		t.Errorf("after the dismissal the screen shows %q", got)
	}
}

// A sync that starts before the dismissal keeps the line; the dismissal
// that was pending is stale and the line goes 30 seconds after the new
// sync ends. One after the dismissal brings the line back, the sources
// synced before it current rather than newly synced.
func TestSyncLineRestartsItsDismissalForANewSync(t *testing.T) {
	ticks := syncTicks(t)
	m := syncLineModel(t, map[string]CatalogStatus{"spotify": {}, "local": {}})
	m = syncPhase(t, m, "spotify", CatalogSyncStarted, nil)
	m = syncPhase(t, m, "spotify", CatalogSyncFinished, nil)
	m = syncPhase(t, m, "local", CatalogSyncStarted, nil)
	m = deliverMsg(t, m, (*ticks)[0]) // stale: Local started since
	if got := syncLineText(m); got != "Local ↻ Syncing… · Spotify ✓ Synced" {
		t.Fatalf("a stale dismissal left the sync line %q", got)
	}
	m = syncPhase(t, m, "local", CatalogSyncFinished, nil)
	if len(*ticks) != 2 {
		t.Fatalf("%d dismissals, want a new one after Local's sync", len(*ticks))
	}
	m = deliverMsg(t, m, (*ticks)[0])
	if got := syncLineText(m); got != "Local ✓ Synced · Spotify ✓ Synced" {
		t.Fatalf("a stale dismissal left the sync line %q", got)
	}
	m = deliverMsg(t, m, (*ticks)[1])
	if got := syncLineText(m); got != "" {
		t.Fatalf("after the dismissal the screen shows %q", got)
	}

	m = syncPhase(t, m, "spotify", CatalogSyncStarted, nil)
	if got := syncLineText(m); got != "Local ✓ Current · Spotify ↻ Syncing…" {
		t.Errorf("a sync after the dismissal shows %q", got)
	}
}

// Concurrent syncs: the line stays until the last one ends.
func TestSyncLineWaitsForEveryActiveSync(t *testing.T) {
	ticks := syncTicks(t)
	m := syncLineModel(t, map[string]CatalogStatus{"spotify": {}, "local": {}, library.RadioDirectorySource: {}})
	m = syncPhase(t, m, "local", CatalogSyncStarted, nil)
	m = syncPhase(t, m, library.RadioDirectorySource, CatalogSyncStarted, nil)
	m = syncPhase(t, m, "local", CatalogSyncFinished, nil)
	for _, tick := range *ticks {
		m = deliverMsg(t, m, tick)
	}
	// The radio directory's label is Radio; Spotify, which did not sync,
	// is listed as it is (Omakase V §4).
	if got := syncLineText(m); got != "Local ✓ Synced · Radio ↻ Syncing… · Spotify Not synced" {
		t.Fatalf("with the radio directory still syncing the sync line is %q", got)
	}
	m = syncPhase(t, m, library.RadioDirectorySource, CatalogSyncFinished, nil)
	m = deliverMsg(t, m, (*ticks)[len(*ticks)-1])
	if got := syncLineText(m); got != "" {
		t.Errorf("after the last sync's dismissal the screen shows %q", got)
	}
}

// A failure shows in the sync line and, once it is gone, at the failed
// source's own levels until a sync succeeds; never in the breadcrumb.
func TestSyncFailureStaysDiscoverableAtItsSource(t *testing.T) {
	ticks := syncTicks(t)
	rows := []library.Entry{{ID: "a", Title: "A"}}
	loads := 0
	root := library.Menu("Music",
		library.Entry{Title: "Local", Open: library.Menu("Local")},
		library.Entry{Title: "Albums", Open: catLevel{"Albums", &rows, &loads}})
	m := resized(t, newLibraryModel(root), 80, 24)
	m.SetCatalogSync(map[string]CatalogStatus{"spotify": {LastSuccess: time.Now().Add(-time.Hour)}}, func(string) {})
	m = libPress(t, m, "j")
	m = libPress(t, m, "enter") // Albums, a Spotify catalog level

	m = syncPhase(t, m, "spotify", CatalogSyncStarted, nil)
	m = syncPhase(t, m, "spotify", CatalogSyncFinished, errors.New("http status 503"))
	if got := syncLineText(m); got != "Spotify ✗ Sync failed · cached" {
		t.Errorf("after a failed sync the sync line is %q", got)
	}
	m = deliverMsg(t, m, (*ticks)[0])
	if got := syncLineText(m); got != "Spotify ✗ Sync failed · cached" {
		t.Errorf("at Spotify's level after the dismissal the screen shows %q, want the failure", got)
	}
	if header := stripAnsi(m.libHeaderLine()); strings.Contains(header, "ync") {
		t.Errorf("breadcrumb line %q shows sync status", header)
	}
	m = libPress(t, m, "h")
	if got := syncLineText(m); got != "" {
		t.Errorf("at the Music root after the dismissal the screen shows %q", got)
	}

	m = syncPhase(t, m, "spotify", CatalogSyncStarted, nil)
	m = syncPhase(t, m, "spotify", CatalogSyncFinished, nil)
	m = deliverMsg(t, m, (*ticks)[len(*ticks)-1])
	m = libPress(t, m, "enter")
	if got := syncLineText(m); got != "" {
		t.Errorf("after a successful sync Spotify's level shows %q", got)
	}
}

// Each state takes the active theme's semantic color, and a theme change
// recolors the line.
func TestSyncLineTakesTheThemesColors(t *testing.T) {
	syncTicks(t)
	t.Cleanup(func() { applyThemeAll(theme.Default()) })
	for _, th := range []theme.Theme{
		{Name: "a", Accent: "#1188ff", FG: "#aabbcc", Green: "#22cc44", Yellow: "#ddcc11", Red: "#ee3311"},
		{Name: "b", Accent: "#ff8811", FG: "#ccbbaa", Green: "#44ee66", Yellow: "#bbaa00", Red: "#cc0000"},
	} {
		applyThemeAll(th)
		m := syncLineModel(t, map[string]CatalogStatus{"spotify": {LastSuccess: time.Now()}, "local": {}, library.RadioDirectorySource: {}})
		m = syncPhase(t, m, "spotify", CatalogSyncStarted, nil)
		m = syncPhase(t, m, "spotify", CatalogSyncFinished, errors.New("boom"))
		m = syncPhase(t, m, "local", CatalogSyncStarted, nil)
		m = syncPhase(t, m, library.RadioDirectorySource, CatalogSyncStarted, nil)
		m = syncPhase(t, m, library.RadioDirectorySource, CatalogSyncFinished, nil)
		view := m.View().Content
		for _, want := range []string{
			trackStyle.Render("↻ Syncing…"),
			feedbackSuccessStyle.Render("✓ Synced"),
			errorStyle.Render("✗ Sync failed"),
			dimStyle.Render(" · "),
		} {
			if !strings.Contains(view, want) {
				t.Errorf("theme %s: the sync line lacks %q", th.Name, want)
			}
		}
		if trackStyle.Render("x") == feedbackSuccessStyle.Render("x") || feedbackSuccessStyle.Render("x") == errorStyle.Render("x") {
			t.Errorf("theme %s: sync states share a color", th.Name)
		}
	}
}

// The line takes a list row while it shows and gives it back when it goes;
// the frame stays whole, the count and cursor stay put, at every size, with
// and without the border.
func TestSyncLineLayout(t *testing.T) {
	for _, size := range []struct{ w, h int }{{40, 24}, {80, 24}, {120, 40}, {200, 60}} {
		for _, border := range []bool{false, true} {
			ticks := syncTicks(t)
			m := newLibraryModel(bigLibraryRoot())
			m.SetFrameBorder(border)
			m = resized(t, m, size.w, size.h)
			m.SetCatalogSync(map[string]CatalogStatus{"spotify": {}, "local": {}, library.RadioDirectorySource: {}}, func(string) {})
			m = libPress(t, m, "j")
			m = libPress(t, m, "enter") // Long Album
			for range 6 {
				m = libPress(t, m, "j")
			}
			before := countRows(m, "Track ")
			header := stripAnsi(m.libHeaderLine())

			for _, p := range []string{"local", library.RadioDirectorySource, "spotify"} {
				m = syncPhase(t, m, p, CatalogSyncStarted, nil)
			}
			checkFrame(t, m, size.w, size.h)
			line := syncLineText(m)
			if line == "" || !strings.HasPrefix(line, "Local ↻") {
				t.Errorf("%dx%d border=%v: sync line %q", size.w, size.h, border, line)
			}
			if got := countRows(m, "Track "); got != before-1 {
				t.Errorf("%dx%d border=%v: %d rows with the sync line, want %d", size.w, size.h, border, got, before-1)
			}
			if got := stripAnsi(m.libHeaderLine()); got != header {
				t.Errorf("%dx%d border=%v: header %q became %q", size.w, size.h, border, header, got)
			}
			if f := m.libTop(); f.cursor != 6 || !strings.Contains(viewText(m), "Track 006") {
				t.Errorf("%dx%d border=%v: cursor %d, or its row went off screen:\n%s", size.w, size.h, border, f.cursor, viewText(m))
			}

			for _, p := range []string{"local", library.RadioDirectorySource, "spotify"} {
				m = syncPhase(t, m, p, CatalogSyncFinished, nil)
			}
			m = deliverMsg(t, m, (*ticks)[len(*ticks)-1])
			checkFrame(t, m, size.w, size.h)
			if got := countRows(m, "Track "); got != before {
				t.Errorf("%dx%d border=%v: %d rows after the dismissal, want the %d before", size.w, size.h, border, got, before)
			}
			if lipgloss.Width(line) > size.w {
				t.Errorf("%dx%d: sync line wider than the terminal", size.w, size.h)
			}
		}
	}
}

// A body too short for the line and a usable list (libNoteMinRows) keeps
// the list.
func TestSyncLineYieldsToAShortBody(t *testing.T) {
	syncTicks(t)
	m := resized(t, newLibraryModel(bigLibraryRoot()), 40, 12)
	m.SetCatalogSync(map[string]CatalogStatus{"spotify": {}}, func(string) {})
	m = libPress(t, m, "j")
	m = libPress(t, m, "enter")
	before := countRows(m, "Track ")
	m = syncPhase(t, m, "spotify", CatalogSyncStarted, nil)
	checkFrame(t, m, 40, 12)
	if _, rows := m.bodySize(); rows-1 >= libNoteMinRows {
		t.Skipf("body of %d rows has room for the line", rows)
	}
	if got := syncLineText(m); got != "" {
		t.Errorf("a %d-row list shows the sync line %q", before, got)
	}
	if got := countRows(m, "Track "); got != before {
		t.Errorf("%d rows with a sync running, want the %d before", got, before)
	}
}

// ddsonic, Omakase V §4. While the line shows it is an overview: every
// enabled, sync-capable source the library was given, in one order, those
// idle included, each in its own state. It appears and goes as one, and
// listing a source asks no sync of it.
func TestSyncLineIsAnOverviewOfEverySource(t *testing.T) {
	ticks := syncTicks(t)
	m := resized(t, newLibraryModel(testLibraryRoot()), 120, 24)
	var refreshed []string
	m.SetCatalogSync(map[string]CatalogStatus{
		"spotify":                    {LastSuccess: time.Now().Add(-time.Minute), Current: true},
		"local":                      {LastSuccess: time.Now().Add(-time.Hour)},
		library.RadioDirectorySource: {LastSuccess: time.Now().Add(-time.Hour), Current: true, EmptyUntilSuccess: true},
	}, func(p string) { refreshed = append(refreshed, p) })
	m.libCachedSuffix("radio") // a source the library asks about, never given: not listed
	if got := syncLineText(m); got != "" {
		t.Fatalf("before any sync the screen shows %q", got)
	}

	m = syncPhase(t, m, "local", CatalogSyncStarted, nil)
	if got, want := syncLineText(m), "Local ↻ Syncing… · Radio ✓ Current · Spotify ✓ Current"; got != want {
		t.Errorf("while Local syncs the sync line is %q, want %q", got, want)
	}
	m = syncPhase(t, m, "local", CatalogSyncFinished, nil)
	if got, want := syncLineText(m), "Local ✓ Synced · Radio ✓ Current · Spotify ✓ Current"; got != want {
		t.Errorf("after Local's sync the sync line is %q, want %q", got, want)
	}
	m = deliverMsg(t, m, (*ticks)[len(*ticks)-1])
	if got := viewText(m); strings.Contains(got, "Radio ✓") || strings.Contains(got, "Spotify ✓") || strings.Contains(got, "Local ✓") {
		t.Errorf("after the dismissal part of the overview stays:\n%s", got)
	}
	if len(refreshed) != 0 {
		t.Errorf("showing the overview asked syncs of %q", refreshed)
	}

	// Shown again, a source synced earlier in the session is current, not
	// newly synced.
	m = syncPhase(t, m, "spotify", CatalogSyncStarted, nil)
	if got, want := syncLineText(m), "Local ✓ Current · Radio ✓ Current · Spotify ↻ Syncing…"; got != want {
		t.Errorf("shown again the sync line is %q, want %q", got, want)
	}
}

// Each idle state says only what is so: never synced, cached but due or
// not checked, failed with what is cached, and a directory that cannot
// open; a stopped sync claims no success.
func TestSyncLineStatesAreAccurate(t *testing.T) {
	syncTicks(t)
	m := resized(t, newLibraryModel(testLibraryRoot()), 160, 24)
	m.SetCatalogSync(map[string]CatalogStatus{
		"spotify":                    {LastSuccess: time.Now().Add(-time.Hour), LastError: "http status 503"},
		"local":                      {},
		library.RadioDirectorySource: {Unavailable: true},
		"jellyfin":                   {LastSuccess: time.Now().Add(-time.Hour)},
	}, func(string) {})
	m = syncPhase(t, m, "local", CatalogSyncStarted, nil)
	if got, want := syncLineText(m), "Jellyfin Cached · Local ↻ Syncing… · Radio Unavailable · Spotify ✗ Sync failed · cached"; got != want {
		t.Errorf("sync line %q, want %q", got, want)
	}
	m = syncPhase(t, m, "jellyfin", CatalogSyncStarted, nil)
	m = syncPhase(t, m, "jellyfin", CatalogSyncFinished, context.Canceled)
	m = syncPhase(t, m, "local", CatalogSyncFinished, context.Canceled)
	if got, want := syncLineText(m), "Jellyfin Cached · Local Not synced · Radio Unavailable · Spotify ✗ Sync failed · cached"; got != want {
		t.Errorf("after stopped syncs the sync line is %q, want %q", got, want)
	}
	if got := m.libRadioDirectoryStatus(); got != "Unavailable" {
		t.Errorf("Settings calls an unavailable directory %q", got)
	}
}
