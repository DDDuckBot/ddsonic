package model

// ddsonic: Settings → Music Sources → Local, Radio and Spotify → Enabled
// (#318). A source starts or not at launch, so Enter saves the change for
// the next launch and starts or stops nothing now, playback included. The
// row shows the state in effect; a saved change shows with "at next
// launch" until then. A Spotify config.toml does not set up has nothing
// to turn on here: the setup command does that.

import (
	"github.com/bjarneo/cliamp/config"
	"github.com/bjarneo/cliamp/internal/appmeta"
	"github.com/bjarneo/cliamp/library"
)

// nextLaunchSuffix marks a saved value that applies from the next launch.
const nextLaunchSuffix = " at next launch"

// atNextLaunch is value as a row shows it: marked when it is saved but
// not in effect until the next launch.
func atNextLaunch(value string, pending bool) string {
	if pending {
		return value + nextLaunchSuffix
	}
	return value
}

// libSourceSetting is one source's Enabled.
type libSourceSetting struct {
	// effective is whether the source started with this launch.
	effective bool
	// saved is the value the next launch starts with.
	saved bool
	// setUp is false for a source config.toml does not set up.
	setUp bool
	// save persists a new value; nil persists nothing.
	save func(source string, on bool) error
}

// sourceSettings maps each source's Enabled row to its source.
var sourceSettings = map[string]string{
	library.SettingLocalEnabled:   config.SourceLocal,
	library.SettingRadioEnabled:   config.SourceRadio,
	library.SettingSpotifyEnabled: config.SourceSpotify,
}

// sourceTitles are the sources as Settings names them.
var sourceTitles = map[string]string{
	config.SourceLocal:   "Local",
	config.SourceRadio:   "Radio",
	config.SourceSpotify: "Spotify",
}

// SetSourceEnabledSetting sets up source's Enabled: on is whether it
// started with this launch, which is also what config.toml holds; setUp
// false shows it as not set up; save persists a change made in Settings.
func (m *Model) SetSourceEnabledSetting(source string, on, setUp bool, save func(source string, on bool) error) {
	if m.lib.sources == nil {
		m.lib.sources = map[string]*libSourceSetting{}
	}
	m.lib.sources[source] = &libSourceSetting{effective: on, saved: on, setUp: setUp, save: save}
}

// libSourceValue is source's Enabled row value.
func (m Model) libSourceValue(source string) string {
	s := m.lib.sources[source]
	switch {
	case s == nil:
		return ""
	case !s.setUp:
		return "Not set up"
	}
	return atNextLaunch(onOff(s.saved), s.saved != s.effective)
}

// libToggleSource saves source's Enabled turned over, for the next launch.
// A failed save keeps the value it had.
func (m *Model) libToggleSource(source string) {
	s := m.lib.sources[source]
	title := sourceTitles[source]
	switch {
	case s == nil:
		return
	case !s.setUp:
		m.status.Errorf(statusTTLDefault, "%s is not set up: run %s setup", title, appmeta.ClientName())
		return
	}
	on := !s.saved
	if s.save != nil {
		if err := s.save(source, on); err != nil {
			m.status.Errorf(statusTTLDefault, "%s not changed: %s", title, err)
			return
		}
	}
	s.saved = on
	m.libShowSettingValues()
	m.status.Showf(statusTTLMedium, "%s: %s", title, m.libSourceValue(source))
}
