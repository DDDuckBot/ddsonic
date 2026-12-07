package radio

import (
	"cmp"
	"context"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/provider"
)

// browseTagsID is the provider-pane shortcut into the tag browser.
const browseTagsID = "browse:tags"

// tagTrackLimit caps one tag result at the same navigable size as a country.
const tagTrackLimit = 200

// tagBrowser adapts the directory's tag index to the shared category browser
// without replacing Radio's default country browser.
type tagBrowser struct {
	provider *Provider

	mu       sync.Mutex
	variants map[string][]string // raw spellings by listed tag ID, from Genres
}

var (
	_ provider.GenreBrowser = (*tagBrowser)(nil)
	_ provider.GenreLabeler = (*tagBrowser)(nil)
)

// GenreBrowserFor resolves Radio's two independent category routes.
func (p *Provider) GenreBrowserFor(entryID string) provider.GenreBrowser {
	switch entryID {
	case browseCountriesID:
		return p
	case browseTagsID:
		return &tagBrowser{provider: p}
	default:
		return nil
	}
}

// GenreLabel names the tag catalogue in the shared category browser.
func (*tagBrowser) GenreLabel() string { return "Genres & Tags" }

// Genres lists the complete Radio Browser tag index. The directory's tags are
// community-maintained: besides genres they intentionally include formats,
// eras, languages, and other descriptors that listeners may filter on.
func (b *tagBrowser) Genres() ([]provider.GenreInfo, error) {
	return b.GenresContext(context.Background())
}

// GenresContext is Genres, stopped when ctx ends. ddsonic (#297).
func (b *tagBrowser) GenresContext(ctx context.Context) ([]provider.GenreInfo, error) {
	tags, err := b.provider.tagIndex(ctx)
	if err != nil {
		return nil, err
	}
	genres := make([]provider.GenreInfo, 0, len(tags))
	variants := make(map[string][]string)
	for _, tag := range tags {
		label := sanitizeTagLabel(tag.Name)
		if label == "" {
			continue
		}
		if len(tag.variants) > 1 {
			variants[tag.Name] = tag.variants
		}
		genres = append(genres, provider.GenreInfo{
			ID:       tag.Name,
			Name:     fmt.Sprintf("%s (%d)", label, tag.StationCount),
			Stations: provider.Counted(tag.StationCount), // ddsonic: #297
		})
	}
	b.mu.Lock()
	b.variants = variants
	b.mu.Unlock()
	return genres, nil
}

// GenreSortTypes returns the station orders available for one tag.
func (*tagBrowser) GenreSortTypes() []provider.SortType {
	return radioSortTypes()
}

// GenreTracks loads stations carrying exactly the selected tag. Exact matching
// keeps a tag such as "rock" from also selecting "classic rock" unless a
// station explicitly carries both tags. A tag listed for several raw
// spellings loads the stations of every spelling. ddsonic: those lookups are
// one listener action and share one call budget, so a slow directory cannot
// make the listener wait a full budget per spelling, and once a mirror has
// answered for one spelling after the preferred server failed, the others
// go to that mirror first (withMirrorReuse).
func (b *tagBrowser) GenreTracks(tag, sortType string) ([]playlist.Track, error) {
	return b.GenreTracksContext(context.Background(), tag, sortType)
}

// GenreTracksContext is GenreTracks, stopped when ctx ends. ddsonic (#297).
func (b *tagBrowser) GenreTracksContext(ctx context.Context, tag, sortType string) ([]playlist.Track, error) {
	stations, _, err := b.tagStations(ctx, tag, sortType)
	if err != nil {
		return nil, err
	}
	return stationTracks(stations), nil
}

// tagStations is a tag's streamable stations, as GenreTracks lists them,
// stopped when ctx ends. ddsonic: shared with GenreStations (#297); cut
// reports that a spelling's reply reached the limit before unplayable
// stations were dropped.
func (b *tagBrowser) tagStations(ctx context.Context, tag, sortType string) (_ []CatalogStation, cut bool, _ error) {
	tag = strings.TrimSpace(tag)
	if tag == "" {
		return nil, false, fmt.Errorf("radio: empty station tag")
	}
	variants := b.tagVariants(tag)
	ctx, cancel := context.WithTimeout(ctx, catalogCallBudget)
	defer cancel()
	ctx = withMirrorReuse(ctx)
	var stations []CatalogStation
	for _, variant := range variants {
		found, err := StationsContext(ctx, StationQuery{
			Tag:   variant,
			Order: sortType,
			Limit: tagTrackLimit,
		})
		if err != nil {
			return nil, false, fmt.Errorf("radio: list stations tagged %q: %w", variant, err)
		}
		cut = cut || len(found) >= tagTrackLimit
		stations = append(stations, found...)
	}
	if len(variants) > 1 {
		stations = mergeTagStations(stations, sortType)
	}
	return streamableStations(stations), cut, nil
}

// tagVariants returns the raw spellings this browser listed under tag, or
// tag alone. Keeping them here rather than consulting the provider's index
// means a Refresh between listing and loading cannot narrow the lookup, and
// loading a tag never costs an extra index request.
func (b *tagBrowser) tagVariants(tag string) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if variants := b.variants[tag]; len(variants) > 0 {
		return variants
	}
	return []string{tag}
}

// mergeTagStations combines the per-spelling results of one tag into a single
// list in the directory's order, without repeating a station that carries
// more than one spelling, capped at the size of a single result.
func mergeTagStations(stations []CatalogStation, order string) []CatalogStation {
	type stationKey struct{ name, url string }
	seen := make(map[stationKey]bool, len(stations))
	merged := make([]CatalogStation, 0, len(stations))
	for _, s := range stations {
		key := stationKey{s.Name, s.URL}
		if seen[key] {
			continue
		}
		seen[key] = true
		merged = append(merged, s)
	}
	switch order {
	case SortRandom:
		rand.Shuffle(len(merged), func(i, j int) { merged[i], merged[j] = merged[j], merged[i] })
	case SortName:
		slices.SortStableFunc(merged, func(a, b CatalogStation) int {
			return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		})
	case SortClicks:
		slices.SortStableFunc(merged, func(a, b CatalogStation) int { return cmp.Compare(b.ClickCount, a.ClickCount) })
	case SortTrend:
		slices.SortStableFunc(merged, func(a, b CatalogStation) int { return cmp.Compare(b.ClickTrend, a.ClickTrend) })
	default:
		slices.SortStableFunc(merged, func(a, b CatalogStation) int { return cmp.Compare(b.Votes, a.Votes) })
	}
	if len(merged) > tagTrackLimit {
		merged = merged[:tagTrackLimit]
	}
	return merged
}

// sanitizeTagLabel removes terminal escape sequences and control characters
// from a remote directory tag while retaining readable Unicode text.
func sanitizeTagLabel(name string) string {
	name = ansi.Strip(name)
	var b strings.Builder
	b.Grow(len(name))
	lastWasSpace := false
	for _, r := range name {
		switch {
		case r == '\n' || r == '\r' || r == '\t':
			if !lastWasSpace {
				b.WriteByte(' ')
				lastWasSpace = true
			}
		case unicode.IsControl(r) || (r >= 0x80 && r <= 0x9f):
		case unicode.IsSpace(r):
			if !lastWasSpace {
				b.WriteByte(' ')
				lastWasSpace = true
			}
		default:
			b.WriteRune(r)
			lastWasSpace = false
		}
	}
	return strings.TrimSpace(b.String())
}

// tagIndex returns the cached directory tags, fetching them when necessary.
// A generation check prevents an in-flight request from undoing Refresh.
func (p *Provider) tagIndex(ctx context.Context) ([]Tag, error) {
	p.mu.Lock()
	cached := p.tags
	generation := p.tagGeneration
	p.mu.Unlock()
	if cached != nil {
		return cached, nil
	}

	tags, err := fetchTags(ctx)
	if err != nil {
		return nil, fmt.Errorf("radio: list tags: %w", err)
	}
	if tags == nil {
		tags = []Tag{}
	}
	p.mu.Lock()
	if p.tagGeneration == generation && p.tags == nil {
		p.tags = tags
	}
	p.mu.Unlock()
	return tags, nil
}
