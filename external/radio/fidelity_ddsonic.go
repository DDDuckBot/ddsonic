// ddsonic: Radio → Discover's Lossless and High Quality (#297, Omakase
// fidelity). Kept in its own file so upstream merges of the provider stay
// conflict-free.
//
// The directory's daily export keeps no codec or bitrate, so both lists ask
// Radio Browser's advanced station search when they open: a reported codec
// (codec), a least reported bitrate (bitrateMin), by votes, a bounded page
// (limit). Every row is checked again here against the same policy
// (fidelityPolicy), so a looser server match keeps nothing it should not.
// The codec and bitrate are what the directory reports for the station;
// no stream is probed, and nothing here says what a stream actually is.

package radio

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/bjarneo/cliamp/provider"
)

// fidelityLimit bounds each fidelity request to one page of the directory.
const fidelityLimit = 100

var (
	// fidelityCacheTTL is how long a list's stations are kept.
	fidelityCacheTTL = 30 * time.Minute
	// fidelityNow is the cache's clock; tests replace it.
	fidelityNow = time.Now
)

// fidelityQuery is one reported codec at or above a reported bitrate
// (0 for any).
type fidelityQuery struct {
	codec      string
	minBitrate int
}

// keeps reports whether s is what q asks for, as the directory reports it.
func (q fidelityQuery) keeps(s CatalogStation) bool {
	return strings.EqualFold(strings.TrimSpace(s.Codec), q.codec) && s.Bitrate >= q.minBitrate
}

// fidelityLossless is the Lossless policy: reported FLAC, at any bitrate.
var fidelityLossless = []fidelityQuery{{codec: "FLAC"}}

// fidelityHighQuality is the High Quality policy, provisional: reported
// Opus at 128 kbps or more, and reported MP3 at 256 or more. AAC-LC at 192
// or more would belong here too, but the directory reports AAC without its
// profile ("AAC", "AAC+"), so a bare AAC is not evidence of AAC-LC and is
// left unclassified. OGG names a container, not Opus.
var fidelityHighQuality = []fidelityQuery{{codec: "OPUS", minBitrate: 128}, {codec: "MP3", minBitrate: 256}}

// fidelityCache keeps each list's last successful load, for
// fidelityCacheTTL, for the provider's life. A failed or stopped load is
// not kept. Refresh empties it.
type fidelityCache struct {
	mu    sync.Mutex
	lists map[string]fidelityList
}

type fidelityList struct {
	ranked []provider.RankedTrack
	cut    bool
	at     time.Time
}

func (c *fidelityCache) get(name string) (fidelityList, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	l, ok := c.lists[name]
	if !ok || fidelityNow().Sub(l.at) >= fidelityCacheTTL {
		return fidelityList{}, false
	}
	return l, true
}

func (c *fidelityCache) put(name string, l fidelityList) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.lists == nil {
		c.lists = map[string]fidelityList{}
	}
	c.lists[name] = l
}

func (c *fidelityCache) clear() {
	c.mu.Lock()
	c.lists = nil
	c.mu.Unlock()
}

// cachedFidelity is the list name's stations: the kept load when it is
// recent, otherwise a new one, kept when it succeeds.
func (p *Provider) cachedFidelity(ctx context.Context, name string, qs []fidelityQuery) ([]provider.RankedTrack, bool, error) {
	if l, ok := p.fidelity.get(name); ok {
		return slices.Clone(l.ranked), l.cut, nil
	}
	ranked, cut, err := fidelityStations(ctx, qs)
	if err != nil {
		return nil, false, err
	}
	p.fidelity.put(name, fidelityList{ranked: slices.Clone(ranked), cut: cut, at: fidelityNow()})
	return ranked, cut, nil
}

// fidelityStations asks for each of qs once, in order, and returns the
// playable stations each keeps, and whether any reply reached the limit.
func fidelityStations(ctx context.Context, qs []fidelityQuery) ([]provider.RankedTrack, bool, error) {
	ctx = withMirrorReuse(ctx) // one list, one mirror discovery
	var kept []CatalogStation
	cut := false
	for _, q := range qs {
		v := StationQuery{Order: SortVotes, Limit: fidelityLimit}.values()
		v.Set("codec", q.codec)
		if q.minBitrate > 0 {
			v.Set("bitrateMin", strconv.Itoa(q.minBitrate))
		}
		var stations []CatalogStation
		if err := fetchJSONContext(ctx, radioBrowserBase+"/stations/search?"+v.Encode(), &stations); err != nil {
			return nil, false, err
		}
		if len(stations) >= fidelityLimit {
			stations, cut = stations[:fidelityLimit], true
		}
		for _, s := range streamableStations(stations) {
			if q.keeps(s) {
				kept = append(kept, s)
			}
		}
	}
	return rankedStations(kept), cut, nil
}

// LosslessStations lists the playable stations the directory reports as
// FLAC, by votes, in one request.
func (p *Provider) LosslessStations(ctx context.Context) ([]provider.RankedTrack, bool, error) {
	return p.cachedFidelity(ctx, "lossless", fidelityLossless)
}

// HighQualityStations lists the playable stations the directory reports as
// Opus at 128 kbps or more, then as MP3 at 256 or more, each by votes, in
// two requests: one search takes one codec.
func (p *Provider) HighQualityStations(ctx context.Context) ([]provider.RankedTrack, bool, error) {
	return p.cachedFidelity(ctx, "high quality", fidelityHighQuality)
}

// FidelityLimit is the most stations one Lossless or High Quality request
// asks for, and keeps.
func (*Provider) FidelityLimit() int { return fidelityLimit }
