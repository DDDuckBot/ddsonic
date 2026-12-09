package model

// ddsonic: Settings → Music Sources → Spotify (#318). Automatic Refresh is
// [spotify] refresh: Enter steps through Every 2, 4, 6 and 12 hours, Daily
// and Manual only and saves the choice. Spotify has no schedule while
// ddsonic runs: a launch syncs it when its last sync is older than the
// period, so an interval applies from the next launch. Manual only also
// applies at once, through main's save: a failed sync is no longer retried
// automatically (catalogRuntime.spotifyRefreshSaver). A change sends
// nothing. Refresh Now shows Spotify's sync status as the library keeps it
// (libSync) and, on Enter only, asks the library's own refresh for Spotify
// alone: the sync r asks for on Spotify, coalesced with one running and
// subject to the provider's own waits. Opening Settings asks for nothing.

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/bjarneo/cliamp/catalog"
)

// spotifyRefreshChoices are Automatic Refresh's values, in the order Enter
// steps through them: most frequent first, then 0, Manual only. Every 6
// hours is the default (config.DefaultSpotifyRefresh), and 2 hours the
// minimum.
var spotifyRefreshChoices = []time.Duration{2 * time.Hour, 4 * time.Hour, 6 * time.Hour, 12 * time.Hour, 24 * time.Hour, 0}

// libSpotifyRefreshSetting is Automatic Refresh: the saved period.
type libSpotifyRefreshSetting struct {
	// period is [spotify] refresh as config.toml holds it, then as last
	// saved; 0 is manual only.
	period time.Duration
	// launched is the period this launch read: a different interval
	// applies at the next launch.
	launched time.Duration
	// save persists a new period; nil persists nothing.
	save func(time.Duration) error
}

// SetSpotifyRefreshSetting sets up Automatic Refresh: period is [spotify]
// refresh as loaded (0 for manual only), save what persists a change made
// in Settings, and applies what of it can apply at once.
func (m *Model) SetSpotifyRefreshSetting(period time.Duration, save func(time.Duration) error) {
	m.lib.spotifyRefresh = libSpotifyRefreshSetting{period: period, launched: period, save: save}
}

// spotifyRefreshLabel is a period as Automatic Refresh shows it; a valid
// period set by hand shows as it is.
func spotifyRefreshLabel(d time.Duration) string {
	const day = 24 * time.Hour
	switch {
	case d == 0:
		return "Manual only"
	case d == day:
		return "Daily"
	case d%day == 0:
		return fmt.Sprintf("Every %d days", d/day)
	case d%time.Hour == 0:
		return fmt.Sprintf("Every %d hours", d/time.Hour)
	}
	return "Every " + strings.TrimSuffix(d.String(), "0s")
}

// nextSpotifyRefresh is the choice Enter moves to from d: the next in
// spotifyRefreshChoices, or, from a period configured by hand, the
// shortest choice longer than it (Manual only past the longest).
func nextSpotifyRefresh(d time.Duration) time.Duration {
	if i := slices.Index(spotifyRefreshChoices, d); i >= 0 {
		return spotifyRefreshChoices[(i+1)%len(spotifyRefreshChoices)]
	}
	for _, c := range spotifyRefreshChoices {
		if c > d {
			return c
		}
	}
	return 0
}

// libToggleSpotifyRefresh saves Automatic Refresh's next value. A failed
// save keeps the value it had.
func (m *Model) libToggleSpotifyRefresh() {
	s := &m.lib.spotifyRefresh
	next := nextSpotifyRefresh(s.period)
	if s.save != nil {
		if err := s.save(next); err != nil {
			m.status.Errorf(statusTTLDefault, "Automatic Refresh not changed: %s", err)
			return
		}
	}
	s.period = next
	m.libShowSettingValues()
	m.status.Showf(statusTTLMedium, "Automatic Refresh: %s", m.libSpotifyRefreshValue())
}

// libSpotifyRefreshValue is Automatic Refresh's row value: an interval
// other than this launch's is marked, as it applies at the next launch;
// Manual only applies at once.
func (m Model) libSpotifyRefreshValue() string {
	s := m.lib.spotifyRefresh
	return atNextLaunch(spotifyRefreshLabel(s.period), s.period != 0 && s.period != s.launched)
}

// libSpotifySyncStatus is Refresh Now's value: Spotify's sync as the
// library knows it.
func (m Model) libSpotifySyncStatus() string {
	st := m.lib.sync[catalog.Spotify]
	switch {
	case st == nil || m.lib.refresh == nil:
		return "Unavailable"
	case st.needsAuth:
		return "Sign-in required"
	case st.running:
		return "Syncing…"
	case st.lastErr != "" && !st.lastSuccess.IsZero():
		return "Failed · synced " + syncAge(time.Since(st.lastSuccess))
	case st.lastErr != "":
		return "Failed · not synced yet"
	case !st.lastSuccess.IsZero():
		return "Synced " + syncAge(time.Since(st.lastSuccess))
	}
	return "Not synced yet"
}

// libRefreshSpotify asks for Spotify's sync now, unless one is running,
// which serves it, or Spotify is waiting for a sign-in, which syncs it.
func (m *Model) libRefreshSpotify() {
	st := m.lib.sync[catalog.Spotify]
	switch {
	case st == nil || m.lib.refresh == nil:
		m.status.Errorf(statusTTLDefault, "Spotify is unavailable")
	case st.needsAuth:
		m.status.Errorf(statusTTLDefault, "Sign in to Spotify in the library first")
	case st.running:
		m.status.Showf(statusTTLDefault, "Spotify is already syncing")
	default:
		m.status.Showf(statusTTLDefault, "Syncing Spotify…")
		m.lib.refresh(catalog.Spotify) // starts it in the background
	}
}
