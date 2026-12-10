package config

// ddsonic: Settings → Music Sources → Spotify → Automatic Refresh writes
// [spotify] refresh (#318), and never the [spotify] section itself, whose
// presence turns Spotify on.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Automatic Refresh writes [spotify] refresh and nothing else, in whole
// hours or "off", and Load reads each back; client_id, comments and other
// sections stay as they were.
func TestSpotifyRefreshWritesItsSectionEntry(t *testing.T) {
	const initial = "# mine\nborder = false\n\n[spotify] # account\nclient_id = \"abc\" # app\nrefresh = \"3h\"\n\n[radio]\ndirectory_refresh = \"off\"\n"
	path := writeConfigFile(t, initial)
	for _, tt := range []struct {
		period time.Duration
		value  string
	}{
		{2 * time.Hour, `"2h"`},
		{12 * time.Hour, `"12h"`},
		{24 * time.Hour, `"24h"`},
		{0, `"off"`},
		{6 * time.Hour, `"6h"`},
	} {
		if err := SaveSpotifyRefresh(tt.period); err != nil {
			t.Fatal(err)
		}
		want := "# mine\nborder = false\n\n[spotify] # account\nclient_id = \"abc\" # app\nrefresh = " + tt.value +
			"\n\n[radio]\ndirectory_refresh = \"off\"\n"
		if got := readFile(t, path); got != want {
			t.Fatalf("%v: got\n%s\nwant\n%s", tt.period, got, want)
		}
		cfg, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Ddsonic.SpotifyRefresh != tt.period || cfg.Spotify.ClientID != "abc" || !cfg.Spotify.IsSet() || cfg.Ddsonic.RadioDirectoryRefresh != 0 {
			t.Errorf("%v: Load = %v, client %q, set %v, radio %v", tt.period, cfg.Ddsonic.SpotifyRefresh, cfg.Spotify.ClientID, cfg.Spotify.IsSet(), cfg.Ddsonic.RadioDirectoryRefresh)
		}
	}
}

// A [spotify] without refresh gets it after the section's last line.
func TestSpotifyRefreshAddsItsKeyToTheSection(t *testing.T) {
	path := writeConfigFile(t, "[spotify]\nbitrate = 160\n[radio]\ncountry = \"DE\"\n")
	if err := SaveSpotifyRefresh(4 * time.Hour); err != nil {
		t.Fatal(err)
	}
	if got, want := readFile(t, path), "[spotify]\nbitrate = 160\nrefresh = \"4h\"\n[radio]\ncountry = \"DE\"\n"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

// Without a [spotify] section Spotify is not set up, and saving refresh
// would set it up: it is refused, the file unchanged, and no file created.
// A period Load would not accept, and a [spotify] held inline, are refused
// unwritten too.
func TestSpotifyRefreshRefusesWithoutWriting(t *testing.T) {
	for _, tt := range []struct {
		initial string
		period  time.Duration
	}{
		{"volume = -3\n\n[radio]\ncountry = \"DE\"\n", 6 * time.Hour},
		{"", 6 * time.Hour},
		{"[spotify]\nrefresh = \"6h\"\n", time.Hour},
		{"[spotify]\nrefresh = \"6h\"\n", 2*time.Hour + 30*time.Minute},
		{"[spotify]\nrefresh = \"6h\"\n", -6 * time.Hour},
		{"spotify = { client_id = \"abc\" }\n", 6 * time.Hour},
	} {
		path := writeConfigFile(t, tt.initial)
		err := SaveSpotifyRefresh(tt.period)
		if err == nil {
			t.Errorf("%q, %v: saved", tt.initial, tt.period)
		}
		var none *NoSectionError
		if noSection := !strings.Contains(tt.initial, "spotify"); noSection != errors.As(err, &none) {
			t.Errorf("%q, %v: %v; want a NoSectionError: %v", tt.initial, tt.period, err, noSection)
		}
		if got := readFile(t, path); got != tt.initial {
			t.Errorf("%q, %v: file became %q", tt.initial, tt.period, got)
		}
	}
	dir := filepath.Join(t.TempDir(), "none")
	t.Setenv("DDSONIC_CONFIG_DIR", dir)
	var none *NoSectionError
	if err := SaveSpotifyRefresh(6 * time.Hour); !errors.As(err, &none) || err.Error() != "config.toml has no [spotify] section" {
		t.Errorf("no config.toml: %v", err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("no config.toml: its folder was created (%v)", err)
	}
}
