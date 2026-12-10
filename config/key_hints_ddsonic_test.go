package config

// ddsonic (#50, Final Feathers §4): the hint bar's level, Full, Minimal or
// Off, is the root key_hints. A file without it keeps the legacy
// hide_help_bar: true is Off, anything else Full. --help-bar and
// --no-help-bar decide over both for one launch.

import "testing"

// key_hints decides when it holds a level, in any case and wherever it sits
// beside hide_help_bar; otherwise hide_help_bar does, as before.
func TestKeyHintsLoadAndLegacyPrecedence(t *testing.T) {
	for _, tt := range []struct{ text, want string }{
		{"", KeyHintsFull},
		{"hide_help_bar = false\n", KeyHintsFull},
		{"hide_help_bar = true\n", KeyHintsOff},
		{`key_hints = "minimal"` + "\n", KeyHintsMinimal},
		{`key_hints = "Off"` + "\n", KeyHintsOff},
		{"hide_help_bar = true\n" + `key_hints = "full"` + "\n", KeyHintsFull},
		{`key_hints = "minimal"` + "\nhide_help_bar = true\n", KeyHintsMinimal},
		{"hide_help_bar = false\n" + `key_hints = "off"` + "\n", KeyHintsOff},
		{"hide_help_bar = true\n" + `key_hints = "tiny"` + "\n", KeyHintsOff},
		{`key_hints = "tiny"` + "\n", KeyHintsFull},
		{`key_hints = ""` + "\nhide_help_bar = true\n", KeyHintsOff},
		{"key_hints = true\n", KeyHintsFull},
	} {
		if got := loadText(t, tt.text).KeyHints(); got != tt.want {
			t.Errorf("%q: key hints %q, want %q", tt.text, got, tt.want)
		}
	}
}

// --help-bar shows the bar Full and --no-help-bar hides it for one launch,
// whatever key_hints or hide_help_bar hold; without either flag the file
// decides.
func TestHelpBarFlagsDecideOverKeyHints(t *testing.T) {
	show, hide := false, true
	for _, tt := range []struct {
		text string
		flag *bool
		want string
	}{
		{`key_hints = "minimal"` + "\n", &show, KeyHintsFull},
		{`key_hints = "off"` + "\n", &show, KeyHintsFull},
		{"hide_help_bar = true\n", &show, KeyHintsFull},
		{`key_hints = "minimal"` + "\n", &hide, KeyHintsOff},
		{`key_hints = "full"` + "\n", &hide, KeyHintsOff},
		{`key_hints = "minimal"` + "\n", nil, KeyHintsMinimal},
	} {
		cfg := loadText(t, tt.text)
		Overrides{HideHelpBar: tt.flag}.Apply(&cfg)
		if got := cfg.KeyHints(); got != tt.want {
			t.Errorf("%q with flag %v: key hints %q, want %q", tt.text, tt.flag, got, tt.want)
		}
	}
}

// Each level saves as key_hints alone, the rest of the file kept, a legacy
// hide_help_bar included, and the next launch reads it back.
func TestKeyHintsSaveEachLevelDurably(t *testing.T) {
	before := "# mine\nhide_help_bar = true\nvolume = -3 # quiet\n[radio]\ncountry = \"DE\"\n"
	path := writeConfigFile(t, before)
	for _, level := range []string{KeyHintsMinimal, KeyHintsFull, KeyHintsOff} {
		if err := Save("key_hints", `"`+level+`"`); err != nil {
			t.Fatal(err)
		}
		want := "# mine\nhide_help_bar = true\nvolume = -3 # quiet\nkey_hints = \"" + level + "\"\n[radio]\ncountry = \"DE\"\n"
		if got := readFile(t, path); got != want {
			t.Fatalf("%s: got\n%s\nwant\n%s", level, got, want)
		}
		cfg, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		if got := cfg.KeyHints(); got != level {
			t.Errorf("next launch after saving %s: %q", level, got)
		}
	}
}
