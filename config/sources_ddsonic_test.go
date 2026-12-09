package config

// ddsonic: Settings → Music Sources turns a source on or off for the next
// launch (#318): [local], [radio] and [spotify] enabled, read as Spotify's
// enabled always was. Only false turns a source off.

import (
	"errors"
	"testing"
)

func TestSourcesAreEnabledUnlessSetFalse(t *testing.T) {
	writeConfigFile(t, "[local]\nenabled = false\n[radio]\ncountry = \"DE\"\nenabled = false\n[spotify]\nclient_id = \"abc\"\nenabled = false\n")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range Sources {
		if cfg.SourceEnabled(s) {
			t.Errorf("%s enabled, want off", s)
		}
	}
	if cfg.Radio.Country != "DE" || cfg.Spotify.ClientID != "abc" || !cfg.Spotify.Enabled {
		t.Errorf("a disabled source lost its settings: %+v %+v", cfg.Radio, cfg.Spotify)
	}

	writeConfigFile(t, "[local]\nenabled = true\n")
	if cfg, err = Load(); err != nil {
		t.Fatal(err)
	}
	for _, s := range Sources {
		if !cfg.SourceEnabled(s) {
			t.Errorf("%s off, want enabled by default", s)
		}
	}
}

// SaveSourceEnabled writes the section's enabled and nothing else; Local
// and Radio get their section when the file has none, Spotify never: its
// section is its setup, which Settings does not do.
func TestSaveSourceEnabled(t *testing.T) {
	const initial = "# mine\n[spotify] # account\nclient_id = \"abc\"\n\n[radio]\ncountry = \"DE\"\n"
	path := writeConfigFile(t, initial)
	for _, s := range Sources {
		if err := SaveSourceEnabled(s, false); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	// The section writer adds a key after the section's blank lines, and
	// the file's last line ends without a newline, as it always has.
	want := "# mine\n[spotify] # account\nclient_id = \"abc\"\n\nenabled = false\n[radio]\ncountry = \"DE\"\n\nenabled = false\n[local]\nenabled = false"
	if got := readFile(t, path); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	for _, s := range Sources {
		if err := SaveSourceEnabled(s, true); err != nil {
			t.Fatalf("%s: %v", s, err)
		}
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range Sources {
		if !cfg.SourceEnabled(s) {
			t.Errorf("%s still off after saving it on", s)
		}
	}
	if cfg.Radio.Country != "DE" || cfg.Spotify.ClientID != "abc" {
		t.Errorf("saving lost settings: %+v %+v", cfg.Radio, cfg.Spotify)
	}

	writeConfigFile(t, "border = true\n")
	var noSection *NoSectionError
	if err := SaveSourceEnabled(SourceSpotify, false); !errors.As(err, &noSection) {
		t.Errorf("Spotify without [spotify]: %v, want NoSectionError", err)
	}
	if err := SaveSourceEnabled("youtube", false); err == nil {
		t.Error("an unknown source was saved")
	}
}
