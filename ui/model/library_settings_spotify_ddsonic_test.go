package model

// ddsonic: Settings → Music Sources → Spotify (#318). Automatic Refresh is
// [spotify] refresh: Enter steps through the approved choices and saves,
// never a request. Refresh Now shows Spotify's sync status and asks the
// library's own refresh for Spotify alone, only when chosen.

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/playlist"
)

// noSignIn is a source that signs in from the library, and is never asked to.
type noSignIn struct{}

func (noSignIn) Authenticate() error { return errors.New("not asked") }

// spotifySettingsModel is the library with Settings last, Automatic Refresh
// configured as period and saved by s, Spotify's stored status st
// refreshed by r (no catalog when r is nil), at 120×40, open at Settings →
// Music Sources → Spotify.
func spotifySettingsModel(t *testing.T, period time.Duration, s *fakePeriodSaver, r *fakeRefresh, st CatalogStatus) Model {
	t.Helper()
	root := library.Menu("Music",
		library.Entry{Title: "Local", Open: library.Menu("Local")},
		library.Entry{Title: "Settings", Open: library.Settings()},
	)
	m := newLibraryModel(root)
	m.SetSpotifyRefreshSetting(period, s.save)
	if r != nil {
		m.SetCatalogSync(map[string]CatalogStatus{catalog.Spotify: st}, r.refresh)
	}
	m = resized(t, m, 120, 40)
	m = libPress(t, m, "G")
	m = libPress(t, m, "l")
	m = openCategory(t, m, "Music Sources")
	m = selectRow(t, m, "Spotify")
	m = libPress(t, m, "enter")
	if libCrumb(m) != "Music / Settings / Music Sources / Spotify" {
		t.Fatalf("setup: at %q", libCrumb(m))
	}
	return m
}

// spotifyRow is the row titled title as the screen shows it, past
// Spotify's note, which names Automatic Refresh too.
func spotifyRow(t *testing.T, m Model, title string) string {
	t.Helper()
	for line := range strings.SplitSeq(stripAnsi(m.View().Content), "\n") {
		if row := strings.Join(strings.Fields(strings.Trim(line, "│> ")), " "); strings.HasPrefix(row, title+" ") && !strings.Contains(row, "launch") {
			return row
		}
	}
	t.Fatalf("no %q row:\n%s", title, stripAnsi(m.View().Content))
	return ""
}

// Opening Spotify shows the configured period and the sync status, says
// that Automatic Refresh is read at launch, and asks for no sync.
func TestSpotifySettingsShowValuesAndRequestNothing(t *testing.T) {
	r := &fakeRefresh{}
	m := spotifySettingsModel(t, 6*time.Hour, &fakePeriodSaver{}, r, CatalogStatus{LastSuccess: time.Now().Add(-3 * time.Hour)})
	if got := spotifyRow(t, m, "Automatic Refresh"); got != "Automatic Refresh Every 6 hours" {
		t.Errorf("row %q", got)
	}
	if got := spotifyRow(t, m, "Refresh Now"); got != "Refresh Now Synced 3h ago" {
		t.Errorf("row %q", got)
	}
	if view := stripAnsi(m.View().Content); !strings.Contains(view, "Spotify syncs at launch when its last sync is older than Automatic Refresh.") {
		t.Errorf("no launch note:\n%s", view)
	}
	if len(r.asked) != 0 {
		t.Errorf("opening Settings asked for syncs %q", r.asked)
	}
}

// Enter on Automatic Refresh steps through the approved choices, 2h to
// daily and then Manual only, saving each and asking for no sync. An
// interval says it applies from the next launch; Manual only applies now.
func TestSpotifyAutomaticRefreshStepsAndSavesOnly(t *testing.T) {
	s, r := &fakePeriodSaver{}, &fakeRefresh{}
	m := spotifySettingsModel(t, 6*time.Hour, s, r, CatalogStatus{})
	m = selectRow(t, m, "Automatic Refresh")
	for i, want := range []string{"Every 12 hours", "Daily", "Manual only", "Every 2 hours", "Every 4 hours", "Every 6 hours"} {
		m = enter(t, m)
		if got := spotifyRow(t, m, "Automatic Refresh"); got != "Automatic Refresh "+want {
			t.Errorf("Enter %d: row %q, want %s", i+1, got, want)
		}
		status := stripAnsi(m.View().Content)
		wantStatus := "Automatic Refresh: " + want + " from the next launch"
		if want == "Manual only" {
			wantStatus = "Automatic Refresh: Manual only"
		}
		if !strings.Contains(status, wantStatus) || (want == "Manual only" && strings.Contains(status, "Manual only from")) {
			t.Errorf("Enter %d: status does not say %q:\n%s", i+1, wantStatus, status)
		}
	}
	h := time.Hour
	if want := []time.Duration{12 * h, 24 * h, 0, 2 * h, 4 * h, 6 * h}; !slices.Equal(s.saved, want) {
		t.Errorf("saved %v, want %v", s.saved, want)
	}
	if len(r.asked) != 0 {
		t.Errorf("changing Automatic Refresh asked for syncs %q", r.asked)
	}
	if got := libKeyLabel(m, "enter"); got != "Change" {
		t.Errorf("Enter is %q, want Change", got)
	}
}

// A valid period configured by hand shows as it is, and Enter moves on to
// the next longer choice, Manual only past Daily.
func TestSpotifyAutomaticRefreshKeepsAConfiguredPeriod(t *testing.T) {
	for _, tt := range []struct {
		period     time.Duration
		show, next string
	}{
		{3 * time.Hour, "Every 3 hours", "Every 4 hours"},
		{2*time.Hour + 30*time.Minute, "Every 2h30m", "Every 4 hours"},
		{18 * time.Hour, "Every 18 hours", "Daily"},
		{48 * time.Hour, "Every 2 days", "Manual only"},
	} {
		m := selectRow(t, spotifySettingsModel(t, tt.period, &fakePeriodSaver{}, &fakeRefresh{}, CatalogStatus{}), "Automatic Refresh")
		if got := spotifyRow(t, m, "Automatic Refresh"); got != "Automatic Refresh "+tt.show {
			t.Errorf("%v: row %q, want %s", tt.period, got, tt.show)
		}
		m = enter(t, m)
		if got := spotifyRow(t, m, "Automatic Refresh"); got != "Automatic Refresh "+tt.next {
			t.Errorf("%v: after Enter %q, want %s", tt.period, got, tt.next)
		}
	}
}

// A save that fails keeps the value shown and says why.
func TestSpotifyAutomaticRefreshFailedSaveChangesNothing(t *testing.T) {
	s := &fakePeriodSaver{err: errors.New("config.toml has no [spotify] section")}
	m := selectRow(t, spotifySettingsModel(t, 6*time.Hour, s, &fakeRefresh{}, CatalogStatus{}), "Automatic Refresh")
	m = enter(t, m)
	if got := spotifyRow(t, m, "Automatic Refresh"); got != "Automatic Refresh Every 6 hours" {
		t.Errorf("row %q after a failed save", got)
	}
	if view := stripAnsi(m.View().Content); !strings.Contains(view, "Automatic Refresh not changed: config.toml has no [spotify] section") {
		t.Errorf("no explanation:\n%s", view)
	}
}

// Enter on Refresh Now asks the library's refresh for Spotify alone, once,
// as r would; one already running serves it. The row follows the sync.
func TestSpotifyRefreshNowSyncsSpotify(t *testing.T) {
	r := &fakeRefresh{}
	m := spotifySettingsModel(t, 0, &fakePeriodSaver{}, r, CatalogStatus{LastSuccess: time.Now().Add(-26 * time.Hour)})
	m = selectRow(t, m, "Refresh Now")
	if got := spotifyRow(t, m, "Refresh Now"); got != "Refresh Now Synced 1d ago" {
		t.Errorf("row %q", got)
	}
	if got := libKeyLabel(m, "enter"); got != "Refresh" {
		t.Errorf("Enter is %q, want Refresh", got)
	}
	m = enter(t, m)
	if !slices.Equal(r.asked, []string{catalog.Spotify}) {
		t.Fatalf("asked %q, want Spotify once", r.asked)
	}
	updated, _ := m.Update(CatalogSyncMsg{Provider: catalog.Spotify, Phase: CatalogSyncStarted})
	m = updated.(Model)
	if got := spotifyRow(t, m, "Refresh Now"); got != "Refresh Now Syncing…" {
		t.Errorf("while syncing: row %q", got)
	}
	m = enter(t, m)
	if len(r.asked) != 1 {
		t.Errorf("Enter while syncing asked again: %q", r.asked)
	}
	updated, _ = m.Update(CatalogSyncMsg{Provider: catalog.Spotify, Phase: CatalogSyncFinished, Err: errors.New("429")})
	m = updated.(Model)
	if got := spotifyRow(t, m, "Refresh Now"); got != "Refresh Now Failed · synced 1d ago" {
		t.Errorf("after a failure: row %q", got)
	}
	updated, _ = m.Update(CatalogSyncMsg{Provider: catalog.Spotify, Phase: CatalogSyncFinished})
	m = updated.(Model)
	if got := spotifyRow(t, m, "Refresh Now"); got != "Refresh Now Synced just now" {
		t.Errorf("after a success: row %q", got)
	}
}

// Without a catalog, or before signing in, Refresh Now says so and asks
// for nothing.
func TestSpotifyRefreshNowUnavailableOrSignedOut(t *testing.T) {
	m := selectRow(t, spotifySettingsModel(t, 6*time.Hour, &fakePeriodSaver{}, nil, CatalogStatus{}), "Refresh Now")
	if got := spotifyRow(t, m, "Refresh Now"); got != "Refresh Now Unavailable" {
		t.Errorf("row %q", got)
	}
	m = enter(t, m)
	if view := stripAnsi(m.View().Content); !strings.Contains(view, "Spotify is unavailable") {
		t.Errorf("no explanation:\n%s", view)
	}

	r := &fakeRefresh{}
	m = spotifySettingsModel(t, 6*time.Hour, &fakePeriodSaver{}, r, CatalogStatus{EmptyUntilSuccess: true})
	if got := spotifyRow(t, m, "Refresh Now"); got != "Refresh Now Not synced yet" {
		t.Errorf("never synced: row %q", got)
	}
	m.lib.auth = map[string]playlist.Authenticator{catalog.Spotify: noSignIn{}}
	m.libSetNeedsAuth(catalog.Spotify, true)
	m = selectRow(t, m, "Refresh Now")
	if got := spotifyRow(t, m, "Refresh Now"); got != "Refresh Now Sign-in required" {
		t.Errorf("signed out: row %q", got)
	}
	m = enter(t, m)
	if len(r.asked) != 0 {
		t.Errorf("signed out: asked %q", r.asked)
	}
	if view := stripAnsi(m.View().Content); !strings.Contains(view, "Sign in to Spotify in the library first") {
		t.Errorf("signed out: no explanation:\n%s", view)
	}
}
