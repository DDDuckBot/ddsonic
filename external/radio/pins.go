package radio

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/bjarneo/cliamp/internal/appdir"
	"github.com/bjarneo/cliamp/internal/tomlutil"
)

const pinsFile = "radio_countries.toml"

// Place is a country, or a region within one, that the listener has pinned.
// State is empty for a whole country.
type Place struct {
	Code  string // ISO 3166-1 alpha-2
	Name  string // display name, e.g. "Norway" or "Oslo, Norway"
	State string
}

// ID is the stable identifier a Place is addressed by: "NO" for a country,
// "NO/Oslo" for a region within one.
func (p Place) ID() string {
	if p.State == "" {
		return p.Code
	}
	return p.Code + "/" + p.State
}

// parsePlaceID is the inverse of Place.ID. It returns ok=false for anything
// that does not start with a usable country code.
func parsePlaceID(id string) (code, state string, ok bool) {
	code, state, _ = strings.Cut(id, "/")
	code = normalizeCountryCode(code)
	if code == "" {
		return "", "", false
	}
	return code, strings.TrimSpace(state), true
}

// Pins is the ordered list of places pinned in radio_countries.toml. A pin
// lists the place among Radio's places and marks it in the country and region
// indexes.
//
// ddsonic (#302, owner 7676577809): the file is read only. Its writer, the
// retired provider browser's genre favorite, is gone with every route to it;
// an existing file keeps its effects and is never rewritten or migrated.
// Native Library pins are separate (library.Pins).
type Pins struct {
	places []Place // as loaded; never changed after
}

// LoadPins reads pinned places from radio_countries.toml in the config
// directory. A missing or unreadable file yields an empty, still-usable set.
func LoadPins() *Pins {
	p := &Pins{}
	dir, err := appdir.Dir()
	if err != nil {
		return p
	}
	places, err := loadPlaces(filepath.Join(dir, pinsFile))
	if err != nil {
		return p
	}
	p.places = places
	return p
}

// Places returns the pinned places in the file's order.
func (p *Pins) Places() []Place {
	return slices.Clone(p.places)
}

// Contains reports whether the given place ID is pinned.
func (p *Pins) Contains(id string) bool {
	return slices.ContainsFunc(p.places, func(place Place) bool { return place.ID() == id })
}

func loadPlaces(path string) ([]Place, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}

	var places []Place
	tomlutil.ParseSections(data, "country", func(f map[string]string) {
		code := normalizeCountryCode(f["code"])
		if code == "" {
			return
		}
		place := Place{Code: code, Name: f["name"], State: strings.TrimSpace(f["state"])}
		if place.Name == "" {
			place.Name = code
		}
		places = append(places, place)
	})
	return places, nil
}
