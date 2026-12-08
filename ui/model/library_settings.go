package model

// ddsonic: the Library's Settings menu (library.Settings). Its first row is
// Artwork in Track Info, the [ddsonic] artwork preference. Enter saves the
// new value, then applies it at once: off frees the image the terminal
// holds and stops loading artwork; on loads it again at the next open of
// the info view. A save that fails changes nothing, in the file or on
// screen, and says why. Metadata Enrichment, the second, asks before it
// turns on (library_settings_metadata_ddsonic.go). The save is the same
// small read-modify-write of config.toml as cliamp's own settings
// (saveConfigKey), so it runs on the UI goroutine, as they do, one at a
// time.

import (
	"context"
	"image"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/artwork"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/ui/kittyimg"
)

// libArtworkSetting is Artwork in Track Info. SetArtworkSetting makes one
// per session, shared by every copy of the model: main frees the
// terminal's image after a signal with the copy it kept from before the
// program ran (ArtworkCleanup), which must see the artwork Settings turned
// on or off since.
type libArtworkSetting struct {
	// on is the preference in effect: as configured, then as last saved.
	on bool
	// load loads artwork in this terminal; nil when it cannot draw images,
	// where the preference is kept but shows nothing.
	load func(context.Context, artwork.Ref) (image.Image, error)
	// save persists a new value; nil persists nothing.
	save func(on bool) error
	// live is the artwork in effect (lib.art of the running model), nil
	// while off.
	live *libArt
	// freed is the artwork that was on when it was turned off, while the
	// terminal may still hold its image: ArtworkCleanup frees it again
	// after the program ends, in case a write was still on its way.
	freed *libArt
}

// libChangeKey is Enter's row on a setting.
var libChangeKey = libKeyHelp{libOpenKey.keys, libOpenKey.keyLabel, "Change"}

// SetArtworkSetting sets up Artwork in Track Info: on is [ddsonic] artwork
// as configured, load the loader for this terminal (nil when it cannot draw
// images), save what persists a change made in Settings. Call it after
// SetLibrary, in place of SetArtwork.
func (m *Model) SetArtworkSetting(on bool, load func(context.Context, artwork.Ref) (image.Image, error), save func(on bool) error) {
	s := &libArtworkSetting{on: on, load: load, save: save}
	m.lib.artwork = s
	if !on {
		load = nil
	}
	m.SetArtwork(load)
	s.live = m.lib.art
}

// artworkLeft returns the artworks whose image the terminal may still hold
// at exit, any of them nil: the model's own, and, where Settings is set up,
// the one in effect now and the one last turned off. They share the
// session's image id.
func (m Model) artworkLeft() []*libArt {
	arts := []*libArt{m.lib.art}
	if s := m.lib.artwork; s != nil {
		arts = append(arts, s.live, s.freed)
	}
	return arts
}

// libSettingValue is a setting row's value as its detail shows it.
func (m Model) libSettingValue(setting string) string {
	switch setting {
	case library.SettingArtwork:
		if s := m.lib.artwork; s != nil && s.on {
			return "On"
		}
		return "Off"
	case library.SettingMetadata: // ddsonic: library_settings_metadata_ddsonic.go
		if m.lib.enrich {
			return "On"
		}
		return "Off"
	}
	return ""
}

// libSettingValues returns entries with each setting row showing its value,
// copied when one changes: a menu's Load returns the same rows each time.
func (m Model) libSettingValues(entries []library.Entry) []library.Entry {
	copied := false
	for i, e := range entries {
		if e.Intent != library.IntentSetting {
			continue
		}
		if v := m.libSettingValue(e.Setting); v != e.Detail {
			if !copied {
				entries, copied = slices.Clone(entries), true
			}
			entries[i].Detail = v
		}
	}
	return entries
}

// libSettingSelected reports whether the highlighted row is a setting.
func (m Model) libSettingSelected() bool {
	f := m.libTop()
	return !f.loading() && f.err == nil && f.cursor >= 0 && f.cursor < len(f.entries) &&
		f.entries[f.cursor].Intent == library.IntentSetting
}

// libToggleSetting turns setting over: saved first, then applied, and the
// rows that show it updated. A failed save keeps the value in effect.
func (m *Model) libToggleSetting(setting string) tea.Cmd {
	if setting == library.SettingMetadata { // ddsonic: asks first (library_settings_metadata_ddsonic.go)
		m.libToggleMetadata()
		return nil
	}
	a := m.lib.artwork
	if setting != library.SettingArtwork || a == nil {
		return nil
	}
	on := !a.on
	if a.save != nil {
		if err := a.save(on); err != nil {
			m.status.Errorf(statusTTLDefault, "Artwork in Track Info not changed: %s", err)
			return nil
		}
	}
	cmd := m.applyArtwork(on)
	m.libShowSettingValues()
	m.status.Showf(statusTTLMedium, "Artwork in Track Info: %s", m.libSettingValue(setting))
	return cmd
}

// libShowSettingValues updates the rows that show a setting's value.
func (m *Model) libShowSettingValues() {
	for i := range m.lib.stack {
		f := &m.lib.stack[i]
		if rows := m.libSettingValues(f.entries); !slices.Equal(detailsOf(rows), detailsOf(f.entries)) {
			f.setEntries(rows)
		}
	}
}

// detailsOf is entries' details, in order.
func detailsOf(entries []library.Entry) []string {
	out := make([]string, len(entries))
	for i, e := range entries {
		out[i] = e.Detail
	}
	return out
}

// applyArtwork puts Artwork in Track Info's new value into effect. Off
// stops artwork in the info view and frees the image the terminal holds;
// a load in flight lands on no artwork and is dropped. On starts afresh,
// loading at the next open.
func (m *Model) applyArtwork(on bool) tea.Cmd {
	s := m.lib.artwork
	s.on = on
	if on {
		if m.lib.art == nil {
			m.SetArtwork(s.load)
		}
		s.live = m.lib.art
		return nil
	}
	art := m.lib.art
	m.SetArtwork(nil)
	s.live = nil
	if art == nil || art.sent == "" {
		return nil
	}
	s.freed = art
	return tea.Raw(kittyimg.Delete(art.id))
}
