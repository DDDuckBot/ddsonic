package library

// ddsonic: Radio → Recently Played, the stations and cliamp radio channels
// played lately, most recently played first. The history is kept by the
// radio provider's side (external/radio); this is its list.

import (
	"context"
	"errors"

	"github.com/bjarneo/cliamp/playlist"
)

// RecentRow is one played station: Track for a station, Channel for a
// cliamp radio channel.
type RecentRow struct {
	Track   *playlist.Track
	Channel *ChannelRef
}

// RecentlyPlayed is the history Radio → Recently Played lists and clears.
type RecentlyPlayed struct {
	// List is the history, most recently played first.
	List func() ([]RecentRow, error)
	// Clear empties it.
	Clear func() error
}

// ClearableLevel is implemented by a list the listener can empty: Radio →
// Recently Played. ClearHistory may touch the disk.
type ClearableLevel interface {
	ClearHistory() error
}

// recentLevel lists the history in its own order: it is not a
// SortableLevel, so S does nothing there.
type recentLevel struct {
	funcLevel
	clear func() error
}

func (l *recentLevel) ClearHistory() error {
	if l.clear == nil {
		return errors.New("recently played cannot be cleared")
	}
	return l.clear()
}

// recentlyPlayed is Radio → Recently Played. A channel's row plays as its
// favorite does (playChannel); without the channel list it is left out.
func recentlyPlayed(r *RecentlyPlayed, channels playlist.Provider) Level {
	return &recentLevel{clear: r.Clear, funcLevel: funcLevel{"Recently Played", func(context.Context) ([]Entry, error) {
		rows, err := r.List()
		if err != nil {
			return nil, err
		}
		var entries []Entry
		for _, row := range rows {
			switch {
			case row.Track != nil:
				entries = append(entries, Entry{Title: row.Track.DisplayName(), Track: row.Track})
			case row.Channel != nil && channels != nil:
				entries = append(entries, channelFavoriteEntry(channels, *row.Channel))
			}
		}
		return entries, nil
	}}}
}
