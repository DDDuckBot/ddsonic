package model

// ddsonic: Settings → Metadata Enrichment (#41), the root
// metadata_enrichment preference, off by default. Turning it on asks
// first, over the list as Remove Station asks, saying what Track Info
// would send where (docs/ddsonic/musicbrainz.md has the full account): y
// saves it and puts it into effect, any other key keeps it off. Nothing is
// ever turned on without that y. Turning it off asks nothing and takes
// effect before the save: SetMetadataEnrichment cancels the lookup and any
// cover in flight and refuses their answers, and nothing more is sent. A
// save that fails turning it on changes nothing; one that fails turning
// it off still leaves it off for the session, and says it was not saved.

import (
	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/ui"
)

// libMetadataAskKeys answer the question.
var libMetadataAskKeys = []libKeyHelp{
	{[]string{"y", "Y"}, "y", "Turn on"},
	{[]string{"n", "esc"}, "n Esc", "Keep off"},
}

// metadataDisclosureLines say, under the question, what turning it on
// sends where.
var metadataDisclosureLines = []string{
	"  Artist and title go to MusicBrainz. A local file's album stays here.",
	"  With artwork on, a station's album goes too, for its cover.",
	"  A verified release or album ID goes to the Cover Art Archive.",
	"  Spotify tracks are never sent.",
}

// SetMetadataSetting sets what persists Metadata Enrichment changed in
// Settings: save, or nothing when nil. Its value is metadata_enrichment as
// SetMetadataEnrichment set it.
func (m *Model) SetMetadataSetting(save func(on bool) error) {
	m.lib.enrichSave = save
}

// libToggleMetadata asks before turning Metadata Enrichment on, and turns
// it off at once.
func (m *Model) libToggleMetadata() {
	if !m.lib.enrich {
		m.lib.enrichAsking = true
		return
	}
	m.SetMetadataEnrichment(false) // first: nothing more is sent, saved or not
	m.libShowSettingValues()
	if save := m.lib.enrichSave; save != nil {
		if err := save(false); err != nil {
			m.status.Errorf(statusTTLDefault, "Metadata Enrichment off for now, not saved: %s", err)
			return
		}
	}
	m.status.Showf(statusTTLMedium, "Metadata Enrichment: Off")
}

// handleLibMetadataAskKey answers the question: y saves Metadata
// Enrichment on and puts it into effect; any other key keeps it off.
func (m *Model) handleLibMetadataAskKey(msg tea.KeyPressMsg) {
	m.lib.enrichAsking = false
	if k := msg.String(); k != "y" && k != "Y" {
		return
	}
	if save := m.lib.enrichSave; save != nil {
		if err := save(true); err != nil {
			m.status.Errorf(statusTTLDefault, "Metadata Enrichment not turned on: %s", err)
			return
		}
	}
	m.SetMetadataEnrichment(true) // Update's lookupSync looks up the track playing
	m.libShowSettingValues()
	m.status.Showf(statusTTLMedium, "Metadata Enrichment: On")
}

// libMetadataAskLines is the question as the lines over the list.
func (m Model) libMetadataAskLines() []string {
	if !m.lib.enrichAsking {
		return nil
	}
	lines := []string{playlistSelectedStyle.Render(truncate("> Turn on Metadata Enrichment? [y/n]", ui.PanelWidth))}
	for _, l := range metadataDisclosureLines {
		lines = append(lines, dimStyle.Render(truncate(l, ui.PanelWidth)))
	}
	return lines
}
