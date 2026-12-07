// ddsonic: the library's Genres & Tags lists the directory's raw tag index
// (#297). Kept in its own file so upstream merges stay conflict-free; the
// provider pane's tag browser (tags.go) and its consolidated index are left
// as they are.

package radio

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/provider"
)

// rawTagBrowser is the library's Genres & Tags: the directory's tag index
// record for record, as the directory gives it. No spelling is merged,
// trimmed or folded, no record is left out (a tag with no stations stays,
// with its real 0), and each tag's stations are asked for by its raw name.
type rawTagBrowser struct {
	provider *Provider

	mu         sync.Mutex
	tags       []Tag  // nil until read
	generation uint64 // the provider's tagGeneration tags were read in
}

var (
	_ provider.GenreBrowser       = (*rawTagBrowser)(nil)
	_ provider.GenreLabeler       = (*rawTagBrowser)(nil)
	_ provider.RankedGenreBrowser = (*rawTagBrowser)(nil)
	_ provider.CappedGenreBrowser = (*rawTagBrowser)(nil)
	// ddsonic: the library's load context stops its lookups.
	_ provider.DirectoryGenreBrowser       = (*rawTagBrowser)(nil)
	_ provider.DirectoryCappedGenreBrowser = (*rawTagBrowser)(nil)
)

// LibraryGenreBrowserFor resolves the library's category routes: Countries
// as GenreBrowserFor does, and Genres & Tags as the raw tag index.
func (p *Provider) LibraryGenreBrowserFor(entryID string) provider.GenreBrowser {
	if entryID == browseTagsID {
		return &rawTagBrowser{provider: p}
	}
	return p.GenreBrowserFor(entryID)
}

// GenreLabel names the tag index.
func (*rawTagBrowser) GenreLabel() string { return "Genres & Tags" }

// OpensMostStations makes the library open the tags most stations first.
func (*rawTagBrowser) OpensMostStations() {}

// GenreSortTypes returns the station orders available for one tag.
func (*rawTagBrowser) GenreSortTypes() []provider.SortType { return radioSortTypes() }

// Genres lists every tag of the directory's index, in its order (most
// stations first). A tag's ID is its raw name; its label shows the name as
// written, or quoted when a terminal would not show it as it is
// (rawTagLabel).
func (b *rawTagBrowser) Genres() ([]provider.GenreInfo, error) {
	return b.GenresContext(context.Background())
}

// GenresContext is Genres, stopped when ctx ends.
func (b *rawTagBrowser) GenresContext(ctx context.Context) ([]provider.GenreInfo, error) {
	tags, err := b.index(ctx)
	if err != nil {
		return nil, err
	}
	genres := make([]provider.GenreInfo, len(tags))
	for i, tag := range tags {
		genres[i] = provider.GenreInfo{
			ID:       tag.Name,
			Name:     fmt.Sprintf("%s (%d)", rawTagLabel(tag.Name), tag.StationCount),
			Stations: provider.Counted(tag.StationCount),
		}
	}
	return genres, nil
}

// index returns the raw tag index, read once and again after the
// provider's Refresh. A lookup ctx stopped caches nothing.
func (b *rawTagBrowser) index(ctx context.Context) ([]Tag, error) {
	b.provider.mu.Lock()
	generation := b.provider.tagGeneration
	b.provider.mu.Unlock()
	b.mu.Lock()
	cached, at := b.tags, b.generation
	b.mu.Unlock()
	if cached != nil && at == generation {
		return cached, nil
	}
	tags, err := fetchRawTags(ctx)
	if err != nil {
		return nil, fmt.Errorf("radio: list tags: %w", err)
	}
	b.mu.Lock()
	b.tags, b.generation = tags, generation
	b.mu.Unlock()
	return tags, nil
}

// fetchRawTags reads the directory's tag index, most stations first, and
// returns it as the directory gave it. Unlike FetchTags it sends no
// hidebroken: the directory's default (false) counts every station of a
// tag, broken ones included, so the counts and the rows are the unfiltered
// index's. A tag's stations are still only the playable ones
// (rawTagStations).
func fetchRawTags(ctx context.Context) ([]Tag, error) {
	v := url.Values{}
	v.Set("order", "stationcount")
	v.Set("reverse", "true")
	v.Set("limit", "100000")
	var raw []Tag
	if err := fetchJSONContext(ctx, radioBrowserBase+"/tags?"+v.Encode(), &raw); err != nil {
		return nil, fmt.Errorf("fetch tags: %w", err)
	}
	if raw == nil {
		raw = []Tag{}
	}
	return raw, nil
}

// GenreTracks loads the stations carrying exactly the raw tag.
func (b *rawTagBrowser) GenreTracks(tag, sortType string) ([]playlist.Track, error) {
	return b.GenreTracksContext(context.Background(), tag, sortType)
}

// GenreTracksContext is GenreTracks, stopped when ctx ends.
func (*rawTagBrowser) GenreTracksContext(ctx context.Context, tag, sortType string) ([]playlist.Track, error) {
	stations, _, err := rawTagStations(ctx, tag, sortType)
	if err != nil {
		return nil, err
	}
	return stationTracks(stations), nil
}

// GenreStations implements provider.RankedGenreBrowser: GenreTracks' one
// request, each station with its votes.
func (b *rawTagBrowser) GenreStations(tag, sortType string) ([]provider.RankedTrack, error) {
	stations, _, err := b.GenreStationsCapped(tag, sortType)
	return stations, err
}

// GenreStationsCapped implements provider.CappedGenreBrowser.
func (b *rawTagBrowser) GenreStationsCapped(tag, sortType string) ([]provider.RankedTrack, bool, error) {
	return b.GenreStationsCappedContext(context.Background(), tag, sortType)
}

// GenreStationsCappedContext implements provider.DirectoryCappedGenreBrowser.
func (*rawTagBrowser) GenreStationsCappedContext(ctx context.Context, tag, sortType string) ([]provider.RankedTrack, bool, error) {
	stations, cut, err := rawTagStations(ctx, tag, sortType)
	if err != nil {
		return nil, false, err
	}
	return rankedStations(stations), cut, nil
}

// errEmptyTag stops a lookup of the empty tag, which the directory would
// read as no tag at all and answer with every station.
var errEmptyTag = errors.New("radio: the directory cannot list the stations of an empty tag")

// rawTagStations is the streamable stations carrying exactly tag, as the
// directory wrote it: the tag browser's request (tagStations), with the
// tag not trimmed, stopped when ctx ends. cut reports that the reply
// reached the limit before unplayable stations were dropped.
func rawTagStations(ctx context.Context, tag, sortType string) (_ []CatalogStation, cut bool, _ error) {
	if tag == "" {
		return nil, false, errEmptyTag
	}
	v := StationQuery{Order: sortType, Limit: tagTrackLimit}.values()
	v.Set("tag", tag)
	v.Set("tagExact", "true")
	var stations []CatalogStation
	if err := fetchJSONContext(ctx, radioBrowserBase+"/stations/search?"+v.Encode(), &stations); err != nil {
		return nil, false, fmt.Errorf("radio: list stations tagged %q: %w", tag, err)
	}
	return streamableStations(stations), len(stations) >= tagTrackLimit, nil
}

// rawTagLabel is how a raw tag name shows. An ordinary name shows as
// written. A name a terminal would not show as it is shows quoted, Go
// style, its controls and other unprintable characters escaped: an empty
// name, one with a space at either end, invalid UTF-8, or any character
// strconv.IsPrint rejects (terminal controls, tabs, line breaks, format
// characters). A name starting with a quote is quoted too, so a quoted
// label never reads as another tag's name: every name has its own label.
func rawTagLabel(name string) string {
	ordinary := name != "" && utf8.ValidString(name) && !strings.HasPrefix(name, `"`) &&
		strings.TrimFunc(name, unicode.IsSpace) == name
	for _, r := range name {
		if !ordinary {
			break
		}
		ordinary = strconv.IsPrint(r)
	}
	if ordinary {
		return name
	}
	return strconv.Quote(name)
}
