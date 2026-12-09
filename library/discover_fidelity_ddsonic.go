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
	// FidelityLimit is the most stations one reply holds: all of
	// Lossless, and each codec's of High Quality.
	FidelityLimit() int
}

// Each list's note, one compact line: what the directory reports for its
// stations, and that no stream was checked. The thresholds, and why AAC is
// not listed, are in docs/ddsonic/navigation.md (ddsonic, Omakase III).
var (
	losslessNote    = []string{"Reported FLAC, per the station directory; streams not checked."}
	highQualityNote = []string{"Reported high-bitrate Opus or MP3, per the station directory; streams not checked."}
)

// fidelityEntries are Discover's Lossless and High Quality rows. Lossless
// is one request, so its cap is the list's; High Quality is one request
// per codec, so its cap is per codec.
func fidelityEntries(prov playlist.Provider, f fidelityDiscovery) []Entry {
	limit := f.FidelityLimit()
	return []Entry{
		{Title: "Lossless", Open: fidelityLevel("Lossless", prov, losslessNote, limitNote(limit, ""), sortsLossless, f.LosslessStations)},
		{Title: "High Quality", Open: fidelityLevel("High Quality", prov, highQualityNote, limitNote(limit, " per codec"), sortsHighQuality, f.HighQualityStations)},
	}
}

// limitNote is the line a cut list adds: its cap, then per, or nothing
// without a cap.
func limitNote(limit int, per string) string {
	if limit <= 0 {
		return ""
	}
	return fmt.Sprintf("Limited to %d stations%s", limit, per)
}

// fidelityShelf is a directory station list (stationsLevel: ranked by
// votes, opening Most Popular, sorted locally by S) with a fixed note, and
// its limit note when the limit cut a reply.
type fidelityShelf struct {
	*stationsLevel
	note    []string
	limited string
}

// Note implements NotedLevel.
func (l *fidelityShelf) Note(cut bool) []string {
	if !cut || l.limited == "" {
		return l.note
	}
	return append(append([]string{}, l.note...), l.limited)
}

func fidelityLevel(title string, prov playlist.Provider, note []string, limited string, sorts []Sort, load stationsLoad) Level {
	sl := &stationsLevel{sorts: sorts}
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
	return &fidelityShelf{stationsLevel: sl, note: note, limited: limited}
}
