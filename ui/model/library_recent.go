package model

// ddsonic: Radio → Recently Played. Each station, radios.toml station and
// cliamp radio channel that starts playing from Radio is recorded, by the
// identity it plays under, in a history kept in the config directory
// (radio.RecentStations); nothing leaves the machine. In the list, X asks
// and a second X clears the history.

import (
	"maps"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/applog"
	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/external/radio"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/playlist"
)

var (
	libClearRecentKey   = libKeyHelp{[]string{"X"}, "X", "Clear"}
	libConfirmRecentKey = libKeyHelp{[]string{"X"}, "X", "Confirm clear"}
)

// SetRecentStations shares the history the library's Recently Played lists
// and returns that list's hook for library.Sources.
func (m *Model) SetRecentStations(s *radio.RecentStations) *library.RecentlyPlayed {
	m.recentStations = s
	return &library.RecentlyPlayed{
		List: func() ([]library.RecentRow, error) {
			played, err := s.List()
			if err != nil {
				return nil, err
			}
			rows := make([]library.RecentRow, 0, len(played))
			for _, p := range played {
				if p.Kind == radio.PlayedChannel {
					rows = append(rows, library.RecentRow{Channel: &library.ChannelRef{ID: p.ID, Name: p.Name}})
					continue
				}
				track := p.Track()
				rows = append(rows, library.RecentRow{Track: &track})
			}
			return rows, nil
		},
		Clear: s.Clear,
	}
}

// recordRecentStation records a starting track in Recently Played when it
// is a station: a directory station however it was queued, a channel's
// song the library queued from the channel, and any other live stream only
// when the library played it from Radio (a radios.toml station), not a URL
// given on the command line. The file is small and written as the track
// history's is, at track start.
func (m *Model) recordRecentStation(track playlist.Track) {
	if m.recentStations == nil {
		return
	}
	p, ok := radio.PlayedFromTrack(track)
	if !ok || p.Kind == radio.PlayedStream && track.Meta(librarySourceMeta) != catalog.Radio {
		return
	}
	p.PlayedAt = time.Now()
	if err := m.recentStations.Record(p); err != nil {
		applog.Warn("recently played record failed for %q: %v", p.ID, err)
	}
}

// withChannel names channel on each of its songs, so Recently Played
// records the channel rather than the song. A live stream (a channel with
// no songs) is left to be recorded as a stream.
func withChannel(tracks []playlist.Track, channel *library.ChannelRef) []playlist.Track {
	if channel == nil {
		return tracks
	}
	out := make([]playlist.Track, len(tracks))
	for i, t := range tracks {
		if !t.Realtime {
			meta := maps.Clone(t.ProviderMeta)
			if meta == nil {
				meta = make(map[string]string, 2)
			}
			meta[radio.ChannelMetaID], meta[radio.ChannelMetaName] = channel.ID, channel.Name
			t.ProviderMeta = meta
		}
		out[i] = t
	}
	return out
}

// libClearableTop is the list in front when it is a loaded, non-empty list
// that can be cleared.
func (m Model) libClearableTop() (library.ClearableLevel, bool) {
	f := m.libTop()
	cl, ok := f.level.(library.ClearableLevel)
	if !ok || f.loading() || f.err != nil || len(f.entries) == 0 {
		return nil, false
	}
	return cl, true
}

// libClearKeys is X's row in Recently Played.
func (m Model) libClearKeys() []libKeyHelp {
	if _, ok := m.libClearableTop(); !ok {
		return nil
	}
	if m.lib.clearArmed {
		return []libKeyHelp{libConfirmRecentKey}
	}
	return []libKeyHelp{libClearRecentKey}
}

// libClearRecent is X: the first asks, the second clears the history and
// rereads the list. What is playing and the queue are left alone.
func (m *Model) libClearRecent() tea.Cmd {
	cl, ok := m.libClearableTop()
	if !ok {
		m.lib.clearArmed = false
		return nil
	}
	if !m.lib.clearArmed {
		m.lib.clearArmed = true
		m.status.Show("Press X again to clear Recently Played", statusTTLDefault)
		return nil
	}
	m.lib.clearArmed = false
	if err := cl.ClearHistory(); err != nil {
		m.status.Errorf(statusTTLDefault, "Clear failed: %s", err)
		return nil
	}
	m.status.Show("Cleared Recently Played", statusTTLMedium)
	return m.libraryLoad()
}
