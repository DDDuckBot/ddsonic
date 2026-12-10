package model

// ddsonic (Omakase V §17, #318): Settings → Music Sources → Radio → Home
// Country. It starts unset; Enter lists Not set and every country, under
// its region, and Enter on one saves it, or clears it, and goes back to
// Radio. Nothing is detected or requested.

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/library"
)

// fakeCountrySaver records the codes saved, or fails with err.
type fakeCountrySaver struct {
	saved []string
	err   error
}

func (s *fakeCountrySaver) save(code string) error {
	if s.err != nil {
		return s.err
	}
	s.saved = append(s.saved, code)
	return nil
}

var testHomeCountries = []HomeCountryChoice{
	{Code: "BR", Name: "Brazil", Region: "Americas"},
	{Code: "JP", Name: "Japan", Region: "Asia"},
	{Code: "NO", Name: "Norway", Region: "Europe"},
	{Code: "AT", Name: "Austria", Region: "Europe"},
}

// homeCountryModel is radioSettingsModel with Home Country configured as
// code and saved by s.
func homeCountryModel(t *testing.T, code string, s *fakeCountrySaver, r *fakeRefresh) Model {
	t.Helper()
	root := library.Menu("Music",
		library.Entry{Title: "Local", Open: library.Menu("Local")},
		library.Entry{Title: "Settings", Open: library.Settings()},
	)
	m := newLibraryModel(root)
	m.SetRadioRefreshSetting(7*24*time.Hour, (&fakePeriodSaver{}).save)
	m.SetRadioHomeCountrySetting(code, testHomeCountries, s.save)
	m.SetCatalogSync(map[string]CatalogStatus{library.RadioDirectorySource: {}}, r.refresh)
	m = resized(t, m, 120, 60)
	m = libPress(t, m, "G")
	m = libPress(t, m, "l")
	m = openCategory(t, m, "Music Sources")
	m = selectRow(t, m, "Radio")
	m = libPress(t, m, "enter")
	return m
}

// pickerRows is the Home Country list as the screen shows it, past its
// crumb: each row's title and value, headings as they are.
func pickerRows(m Model) []string {
	var rows []string
	for _, e := range m.libTop().entries {
		rows = append(rows, strings.TrimSpace(e.Section+" / "+e.Title+" "+e.Detail))
	}
	return rows
}

func TestHomeCountryIsChosenAndClearedInSettings(t *testing.T) {
	s, r := &fakeCountrySaver{}, &fakeRefresh{}
	m := homeCountryModel(t, "", s, r)
	if got := radioRow(t, m, "Home Country"); got != "Home Country Not set" {
		t.Errorf("row %q, want Not set by default", got)
	}

	// Enter lists Not set, then every country A–Z under its region.
	m = selectRow(t, m, "Home Country")
	m = enter(t, m)
	if libCrumb(m) != "Music / Settings / Music Sources / Radio / Home Country" {
		t.Fatalf("at %q", libCrumb(m))
	}
	want := []string{
		"/ Not set Selected",
		"Americas / Brazil", "Asia / Japan",
		"Europe / Austria", "Europe / Norway",
	}
	if got := pickerRows(m); !slices.Equal(got, want) {
		t.Errorf("Home Country lists %q, want %q", got, want)
	}

	// Enter on Norway saves it and goes back to Radio, which shows it.
	m = selectRow(t, m, "Norway")
	m = enter(t, m)
	if libCrumb(m) != "Music / Settings / Music Sources / Radio" {
		t.Fatalf("after choosing, at %q", libCrumb(m))
	}
	if got := radioRow(t, m, "Home Country"); got != "Home Country Norway" {
		t.Errorf("row %q after choosing Norway", got)
	}
	if view := stripAnsi(m.View().Content); !strings.Contains(view, "Home Country: Norway") {
		t.Errorf("no status:\n%s", view)
	}

	// The list marks it; Not set clears it.
	m = selectRow(t, m, "Home Country")
	m = enter(t, m)
	if got := pickerRows(m); !slices.Contains(got, "Europe / Norway Selected") || slices.Contains(got, "/ Not set Selected") {
		t.Errorf("Home Country lists %q, want Norway selected", got)
	}
	m = selectRow(t, m, "Not set")
	m = enter(t, m)
	if got := radioRow(t, m, "Home Country"); got != "Home Country Not set" {
		t.Errorf("row %q after clearing", got)
	}
	if want := []string{"NO", ""}; !slices.Equal(s.saved, want) {
		t.Errorf("saved %q, want %q", s.saved, want)
	}
	if len(r.asked) != 0 {
		t.Errorf("Home Country asked for refreshes %q", r.asked)
	}
}

// A configured country shows by name; one that cannot be saved stays as
// it was, and the status says why.
func TestHomeCountryFailedSaveKeepsTheCountry(t *testing.T) {
	s := &fakeCountrySaver{err: errors.New("disk full")}
	m := homeCountryModel(t, "no", s, &fakeRefresh{})
	if got := radioRow(t, m, "Home Country"); got != "Home Country Norway" {
		t.Errorf("row %q, want the configured Norway", got)
	}
	m = selectRow(t, m, "Home Country")
	m = enter(t, m)
	m = selectRow(t, m, "Japan")
	m = enter(t, m)
	if view := stripAnsi(m.View().Content); !strings.Contains(view, "Home Country not changed: disk full") {
		t.Errorf("no error:\n%s", view)
	}
	m = libPress(t, m, "h")
	if got := radioRow(t, m, "Home Country"); got != "Home Country Norway" {
		t.Errorf("row %q after a failed save", got)
	}
}

// ddsonic (#329): Home Country is a long list, which / filters; Enter on a
// match chooses it as from the whole list. Settings' menus do not filter:
// / there opens Search.
func TestHomeCountryFilters(t *testing.T) {
	s, r := &fakeCountrySaver{}, &fakeRefresh{}
	m := homeCountryModel(t, "", s, r)
	if got := libKeyLabel(m, "/"); got != "" { // #329: a menu has no /
		t.Errorf("/ in Settings' Radio menu is %q, want no / key", got)
	}
	m = selectRow(t, m, "Home Country")
	m = enter(t, m)
	m = typeText(t, libPress(t, m, "/"), "nor")
	if got := pickerRows(m); strings.Join(got, ",") != "Europe / Norway" {
		t.Fatalf("filtered Home Country = %q", got)
	}
	m = libPress(t, m, "enter")
	if len(s.saved) != 1 || s.saved[0] != "NO" {
		t.Fatalf("saved %q, want NO", s.saved)
	}
	if got := radioRow(t, m, "Home Country"); got != "Home Country Norway" {
		t.Errorf("row %q after choosing", got)
	}
}
