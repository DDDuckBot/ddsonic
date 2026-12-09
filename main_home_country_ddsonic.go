package main

// ddsonic (Omakase V §17, #318): Settings → Music Sources → Radio → Home
// Country, wired to [radio] country and the running radio provider. Kept
// in its own file so upstream merges stay conflict-free.

import (
	"github.com/bjarneo/cliamp/external/radio"
	"github.com/bjarneo/cliamp/ui/model"
)

// setRadioHomeCountry sets up m's Home Country: configured is [radio]
// country as loaded, the choices every country the provider names without
// the network, and a change is saved by save and then made rp's home
// country at once. A failed save changes neither. Nothing is requested.
func setRadioHomeCountry(m *model.Model, rp *radio.Provider, configured string, save func(code string) error) {
	countries := radio.Countries()
	choices := make([]model.HomeCountryChoice, len(countries))
	for i, c := range countries {
		choices[i] = model.HomeCountryChoice{Code: c.Code, Name: c.Name, Region: radio.Region(c.Code)}
	}
	m.SetRadioHomeCountrySetting(configured, choices, func(code string) error {
		if err := save(code); err != nil {
			return err
		}
		rp.SetHomeCountry(code)
		return nil
	})
}
