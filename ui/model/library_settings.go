package model

// ddsonic: the Library's Settings menu (library.Settings), in categories.
// Appearance → Artwork in Track Info is the root artwork preference. Enter
// saves the new value, then applies it at once: off frees the image the
// terminal holds and stops loading artwork; on loads it again at the next
// open of the info view. Appearance → Border, the root border, is saved
// and then redrawn at once, through the layout's own border
// (library_frame.go). Appearance → Keyboard Hints and Theme apply at once
// (library_settings_appearance_ddsonic.go). General → Auto Play, the
// root auto_play, is only saved: it is the default the next launch starts with, so changing it
// plays nothing and leaves this launch's auto-play (and a --auto-play or
// --no-auto-play) as it was. A save that fails changes nothing, in the
// file or on screen, and says why. Metadata & Lyrics → Metadata
// Enrichment asks before it turns on
// (library_settings_metadata_ddsonic.go). Music Sources → Radio saves
// [radio] directory_refresh for the next launch and refreshes the radio
// directory when asked (library_settings_radio_ddsonic.go); Music Sources
// → Spotify saves [spotify] refresh and syncs Spotify when asked
// (library_settings_spotify_ddsonic.go). The save is the same small
// read-modify-write of config.toml as cliamp's own settings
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

// SetArtworkSetting sets up Artwork in Track Info: on is the root artwork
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

// libAutoPlaySetting is Auto Play: the saved default, never this launch's.
type libAutoPlaySetting struct {
	// on is auto_play as config.toml holds it: as read before the
	// command line's flags, then as last saved.
	on bool
	// launched is auto_play as this launch read it: on differing from it
	// is marked as applying at the next launch.
	launched bool
	// save persists a new value; nil persists nothing.
	save func(on bool) error
}

// SetBorderSetting sets what persists Border changed in Settings: save, or
// nothing when nil. Its value is the border as SetFrameBorder set it.
func (m *Model) SetBorderSetting(save func(on bool) error) {
	m.lib.borderSave = save
}

// SetAutoPlaySetting sets up Auto Play: saved is auto_play as config.toml
// holds it, before --auto-play or --no-auto-play, and save what persists a
// change made in Settings. It does not touch this launch's auto-play
// (SetAutoPlay).
func (m *Model) SetAutoPlaySetting(saved bool, save func(on bool) error) {
	m.lib.autoPlay = libAutoPlaySetting{on: saved, launched: saved, save: save}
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
	case library.SettingBorder:
		return onOff(m.lib.border)
	case library.SettingAutoPlay:
		return atNextLaunch(onOff(m.lib.autoPlay.on), m.lib.autoPlay.on != m.lib.autoPlay.launched)
	case library.SettingMetadata: // ddsonic: library_settings_metadata_ddsonic.go
		return onOff(m.lib.enrich)
	case library.SettingRadioRefresh: // ddsonic: library_settings_radio_ddsonic.go
		return radioRefreshLabel(m.lib.radioRefresh.period)
	case library.SettingRadioRefreshNow:
		return m.libRadioDirectoryStatus()
	case library.SettingSpotifyRefresh: // ddsonic: library_settings_spotify_ddsonic.go
		return m.libSpotifyRefreshValue()
	case library.SettingSpotifyRefreshNow:
		return m.libSpotifySyncStatus()
	case library.SettingRadioHomeCountry: // ddsonic: library_settings_home_country_ddsonic.go
		return m.libHomeCountryLabel()
	case library.SettingVolumeNormalization: // ddsonic: library_settings_normalization_ddsonic.go
		return normalizationLabel(m.lib.normalization.mode)
	case library.SettingAlbumSort: // ddsonic: library_settings_sorting_ddsonic.go
		return m.libAlbumSortLabel()
	case library.SettingKeyHints: // ddsonic: library_settings_appearance_ddsonic.go
		return m.keyHints.String()
	case library.SettingTheme:
		return m.ThemeName()
	}
	if source, ok := sourceSettings[setting]; ok { // ddsonic: library_settings_sources_ddsonic.go
		return m.libSourceValue(source)
	}
	if code, ok := homeCountryChoiceCode(setting); ok {
		return m.libHomeCountryChoiceValue(code)
	}
	if name, ok := themeChoiceName(setting); ok {
		return m.libThemeChoiceValue(name)
	}
	if s, ok := albumSortChoice(setting); ok {
		return m.libAlbumSortChoiceValue(s)
	}
	return ""
}

// onOff is a setting's value as its row shows it.
func onOff(on bool) string {
	if on {
		return "On"
	}
	return "Off"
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

// libSettingKey is Enter's row on the highlighted setting: Change, or
// Refresh on Radio's or Spotify's Refresh Now.
func (m Model) libSettingKey() libKeyHelp {
	f := m.libTop()
	switch f.entries[f.cursor].Setting {
	case library.SettingRadioRefreshNow, library.SettingSpotifyRefreshNow:
		return libRefreshNowKey
	}
	return libChangeKey
}

// libToggleSetting turns setting over: saved first, then applied, and the
// rows that show it updated. A failed save keeps the value in effect.
func (m *Model) libToggleSetting(setting string) tea.Cmd {
	if setting == library.SettingMetadata { // ddsonic: asks first (library_settings_metadata_ddsonic.go)
		m.libToggleMetadata()
		return nil
	}
	switch setting {
	case library.SettingBorder:
		m.libToggleBorder()
		return nil
	case library.SettingAutoPlay:
		m.libToggleAutoPlay()
		return nil
	case library.SettingRadioRefresh: // ddsonic: library_settings_radio_ddsonic.go
		m.libToggleRadioRefresh()
		return nil
	case library.SettingRadioRefreshNow:
		m.libRefreshRadioDirectory()
		return nil
	case library.SettingSpotifyRefresh: // ddsonic: library_settings_spotify_ddsonic.go
		m.libToggleSpotifyRefresh()
		return nil
	case library.SettingSpotifyRefreshNow:
		m.libRefreshSpotify()
		return nil
	case library.SettingRadioHomeCountry: // ddsonic: library_settings_home_country_ddsonic.go
		return m.libraryPush(m.libHomeCountryLevel(), "")
	case library.SettingVolumeNormalization: // ddsonic: library_settings_normalization_ddsonic.go
		m.libToggleNormalization()
		return nil
	case library.SettingAlbumSort: // ddsonic: library_settings_sorting_ddsonic.go
		return m.libraryPush(m.libAlbumSortLevel(), "")
	case library.SettingKeyHints: // ddsonic: library_settings_appearance_ddsonic.go
		m.libStepKeyHints()
		return nil
	case library.SettingTheme:
		return m.libraryPush(m.libThemeLevel(), "")
	}
	if source, ok := sourceSettings[setting]; ok { // ddsonic: library_settings_sources_ddsonic.go
		m.libToggleSource(source)
		return nil
	}
	if code, ok := homeCountryChoiceCode(setting); ok {
		return m.libChooseHomeCountry(code)
	}
	if name, ok := themeChoiceName(setting); ok {
		return m.libChooseTheme(name)
	}
	if s, ok := albumSortChoice(setting); ok {
		return m.libChooseAlbumSort(s)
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

// libToggleBorder saves Border turned over, then redraws the frame with
// or without it at once. A failed save keeps the border as it is.
func (m *Model) libToggleBorder() {
	on := !m.lib.border
	if save := m.lib.borderSave; save != nil {
		if err := save(on); err != nil {
			m.status.Errorf(statusTTLDefault, "Border not changed: %s", err)
			return
		}
	}
	m.SetFrameBorder(on)
	m.libShowSettingValues()
	m.status.Showf(statusTTLMedium, "Border: %s", onOff(on))
}

// libToggleAutoPlay saves Auto Play turned over, for the next launch. It
// starts and stops nothing now. A failed save keeps the value it had.
func (m *Model) libToggleAutoPlay() {
	s := &m.lib.autoPlay
	on := !s.on
	if s.save != nil {
		if err := s.save(on); err != nil {
			m.status.Errorf(statusTTLDefault, "Auto Play not changed: %s", err)
			return
		}
	}
	s.on = on
	m.libShowSettingValues()
	m.status.Showf(statusTTLMedium, "Auto Play: %s", m.libSettingValue(library.SettingAutoPlay))
}

// libShowSettingValues updates the rows that show a setting's value.
func (m *Model) libShowSettingValues() {
	for i := range m.lib.stack {
		f := &m.lib.stack[i]
		if rows := m.libSettingValues(f.all); !slices.Equal(detailsOf(rows), detailsOf(f.all)) { // every row, not the filter's (#329)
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
