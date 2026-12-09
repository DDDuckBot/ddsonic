package model

// ddsonic (Omakase V §17, #318): Settings → Music Sources → Radio → Home
// Country, [radio] country. It is unset by default and only ever what the
// listener chose: nothing works out where they are. Enter lists Not set,
// then every country A–Z under its region, as the provider names them
// without the network; Enter on one saves it (main's save also makes it
// the radio provider's home country at once) and goes back to Radio. A
// change requests nothing: Countries lists its home country first at its
// next open.

import (
	"cmp"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/library"
)

// HomeCountryChoice is a country Home Country can be: its ISO 3166-1
// alpha-2 Code, its Name and the Region it is listed under.
type HomeCountryChoice struct {
	Code, Name, Region string
}

// libHomeCountrySetting is Home Country: the saved choice.
type libHomeCountrySetting struct {
	// code is the home country's code, "" while unset.
	code string
	// choices are the countries it can be.
	choices []HomeCountryChoice
	// save persists a new code, "" to clear it; nil persists nothing.
	save func(code string) error
}

// homeCountryChoicePrefix starts the setting of a row of the Home Country
// list; the code follows, none for Not set.
const homeCountryChoicePrefix = library.SettingRadioHomeCountry + "="

// homeCountryNotSet is Home Country's value while unset.
const homeCountryNotSet = "Not set"

// homeCountryOther heads the countries no region is known for.
const homeCountryOther = "Other"

// SetRadioHomeCountrySetting sets up Home Country: code is [radio]
// country as loaded, choices the countries it can be, save what persists
// a change made in Settings and applies it to the radio provider. A code
// none of choices has (an old "none") is Not set.
func (m *Model) SetRadioHomeCountrySetting(code string, choices []HomeCountryChoice, save func(code string) error) {
	choices = slices.Clone(choices)
	slices.SortStableFunc(choices, func(a, b HomeCountryChoice) int {
		return cmp.Or(cmp.Compare(homeCountrySection(a), homeCountrySection(b)), cmp.Compare(a.Name, b.Name))
	})
	m.lib.homeCountry = libHomeCountrySetting{choices: choices, save: save}
	m.lib.homeCountry.code = m.libHomeCountryChoice(code).Code
}

// homeCountrySection is the heading c is listed under: its region, the
// countries of no known region last.
func homeCountrySection(c HomeCountryChoice) string {
	if c.Region == "" {
		return "￿" + homeCountryOther
	}
	return c.Region
}

// libHomeCountryChoice is the choice of code, the zero choice when none
// is.
func (m Model) libHomeCountryChoice(code string) HomeCountryChoice {
	code = strings.ToUpper(strings.TrimSpace(code))
	if code == "" {
		return HomeCountryChoice{}
	}
	i := slices.IndexFunc(m.lib.homeCountry.choices, func(c HomeCountryChoice) bool { return c.Code == code })
	if i < 0 {
		return HomeCountryChoice{}
	}
	return m.lib.homeCountry.choices[i]
}

// libHomeCountryLabel is Home Country's value: the country's name, or Not
// Set.
func (m Model) libHomeCountryLabel() string {
	if c := m.libHomeCountryChoice(m.lib.homeCountry.code); c.Code != "" {
		return c.Name
	}
	return homeCountryNotSet
}

// homeCountryChoiceCode is the code a Home Country list row's setting
// chooses ("" for Not set), and whether setting is such a row.
func homeCountryChoiceCode(setting string) (string, bool) {
	return strings.CutPrefix(setting, homeCountryChoicePrefix)
}

// libHomeCountryChoiceValue marks the row of the choice in effect.
func (m Model) libHomeCountryChoiceValue(code string) string {
	if code == m.lib.homeCountry.code {
		return "Selected"
	}
	return ""
}

// libHomeCountryLevel is the Home Country list: Not set, then every
// choice under its region.
func (m Model) libHomeCountryLevel() library.Level {
	entries := []library.Entry{homeCountryRow("", homeCountryNotSet, "")}
	for _, c := range m.lib.homeCountry.choices {
		entries = append(entries, homeCountryRow(c.Code, c.Name, cmp.Or(c.Region, homeCountryOther)))
	}
	return library.List("Home Country", entries...) // filters (#329)
}

// homeCountryRow is the Home Country list's row choosing code.
func homeCountryRow(code, title, section string) library.Entry {
	setting := homeCountryChoicePrefix + code
	return library.Entry{ID: "setting:" + setting, Title: title, Section: section,
		Intent: library.IntentSetting, Setting: setting}
}

// libChooseHomeCountry saves code as Home Country ("" clears it), then
// goes back to Radio, which shows it. A failed save keeps the country in
// effect, and the list, and says why.
func (m *Model) libChooseHomeCountry(code string) tea.Cmd {
	s := &m.lib.homeCountry
	if s.save != nil {
		if err := s.save(code); err != nil {
			m.status.Errorf(statusTTLDefault, "Home Country not changed: %s", err)
			return nil
		}
	}
	s.code = code
	m.libShowSettingValues()
	m.status.Showf(statusTTLMedium, "Home Country: %s", m.libHomeCountryLabel())
	return m.libraryPop()
}
