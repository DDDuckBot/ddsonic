package config

// ddsonic: Settings → Appearance → Border and Settings → General → Auto Play
// write their canonical root keys, border and auto_play (#318).

import (
	"errors"
	"testing"
)

// Border and Auto Play write their root entries and nothing else: comments,
// a legacy [ddsonic] border, unknown keys and other sections' keys of the
// same name stay as they were, byte for byte. The next launch reads them.
func TestBorderAndAutoPlayWriteCanonicalRootEntries(t *testing.T) {
	const initial = "# mine\nvolume = -3 # quiet\n\n[ddsonic] # legacy, kept\nborder = true\n\n" +
		"[radio]\ncountry = \"DE\"\nmystery = 1\n[lastfm]\nauto_play = true\n"
	path := writeConfigFile(t, initial)
	if err := SaveBorder(false); err != nil {
		t.Fatal(err)
	}
	if err := SaveAutoPlay(true); err != nil {
		t.Fatal(err)
	}
	want := "# mine\nvolume = -3 # quiet\n\nborder = false\nauto_play = true\n[ddsonic] # legacy, kept\nborder = true\n\n" +
		"[radio]\ncountry = \"DE\"\nmystery = 1\n[lastfm]\nauto_play = true\n"
	if got := readFile(t, path); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Ddsonic.Border || !cfg.AutoPlay {
		t.Errorf("next launch: border %v, auto_play %v; want border off, auto-play on", cfg.Ddsonic.Border, cfg.AutoPlay)
	}

	// An existing root entry is replaced where it is, its comment kept.
	path = writeConfigFile(t, "auto_play = true # mine\nborder = false\n[spotify]\nbitrate = 160\n")
	if err := SaveAutoPlay(false); err != nil {
		t.Fatal(err)
	}
	if err := SaveBorder(true); err != nil {
		t.Fatal(err)
	}
	if got, want := readFile(t, path), "auto_play = false # mine\nborder = true\n[spotify]\nbitrate = 160\n"; got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// A border or auto_play the file holds as a table is refused, and the file
// is left as it was.
func TestBorderAndAutoPlayRefusalsLeaveTheFile(t *testing.T) {
	for _, tt := range []struct{ name, initial string }{
		{"an inline table", "border = { on = true }\nauto_play = { on = true }\n"},
		{"a table", "[border]\non = true\n[auto_play]\non = true\n"},
		{"a dotted key", "border.on = true\nauto_play.on = true\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := writeConfigFile(t, tt.initial)
			for name, save := range map[string]func(bool) error{"border": SaveBorder, "auto_play": SaveAutoPlay} {
				var table *TableSettingError
				if err := save(false); !errors.As(err, &table) {
					t.Errorf("%s: err = %v, want the table refused", name, err)
				}
			}
			if got := readFile(t, path); got != tt.initial {
				t.Errorf("the file changed:\n%s", got)
			}
		})
	}
}

// The saved auto_play is a default: --auto-play and --no-auto-play still
// decide this launch, and the next launch without either reads the file.
func TestAutoPlaySavedDefaultYieldsToTheCommandLine(t *testing.T) {
	writeConfigFile(t, "")
	if err := SaveAutoPlay(true); err != nil {
		t.Fatal(err)
	}
	off, on := false, true
	for _, tt := range []struct {
		name string
		flag *bool
		want bool
	}{
		{"no flag", nil, true},
		{"--no-auto-play", &off, false},
		{"--auto-play", &on, true},
	} {
		cfg, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		Overrides{Play: tt.flag}.Apply(&cfg)
		if cfg.AutoPlay != tt.want {
			t.Errorf("%s over auto_play = true: AutoPlay %v, want %v", tt.name, cfg.AutoPlay, tt.want)
		}
	}
	if err := SaveAutoPlay(false); err != nil {
		t.Fatal(err)
	}
	cfg, _ := Load()
	Overrides{Play: &on}.Apply(&cfg)
	if !cfg.AutoPlay {
		t.Error("--auto-play over auto_play = false: AutoPlay off")
	}
}
