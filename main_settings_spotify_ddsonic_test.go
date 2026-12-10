package main

// ddsonic (#318): Settings → Music Sources → Spotify, as main wires it, over
// the real catalog runtime, sync engine and SQLite catalog, with a synthetic
// Spotify account in place of the network; nothing leaves the process.
// Changing Automatic Refresh saves [spotify] refresh and sends nothing;
// Manual only applies at once (no automatic retry), an interval at the next
// launch. Refresh Now is the runtime's own sync of Spotify, the one r asks
// for.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/config"
)

// startSpotifySettings starts a signed-in home over a fresh catalog with
// config.toml holding initial, lets its startup sync finish, and opens
// Settings → Music Sources → Spotify with Automatic Refresh as main wires
// it.
func startSpotifySettings(t *testing.T, initial string, period time.Duration) (*signInHome, *spotifyAccount, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("DDSONIC_CONFIG_DIR", filepath.Join(home, "config"))
	path := filepath.Join(home, "config", "config.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}
	account := &spotifyAccount{liked: []catalog.TrackRecord{likedTrack("tr-1", "Liked One")}}
	h := startSignInHome(t, filepath.Join(t.TempDir(), "library.db"), account, &signInSpotify{fakePlayer: fakePlayer{"Spotify"}, account: account})
	t.Cleanup(h.rt.close)
	if err := h.syncEnds(); err != nil {
		t.Fatalf("the startup sync failed: %v", err)
	}
	h.m.SetSpotifyRefreshSetting(period, h.rt.spotifyRefreshSaver(config.SaveSpotifyRefresh))
	for range 12 {
		if strings.Contains(h.screen(), "> Settings") {
			break
		}
		h.press("j")
	}
	h.open("Settings")
	h.open("Music Sources")
	h.open("Spotify")
	return h, account, path
}

// spotifySync is Spotify's manual flag and whether a retry is armed.
func (h *signInHome) spotifySync() (manual, retrying bool) {
	h.rt.mu.Lock()
	defer h.rt.mu.Unlock()
	ps := h.rt.providers[catalog.Spotify]
	return ps.manual, ps.retry != nil
}

func TestSettingsSpotifyChangesSendNothing(t *testing.T) {
	const initial = "volume = -3\n\n[spotify]\nclient_id = \"synthetic\"\n"
	home, account, path := startSpotifySettings(t, initial, config.DefaultSpotifyRefresh)
	home.want("Settings → Spotify", []string{"Automatic Refresh", "Every 6 hours", "Refresh Now", "Synced just now"},
		"Spotify syncs at launch") // no note above the rows (#318)

	// A failed sync arms the runtime's automatic retry (an hour away here).
	account.edit(func() { account.unavailable = errors.New("503") })
	home.rt.refresh(catalog.Spotify)
	if err := home.syncEnds(); err == nil {
		t.Fatal("the failing sync succeeded")
	}
	if manual, retrying := home.spotifySync(); manual || !retrying {
		t.Fatalf("after a failure: manual %v, retrying %v; want an automatic retry", manual, retrying)
	}
	account.edit(func() { account.unavailable = nil })

	reads := account.callCount()
	h := time.Hour
	for i, tt := range []struct {
		label, value, status string
		period               time.Duration
	}{
		{"Every 12 hours", `"12h"`, "Automatic Refresh: Every 12 hours at next launch", 12 * h},
		{"Daily", `"24h"`, "Automatic Refresh: Daily at next launch", 24 * h},
		{"Manual only", `"off"`, "Automatic Refresh: Manual only", 0},
		{"Every 2 hours", `"2h"`, "Automatic Refresh: Every 2 hours at next launch", 2 * h},
		{"Every 4 hours", `"4h"`, "Automatic Refresh: Every 4 hours at next launch", 4 * h},
		{"Every 6 hours", `"6h"`, "Automatic Refresh: Every 6 hours", 6 * h},
	} {
		home.press("enter")
		home.want("after choosing "+tt.label, []string{"Automatic Refresh", tt.label, tt.status})
		data, err := os.ReadFile(path)
		// Added after the section's last line, as saveSectionValue adds a
		// key, then replaced in place.
		if want := initial + "\nrefresh = " + tt.value; err != nil || string(data) != want {
			t.Fatalf("%s: config.toml = %q, %v; want %q", tt.label, data, err, want)
		}
		if cfg, err := config.Load(); err != nil || !cfg.Spotify.IsSet() || cfg.Ddsonic.SpotifyRefresh != tt.period {
			t.Fatalf("%s: Load = %v, Spotify set %v, %v", tt.label, cfg.Ddsonic.SpotifyRefresh, cfg.Spotify.IsSet(), err)
		}
		// Manual only applies at once: the pending retry is dropped, and
		// leaving Manual only does not arm one.
		manual, retrying := home.spotifySync()
		if manual != (tt.period == 0) || retrying != (i < 2) {
			t.Fatalf("%s: manual %v, retrying %v", tt.label, manual, retrying)
		}
		if tt.period == 0 {
			// A retry timer that fired as the choice was made asks for a
			// background sync: manual only, it sends nothing.
			home.rt.sync(catalog.Spotify)
		}
	}
	time.Sleep(50 * time.Millisecond)
	if n := account.callCount() - reads; n != 0 {
		t.Fatalf("changing Automatic Refresh read the account %d times, want none", n)
	}

	// Refresh Now is the runtime's sync of Spotify.
	home.press("j", "j", "enter") // past Enabled
	if err := home.syncEnds(); err != nil {
		t.Fatalf("Refresh Now's sync failed: %v", err)
	}
	if account.callCount() == reads {
		t.Fatal("Refresh Now read nothing")
	}
	home.want("after Refresh Now", []string{"Refresh Now", "Synced just now"})
}

// Without a [spotify] section, Automatic Refresh does not add one (it would
// turn Spotify on): nothing is saved or applied, and the status says why.
func TestSettingsSpotifyNotSetUpSavesNothing(t *testing.T) {
	const initial = "volume = -3\n"
	h, account, path := startSpotifySettings(t, initial, config.DefaultSpotifyRefresh)
	reads := account.callCount()
	h.press("enter")
	h.want("after Enter", []string{"Every 6 hours", "Automatic Refresh not changed: config.toml has no [spotify] section"}, "Every 12 hours")
	if data, err := os.ReadFile(path); err != nil || string(data) != initial {
		t.Fatalf("config.toml = %q, %v; want it unchanged", data, err)
	}
	if manual, _ := h.spotifySync(); manual {
		t.Error("a refused save applied Manual only")
	}
	for range 3 { // each Enter tries Every 12 hours again, and is refused
		h.press("enter")
	}
	if manual, _ := h.spotifySync(); manual || account.callCount() != reads {
		t.Errorf("refused saves: manual %v, %d reads", manual, account.callCount()-reads)
	}
}
