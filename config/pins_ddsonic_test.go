package config

// ddsonic: #319. The Library's pins are the root library_pins key.

import (
	"slices"
	"testing"
)

// SaveLibraryPins writes the root library_pins key alone, and the next
// launch reads the pins back in order; an empty list reads as none.
func TestLibraryPinsSaveAndLoad(t *testing.T) {
	path := writeConfigFile(t, "# mine\nborder = false\n[radio]\ncountry = \"DE\"\n")
	if err := SaveLibraryPins([]string{"sounds/ambient-sounds", "radio"}); err != nil {
		t.Fatal(err)
	}
	want := "# mine\nborder = false\nlibrary_pins = [\"sounds/ambient-sounds\", \"radio\"]\n[radio]\ncountry = \"DE\"\n"
	if got := readFile(t, path); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Ddsonic.LibraryPins; !slices.Equal(got, []string{"sounds/ambient-sounds", "radio"}) {
		t.Errorf("pins = %q", got)
	}

	if err := SaveLibraryPins(nil); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, path); got != "# mine\nborder = false\nlibrary_pins = []\n[radio]\ncountry = \"DE\"\n" {
		t.Errorf("got\n%s", got)
	}
	if cfg, err = Load(); err != nil || cfg.Ddsonic.LibraryPins != nil {
		t.Errorf("pins = %q, %v; want none", cfg.Ddsonic.LibraryPins, err)
	}
}

// A library_pins that is not an array of strings reads as no pins.
func TestLibraryPinsOfAnotherTypeReadAsNone(t *testing.T) {
	for _, body := range []string{"library_pins = \"radio\"\n", "library_pins = [1, 2]\n", "library_pins = true\n"} {
		writeConfigFile(t, body)
		cfg, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Ddsonic.LibraryPins != nil {
			t.Errorf("%q read as %q", body, cfg.Ddsonic.LibraryPins)
		}
	}
}
