package model

// ddsonic (Omakase V §16, #318): Settings → Appearance → Keyboard Hints and
// Theme. Keyboard Hints steps Full, Minimal, Off as H does, at once, and
// saves key_hints as H does (#50). Theme lists Default and every theme,
// and Enter on one saves theme and applies it at once, as the theme
// operation does. A failed save changes nothing and says why.

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/config"
	"github.com/bjarneo/cliamp/ipc"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/theme"
)

// appearanceModel is the library at Settings → Appearance, saving through
// saver, with the built-in themes alone on offer.
func appearanceModel(t *testing.T, saver ConfigSaver) Model {
	t.Helper()
	builtinThemesOnly(t)
	root := library.Menu("Music",
		library.Entry{Title: "Local", Open: library.Menu("Local")},
		library.Entry{Title: "Settings", Open: library.Settings()},
	)
	m := newLibraryModel(root)
	m.configSaver = saver
	m.themes = theme.LoadAll()
	m.themeIdx = -1
	m.SetArtworkSetting(true, nil, nil)
	m = resized(t, m, 120, 40)
	m = libPress(t, m, "G")
	m = libPress(t, m, "l")
	return openCategory(t, m, "Appearance")
}

// recordingSaves records each save in order, or fails with err.
type recordingSaves struct {
	saved []string
	err   error
}

func (s *recordingSaves) Save(key, value string) error {
	if s.err != nil {
		return s.err
	}
	s.saved = append(s.saved, key+"="+value)
	return nil
}

func TestAppearanceListsKeyboardHintsAndTheme(t *testing.T) {
	m := appearanceModel(t, &recordingSaves{})
	want := []string{"Artwork in Track Info", "Border", "Keyboard Hints", "Theme"}
	if got := titlesOf(m.libTop().entries); !slices.Equal(got, want) {
		t.Fatalf("Appearance = %q, want %q", got, want)
	}
	if got := screenRow(t, m, "Keyboard Hints"); got != "Keyboard Hints Full" {
		t.Errorf("row %q, want Full", got)
	}
	if got := screenRow(t, m, "Theme"); got != "Theme "+theme.DefaultName {
		t.Errorf("row %q, want Default", got)
	}
}

// Enter on Keyboard Hints steps Full, Minimal, Off and Full at once, as
// H does, and saves each level as key_hints, Minimal included (#50).
func TestKeyboardHintsSettingCyclesAtOnceAndSavesOffAsHDoes(t *testing.T) {
	s := &recordingSaves{}
	m := selectRow(t, appearanceModel(t, s), "Keyboard Hints")
	for i, want := range []keyHintMode{keyHintsMinimal, keyHintsOff, keyHintsFull} {
		m = enter(t, m)
		if m.keyHints != want {
			t.Fatalf("Enter %d: hints %v, want %v", i+1, m.keyHints, want)
		}
		if got := screenRow(t, m, "Keyboard Hints"); got != "Keyboard Hints "+want.String() {
			t.Errorf("Enter %d: row %q", i+1, got)
		}
		if libCrumb(m) != "Music / Settings / Appearance" {
			t.Errorf("Enter %d moved to %q", i+1, libCrumb(m))
		}
	}
	if want := []string{`key_hints="minimal"`, `key_hints="off"`, `key_hints="full"`}; !slices.Equal(s.saved, want) {
		t.Errorf("saved %q, want %q", s.saved, want)
	}
	m = enter(t, m)
	if view := stripAnsi(m.View().Content); !strings.Contains(view, "Keyboard Hints: Minimal") || strings.Contains(view, "for this session") {
		t.Errorf("the status does not say Keyboard Hints: Minimal, alone:\n%s", view)
	}
}

// A failed save keeps the hints as they are, at every level, and says why.
func TestKeyboardHintsFailedSaveChangesNothing(t *testing.T) {
	s := &recordingSaves{err: errors.New("disk full")}
	m := selectRow(t, appearanceModel(t, s), "Keyboard Hints")
	for _, from := range []keyHintMode{keyHintsFull, keyHintsMinimal, keyHintsOff} {
		m.setKeyHints(from)
		m = enter(t, m)
		if m.keyHints != from || screenRow(t, m, "Keyboard Hints") != "Keyboard Hints "+from.String() {
			t.Errorf("after a failed save from %v: hints %v, row %q", from, m.keyHints, screenRow(t, m, "Keyboard Hints"))
		}
		if view := stripAnsi(m.View().Content); !strings.Contains(view, "Keyboard Hints not changed") || !strings.Contains(view, "disk full") {
			t.Errorf("from %v: the failure is not shown:\n%s", from, view)
		}
	}
}

// Enter on Theme lists Default, then every theme A–Z, the one in effect
// marked; Enter on one saves its name, applies it at once and goes back
// to Appearance. Default saves "".
func TestThemeSettingIsChosenAndAppliedAtOnce(t *testing.T) {
	s := &recordingSaves{}
	m := selectRow(t, appearanceModel(t, s), "Theme")
	m = enter(t, m)
	if libCrumb(m) != "Music / Settings / Appearance / Theme" {
		t.Fatalf("Enter on Theme: at %q", libCrumb(m))
	}
	names := titlesOf(m.libTop().entries)
	if len(names) != len(m.themes)+1 || names[0] != theme.DefaultName || !slices.Contains(names, "nord") {
		t.Fatalf("Theme lists %q", names)
	}
	if !slices.IsSortedFunc(names[1:], func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) }) {
		t.Errorf("themes are not A–Z: %q", names[1:])
	}
	if got := screenRow(t, m, theme.DefaultName); !strings.HasSuffix(got, "Selected") {
		t.Errorf("Default row %q, want it Selected", got)
	}

	m = enter(t, selectRow(t, m, "nord"))
	if m.ThemeName() != "nord" {
		t.Errorf("theme %q, want nord applied at once", m.ThemeName())
	}
	if libCrumb(m) != "Music / Settings / Appearance" || screenRow(t, m, "Theme") != "Theme nord" {
		t.Errorf("after choosing: at %q, row %q", libCrumb(m), screenRow(t, m, "Theme"))
	}
	if view := stripAnsi(m.View().Content); !strings.Contains(view, "Theme: nord") {
		t.Errorf("the status does not name the theme:\n%s", view)
	}

	m = enter(t, selectRow(t, enter(t, selectRow(t, m, "Theme")), theme.DefaultName))
	if m.ThemeName() != theme.DefaultName {
		t.Errorf("theme %q, want Default", m.ThemeName())
	}
	if want := []string{`theme="nord"`, `theme=""`}; !slices.Equal(s.saved, want) {
		t.Errorf("saved %q, want %q", s.saved, want)
	}
}

// A failed save keeps the theme in effect, and the list, and says why.
func TestThemeSettingFailedSaveChangesNothing(t *testing.T) {
	m := appearanceModel(t, &recordingSaves{err: errors.New("disk full")})
	m = enter(t, selectRow(t, enter(t, selectRow(t, m, "Theme")), "nord"))
	if m.ThemeName() != theme.DefaultName {
		t.Errorf("theme %q after a failed save, want Default", m.ThemeName())
	}
	if libCrumb(m) != "Music / Settings / Appearance / Theme" {
		t.Errorf("a failed save left the list for %q", libCrumb(m))
	}
	if view := stripAnsi(m.View().Content); !strings.Contains(view, "Theme not changed") || !strings.Contains(view, "disk full") {
		t.Errorf("the failure is not shown:\n%s", view)
	}
}

// A theme applied at start and not saved (--start-theme) shows as the
// theme in effect; opening Theme saves nothing, and a user theme added
// since start is listed.
func TestThemeSettingShowsTheRunningThemeAndListsNewUserThemes(t *testing.T) {
	s := &recordingSaves{}
	m := appearanceModel(t, s)
	if !m.SetTheme("dracula") {
		t.Fatal("setup: no dracula")
	}
	dir := filepath.Join(os.Getenv("DDSONIC_CONFIG_DIR"), "themes")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Synthetic Mint.toml"), []byte(syntheticMint), 0o600); err != nil {
		t.Fatal(err)
	}
	m.libShowSettingValues()
	if got := screenRow(t, m, "Theme"); got != "Theme dracula" {
		t.Errorf("row %q, want the running dracula", got)
	}
	m = enter(t, selectRow(t, m, "Theme"))
	if got := screenRow(t, m, "dracula"); !strings.HasSuffix(got, "Selected") {
		t.Errorf("dracula row %q, want it Selected", got)
	}
	if !slices.Contains(titlesOf(m.libTop().entries), "Synthetic Mint") {
		t.Errorf("the new user theme is not listed: %q", titlesOf(m.libTop().entries))
	}
	if len(s.saved) != 0 {
		t.Errorf("opening Theme saved %q", s.saved)
	}
}

// syntheticMint is a user theme of six valid colors.
const syntheticMint = "accent = \"#3eb489\"\nbright_fg = \"#f0f0f0\"\nfg = \"#c0c0c0\"\ngreen = \"#3eb489\"\nyellow = \"#e0c060\"\nred = \"#e06060\"\n"

// Through config.toml itself: each save writes its own key alone, keeps
// comments and other settings, and loads back.
func TestAppearanceSettingsSaveConfigTomlInPlace(t *testing.T) {
	m := appearanceModel(t, config.SaveFunc{})
	path := filepath.Join(os.Getenv("DDSONIC_CONFIG_DIR"), "config.toml")
	before := "# synthetic profile\nvolume = -6\nhide_help_bar = false\ntheme = \"dracula\"\n\n[radio]\ncountry = \"NO\"\n"
	if err := os.WriteFile(path, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	m = enter(t, selectRow(t, enter(t, selectRow(t, m, "Theme")), "nord"))
	enter(t, enter(t, selectRow(t, m, "Keyboard Hints"))) // Minimal, then Off
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := string(data)
	for _, want := range []string{"# synthetic profile\n", "volume = -6\n", "theme = \"nord\"\n", "hide_help_bar = false\n", "key_hints = \"off\"\n", "[radio]\ncountry = \"NO\"\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("config.toml lacks %q:\n%s", want, got)
		}
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Theme != "nord" || cfg.KeyHints() != config.KeyHintsOff || cfg.Radio.Country != "NO" || cfg.Volume != -6 {
		t.Errorf("loaded theme %q, key hints %q, country %q, volume %v", cfg.Theme, cfg.KeyHints(), cfg.Radio.Country, cfg.Volume)
	}
}

// R1: the Appearance rows, and an open Theme list, show the value in
// effect however it changed: H, the theme operation (IPC and v2 job), or
// the t picker's selection and cancellation. Nothing more is saved.

func TestKeyboardHintsRowFollowsH(t *testing.T) {
	s := &recordingSaves{}
	m := selectRow(t, appearanceModel(t, s), "Keyboard Hints")
	for _, want := range []string{"Minimal", "Off", "Full"} {
		m = libPress(t, m, "H")
		if got := screenRow(t, m, "Keyboard Hints"); got != "Keyboard Hints "+want || m.keyHints.String() != want {
			t.Errorf("after H: row %q, hints %v; want %s", got, m.keyHints, want)
		}
	}
	if want := []string{`key_hints="minimal"`, `key_hints="off"`, `key_hints="full"`}; !slices.Equal(s.saved, want) {
		t.Errorf("saved %q, want %q as H saves", s.saved, want)
	}
}

func TestThemeRowFollowsTheThemeOperation(t *testing.T) {
	m := appearanceModel(t, &recordingSaves{})
	updated, _ := m.Update(ipc.ThemeMsg{Name: "alucard"})
	m = updated.(Model)
	if got := screenRow(t, m, "Theme"); got != "Theme alucard" {
		t.Errorf("after the theme operation: row %q, want alucard", got)
	}
	themeOperation(t, &m, "nord")
	if got := screenRow(t, m, "Theme"); got != "Theme nord" {
		t.Errorf("after the v2 theme job: row %q, want nord", got)
	}
}

func TestOpenThemeListFollowsTheThemeOperation(t *testing.T) {
	m := enter(t, selectRow(t, appearanceModel(t, &recordingSaves{}), "Theme"))
	updated, _ := m.Update(ipc.ThemeMsg{Name: "nord"})
	m = updated.(Model)
	if got := screenRow(t, m, "nord"); !strings.HasSuffix(got, "Selected") {
		t.Errorf("nord row %q, want it Selected", got)
	}
	if got := screenRow(t, m, theme.DefaultName); strings.HasSuffix(got, "Selected") {
		t.Errorf("Default row %q still Selected", got)
	}
}

func TestThemeRowFollowsThePicker(t *testing.T) {
	s := &recordingSaves{}
	m := appearanceModel(t, s)
	m.openThemePicker()
	m.themePicker.cursor = slices.IndexFunc(m.themes, func(th theme.Theme) bool { return th.Name == "nord" }) + 1
	m.themePickerSelect()
	if got := screenRow(t, m, "Theme"); got != "Theme nord" {
		t.Errorf("after the picker's selection: row %q, want nord", got)
	}
	m.openThemePicker()
	m.themePicker.cursor = 0
	m.themePickerApply() // previews Default
	m.themePickerCancel()
	if got := screenRow(t, m, "Theme"); got != "Theme nord" || m.ThemeName() != "nord" {
		t.Errorf("after the picker's cancellation: row %q, theme %q; want nord", got, m.ThemeName())
	}
	if want := []string{`theme="nord"`}; !slices.Equal(s.saved, want) {
		t.Errorf("saved %q, want %q", s.saved, want)
	}
}
