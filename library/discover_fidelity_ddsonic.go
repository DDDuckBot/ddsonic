// ddsonic: Radio → Discover's Lossless and High Quality (#297, Omakase
// fidelity). Kept in its own file so upstream merges stay conflict-free.

package library

import (
	"context"
	"fmt"

	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/provider"
)

// fidelityDiscovery is implemented by a radio provider whose directory can
// list the stations it reports in a lossless codec, or in a high quality
// codec and bitrate. Each lookup is a few bounded directory requests,
// stopped when ctx ends; the provider may keep its result for a while.
// The codec and bitrate are the directory's report: no stream is checked.
type fidelityDiscovery interface {
	// LosslessStations lists the stations the directory reports as FLAC,
	// each with its votes, and whether the limit cut a reply.
	LosslessStations(ctx context.Context) ([]provider.RankedTrack, bool, error)
	// HighQualityStations lists the stations the directory reports as Opus
	// at 128 kbps or more or MP3 at 256 or more, likewise.
	HighQualityStations(ctx context.Context) ([]provider.RankedTrack, bool, error)
	// FidelityLimit is the most stations one reply holds.
	FidelityLimit() int
}

// Each list's note: what the directory reports for its stations, and that
// no stream was checked.
var (
	losslessNote = []string{
		"Stations the station directory reports as FLAC.",
		"Reported, not checked: no stream has been probed.",
	}
	highQualityNote = []string{
		"Stations the station directory reports as Opus at 128 kbps or more, or MP3 at 256 kbps or more.",
		"AAC is not listed: the directory does not report its profile.",
		"Reported, not checked: no stream has been probed.",
	}
)

// fidelityEntries are Discover's Lossless and High Quality rows.
func fidelityEntries(prov playlist.Provider, f fidelityDiscovery) []Entry {
	return []Entry{
		{Title: "Lossless", Open: fidelityLevel("Lossless", prov, f.FidelityLimit(), losslessNote, f.LosslessStations)},
		{Title: "High Quality", Open: fidelityLevel("High Quality", prov, f.FidelityLimit(), highQualityNote, f.HighQualityStations)},
	}
}

// fidelityShelf is a directory station list (stationsLevel: ranked by
// votes, opening Most Popular, sorted locally by S) with a fixed note, and
// "Limited to N stations per request" when the limit cut a reply. A list
// that asks more than once (High Quality) may hold more than N.
type fidelityShelf struct {
	*stationsLevel
	note  []string
	limit int
}

// Note implements NotedLevel.
func (l *fidelityShelf) Note(cut bool) []string {
	if !cut || l.limit <= 0 {
		return l.note
	}
	return append(append([]string{}, l.note...), fmt.Sprintf("Limited to %d stations per request", l.limit))
}

func fidelityLevel(title string, prov playlist.Provider, limit int, note []string, load stationsLoad) Level {
	sl := &stationsLevel{}
	sl.load = func(ctx context.Context) ([]Entry, bool, error) {
		ranked, cut, err := load(ctx)
		if err != nil {
			return nil, false, err
		}
		return sortedByName(rankedEntries(ranked), func(e Entry) string { return e.Title }, rowID), cut, nil
	}
	sl.Level = providerLevel(title, prov, func(ctx context.Context) ([]Entry, error) {
		entries, _, err := sl.load(ctx)
		return entries, err
	})
	return &fidelityShelf{stationsLevel: sl, note: note, limit: limit}
}
