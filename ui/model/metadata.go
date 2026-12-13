package model

import (
	"strconv"
	"strings"
	"unicode"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/bjarneo/cliamp/internal/ambient"
	"github.com/bjarneo/cliamp/internal/noise"
	"github.com/bjarneo/cliamp/playlist"
)

const metadataPaneMaxRows = 8

type metadataField struct {
	label string
	value string
}

// selectedMetadataTrack reads the highlighted row, even while another track is
// playing or a setting has focus. Inspecting metadata never resolves a source.
// Station Details shows the station it was opened on instead.
func (m Model) selectedMetadataTrack() playlist.Track {
	if m.showInfo && m.lib.details != nil {
		return *m.lib.details
	}
	if m.playlist == nil {
		return playlist.Track{}
	}
	track, _ := m.playlist.Track(m.plCursor)
	return track
}

func metadataText(value string) string {
	value = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, ansi.Strip(value))
	return strings.Join(strings.Fields(value), " ")
}

func (m Model) metadataFields() []metadataField {
	track := m.selectedMetadataTrack()
	var fields []metadataField
	add := func(label, value string) {
		if value = metadataText(value); value != "" {
			fields = append(fields, metadataField{label, value})
		}
	}
	artist, genre, number := "Artist", "Genre", "Track"
	if track.Meta("podcast.feed") != "" {
		artist, number = "Show", "Episode"
	}
	if track.IsLive() {
		genre = "Tags"
	}
	add("Title", track.Title)
	add(artist, track.Artist)
	if track.Album != track.Artist {
		add("Album", track.Album)
	}
	add(genre, track.Genre)
	if date := track.Meta("podcast.published"); date != "" {
		add("Date", date)
	} else if track.Year > 0 {
		add("Year", strconv.Itoa(track.Year))
	}
	if track.TrackNumber > 0 {
		add(number, strconv.Itoa(track.TrackNumber))
	}
	if track.DurationSecs > 0 {
		add("Length", formatTrackTime(track.DurationSecs))
	}
	add("Source precision", m.sourcePrecision(track)) // ddsonic: track_info_precision_ddsonic.go (#330)
	add("Country", track.Meta("radio.country"))
	add("Region", track.Meta("radio.state"))
	// ddsonic: the directory's codec and bitrate, as saved with a favorite,
	// are what it reported, not what playback detected (#297).
	add("Reported codec", track.Meta("radio.codec"))
	if bitrate := track.Meta("radio.bitrate"); bitrate != "" {
		add("Reported bitrate", bitrate+" kbps")
	}
	add("Homepage", track.Meta("radio.homepage"))
	if c, ok := noise.Parse(track.Path); ok { // ddsonic: Sounds (#47)
		add("Type", "Generated noise")
		add("About", c.Description())
	} else if ambient.IsPath(track.Path) {
		add("Type", "Ambient recording")
		if r, ok := ambient.Parse(track.Path, ambient.Recordings); ok {
			add("About", r.Description)
			add("Credit", r.Credit)
		}
	} else if track.IsLive() {
		add("Type", "Live radio")
		if m.stationIsPlaying(track) { // ddsonic: and what playback detected (#297)
			add("Playing", m.streamTitle)
			for _, f := range m.stationDetected(track) {
				add(f.label, f.value)
			}
		}
	}
	return fields
}

// metadataPaneRows reserves details only after every direct setting can fit.
// This budget is shared by rendering and Tab navigation.
func (m Model) metadataPaneRows(rows int) int {
	if !m.showMetadata {
		return 0
	}
	controls := 5
	if len(m.providers) > 1 {
		controls++
	}
	available := rows - controls
	if available < 3 {
		return 0
	}
	return min(metadataPaneMaxRows, available)
}

func (m Model) renderMetadataPane(rows int) []string {
	if rows <= 0 {
		return nil
	}
	w := m.layout.settingsWidth
	lines := []string{fillSeparator(sepHeader("Metadata"), w)}
	fields := m.metadataFields()
	if len(fields) == 0 {
		return append(lines, dimStyle.Render(truncate("No metadata available", w)))
	}
	count := rows - 1
	if len(fields) > count {
		count-- // keep a route to the complete, scrollable inspector
	}
	for _, field := range fields[:min(len(fields), max(0, count))] {
		label := labelStyle.Render(field.label + " ")
		lines = append(lines, label+trackStyle.Render(truncate(field.value, max(1, w-lipgloss.Width(label)))))
	}
	if len(fields) > count {
		lines = append(lines, dimStyle.Render("i: more details"))
	}
	return lines
}

func (m *Model) toggleMetadata() {
	m.SetShowMetadata(!m.showMetadata)
	m.saveConfigKey("show_metadata", strconv.FormatBool(m.showMetadata))
	if m.showMetadata && (!m.layout.twoColumn || m.metadataPaneRows(m.effectivePlaylistVisible()) == 0) {
		m.showInfo = true
		m.infoScroll = 0
		m.refreshChrome()
	}
}
