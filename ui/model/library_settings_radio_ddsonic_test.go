package model

// ddsonic: Settings → Music Sources → Radio (#318). Automatic Refresh is
// [radio] directory_refresh, saved (and, as main wires the save, applied to
// the running schedule) and never a request; Refresh Now shows the radio directory's refresh status and asks
// for a refresh only when chosen, through the library's own refresh.

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/library"
)

// fakePeriodSaver records the periods saved, or fails with err.
type fakePeriodSaver struct {
	saved []time.Duration
	err   error
}

func (s *fakePeriodSaver) save(d time.Duration) error {
	if s.err != nil {
		return s.err
	}
	s.saved = append(s.saved, d)
	return nil
}

// fakeRefresh records the providers the library asked to refresh.
type fakeRefresh struct{ asked []string }

func (r *fakeRefresh) refresh(provider string) { r.asked = append(r.asked, provider) }

// radioSettingsModel is the library with Settings last, Automatic Refresh
// configured as period and saved by s, the directory's stored status st
// refreshed by r (no directory when r is nil), at 120×40, open at Settings
// → Music Sources → Radio.
func radioSettingsModel(t *testing.T, period time.Duration, s *fakePeriodSaver, r *fakeRefresh, st CatalogStatus) Model {
	t.Helper()
	root := library.Menu("Music",
		library.Entry{Title: "Local", Open: library.Menu("Local")},
		library.Entry{Title: "Settings", Open: library.Settings()},
	)
	m := newLibraryModel(root)
	m.SetRadioRefreshSetting(period, s.save)
	if r != nil {
		m.SetCatalogSync(map[string]CatalogStatus{library.RadioDirectorySource: st}, r.refresh)
	}
	m = resized(t, m, 120, 40)
	m = libPress(t, m, "G")
	m = libPress(t, m, "l")
	m = openCategory(t, m, "Music Sources")
	m = selectRow(t, m, "Radio")
	m = libPress(t, m, "enter")
	if libCrumb(m) != "Music / Settings / Music Sources / Radio" {
		t.Fatalf("setup: at %q", libCrumb(m))
	}
	return m
}

// radioRow is the row titled title as the screen shows it, past Radio's
// note, which names Automatic Refresh too.
func radioRow(t *testing.T, m Model, title string) string {
	t.Helper()
	for line := range strings.SplitSeq(stripAnsi(m.View().Content), "\n") {
		if row := strings.Join(strings.Fields(strings.Trim(line, "│> ")), " "); strings.HasPrefix(row, title+" ") && !strings.Contains(row, "applies") {
			return row
		}
	}
	t.Fatalf("no %q row:\n%s", title, stripAnsi(m.View().Content))
	return ""
}

// enter presses Enter and runs the commands it returns through Update.
func enter(t *testing.T, m Model) Model {
	t.Helper()
	updated, cmd := m.Update(libKey("enter"))
	m = updated.(Model)
	for _, msg := range msgsOf(cmd) {
		updated, _ = m.Update(msg)
		m = updated.(Model)
	}
	return m
}

// Opening Radio shows the configured period and the directory's status,
// claims no next-launch delay, and asks for no refresh.
func TestRadioSettingsShowValuesAndRequestNothing(t *testing.T) {
	r := &fakeRefresh{}
	m := radioSettingsModel(t, 7*24*time.Hour, &fakePeriodSaver{}, r, CatalogStatus{EmptyUntilSuccess: true})
	if got := radioRow(t, m, "Automatic Refresh"); got != "Automatic Refresh Weekly" {
		t.Errorf("row %q", got)
	}
	if got := radioRow(t, m, "Refresh Now"); got != "Refresh Now Not downloaded yet" {
		t.Errorf("row %q", got)
	}
	if view := stripAnsi(m.View().Content); strings.Contains(view, "next launch") {
		t.Errorf("Radio still says next launch:\n%s", view)
	}
	if len(r.asked) != 0 {
		t.Errorf("opening Settings asked for refreshes %q", r.asked)
	}
}

// Enter on Automatic Refresh steps through the approved choices, Weekly →
// Every 2 weeks → Monthly → Manual only → Daily → Every 3 days → Weekly,
// saving each and asking for no refresh.
func TestRadioAutomaticRefreshStepsAndSavesOnly(t *testing.T) {
	const day = 24 * time.Hour
	s, r := &fakePeriodSaver{}, &fakeRefresh{}
	m := radioSettingsModel(t, 7*day, s, r, CatalogStatus{})
	m = selectRow(t, m, "Automatic Refresh")
	for i, want := range []string{"Every 2 weeks", "Monthly", "Manual only", "Daily", "Every 3 days", "Weekly"} {
		m = enter(t, m)
		if got := radioRow(t, m, "Automatic Refresh"); got != "Automatic Refresh "+want {
			t.Errorf("Enter %d: row %q, want %s", i+1, got, want)
		}
	}
	if want := []time.Duration{14 * day, 30 * day, 0, day, 3 * day, 7 * day}; !slices.Equal(s.saved, want) {
		t.Errorf("saved %v, want %v", s.saved, want)
	}
	if len(r.asked) != 0 {
		t.Errorf("changing Automatic Refresh asked for refreshes %q", r.asked)
	}
	view := stripAnsi(m.View().Content)
	if !strings.Contains(view, "Automatic Refresh: Weekly") || strings.Contains(view, "next launch") {
		t.Errorf("the status is not the live change:\n%s", view)
	}
	if got := libKeyLabel(m, "enter"); got != "Change" {
		t.Errorf("Enter is %q, want Change", got)
	}
}

// A period configured by hand shows as it is, and Enter moves on to the
// next longer choice, Manual only past Monthly.
func TestRadioAutomaticRefreshKeepsAConfiguredPeriod(t *testing.T) {
	for _, tt := range []struct {
		period     time.Duration
		show, next string
		saved      time.Duration
	}{
		{36 * time.Hour, "Every 36 hours", "Every 3 days", 3 * 24 * time.Hour},
		{5 * 24 * time.Hour, "Every 5 days", "Weekly", 7 * 24 * time.Hour},
		{21 * 24 * time.Hour, "Every 21 days", "Monthly", 30 * 24 * time.Hour},
		{60 * 24 * time.Hour, "Every 60 days", "Manual only", 0},
	} {
		s := &fakePeriodSaver{}
		m := selectRow(t, radioSettingsModel(t, tt.period, s, &fakeRefresh{}, CatalogStatus{}), "Automatic Refresh")
		if got := radioRow(t, m, "Automatic Refresh"); got != "Automatic Refresh "+tt.show {
			t.Errorf("%v: row %q, want %s", tt.period, got, tt.show)
		}
		m = enter(t, m)
		if got := radioRow(t, m, "Automatic Refresh"); got != "Automatic Refresh "+tt.next || !slices.Equal(s.saved, []time.Duration{tt.saved}) {
			t.Errorf("%v: after Enter row %q saved %v, want %s", tt.period, got, s.saved, tt.next)
		}
	}
}

// A failed save keeps the value and says why.
func TestRadioAutomaticRefreshFailedSaveChangesNothing(t *testing.T) {
	m := radioSettingsModel(t, 7*24*time.Hour, &fakePeriodSaver{err: errors.New("disk full")}, &fakeRefresh{}, CatalogStatus{})
	m = enter(t, selectRow(t, m, "Automatic Refresh"))
	if got := radioRow(t, m, "Automatic Refresh"); got != "Automatic Refresh Weekly" {
		t.Errorf("row %q, want Weekly kept", got)
	}
	if view := stripAnsi(m.View().Content); !strings.Contains(view, "Automatic Refresh not changed") || !strings.Contains(view, "disk full") {
		t.Errorf("the failure is not shown:\n%s", view)
	}
	m = enter(t, m)
	if got := radioRow(t, m, "Automatic Refresh"); got != "Automatic Refresh Weekly" {
		t.Errorf("second try: row %q", got)
	}
}

// Enter on Refresh Now asks the library's refresh for the radio directory,
// once; the row follows the refresh, and a failure keeps the last good
// copy's age.
func TestRadioRefreshNowRefreshesTheDirectory(t *testing.T) {
	r := &fakeRefresh{}
	m := radioSettingsModel(t, 7*24*time.Hour, &fakePeriodSaver{}, r,
		CatalogStatus{LastSuccess: time.Now().Add(-49 * time.Hour), EmptyUntilSuccess: true})
	m = selectRow(t, m, "Refresh Now")
	if got := radioRow(t, m, "Refresh Now"); got != "Refresh Now Checked 2d ago" {
		t.Errorf("row %q", got)
	}
	if got := libKeyLabel(m, "enter"); got != "Refresh" {
		t.Errorf("Enter is %q, want Refresh", got)
	}
	m = enter(t, m)
	if !slices.Equal(r.asked, []string{library.RadioDirectorySource}) {
		t.Fatalf("asked %q, want the radio directory once", r.asked)
	}
	updated, _ := m.Update(CatalogSyncMsg{Provider: library.RadioDirectorySource, Phase: CatalogSyncStarted})
	m = updated.(Model)
	if got := radioRow(t, m, "Refresh Now"); got != "Refresh Now Refreshing…" {
		t.Errorf("while refreshing: row %q", got)
	}
	m = enter(t, m) // a refresh already running serves it
	if len(r.asked) != 1 {
		t.Errorf("Enter while refreshing asked again: %q", r.asked)
	}
	updated, _ = m.Update(CatalogSyncMsg{Provider: library.RadioDirectorySource, Phase: CatalogSyncFinished, Err: errors.New("503")})
	m = updated.(Model)
	if got := radioRow(t, m, "Refresh Now"); got != "Refresh Now Failed · checked 2d ago" {
		t.Errorf("after a failure: row %q", got)
	}
	updated, _ = m.Update(CatalogSyncMsg{Provider: library.RadioDirectorySource, Phase: CatalogSyncFinished})
	m = updated.(Model)
	if got := radioRow(t, m, "Refresh Now"); got != "Refresh Now Checked just now" {
		t.Errorf("after a success: row %q", got)
	}
}

// Without a radio directory, Refresh Now says so and asks for nothing.
func TestRadioRefreshNowWithoutADirectory(t *testing.T) {
	m := selectRow(t, radioSettingsModel(t, 7*24*time.Hour, &fakePeriodSaver{}, nil, CatalogStatus{}), "Refresh Now")
	if got := radioRow(t, m, "Refresh Now"); got != "Refresh Now Unavailable" {
		t.Errorf("row %q", got)
	}
	m = enter(t, m)
	if view := stripAnsi(m.View().Content); !strings.Contains(view, "radio directory is unavailable") {
		t.Errorf("no explanation:\n%s", view)
	}
}
