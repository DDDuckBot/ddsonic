// catalog.go provides a client for the Radio Browser API (radio-browser.info),
// a free community-maintained directory of internet radio stations.
package radio

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/bjarneo/cliamp/internal/appmeta" // ddsonic
)

const radioBrowserBase = "https://de1.api.radio-browser.info/json"

// CatalogStation represents a station from the Radio Browser API.
type CatalogStation struct {
	Name        string `json:"name"`
	URL         string `json:"url_resolved"`
	Country     string `json:"country"`
	CountryCode string `json:"countrycode"`
	State       string `json:"state"`
	Tags        string `json:"tags"`
	Codec       string `json:"codec"`
	Bitrate     int    `json:"bitrate"`
	Votes       int    `json:"votes"`
	ClickCount  int    `json:"clickcount"`
	ClickTrend  int    `json:"clicktrend"`
	Homepage    string `json:"homepage"`

	StationUUID string `json:"stationuuid"` // ddsonic: Radio Browser's ID; may be empty
}

// Country is one entry of the directory's country index.
type Country struct {
	Name         string `json:"name"`
	Code         string `json:"iso_3166_1"`
	StationCount int    `json:"stationcount"`
}

// State is a region within a country. Only about 44% of stations carry one, so
// a country's state list covers a fraction of its stations.
type State struct {
	Name         string `json:"name"`
	Country      string `json:"country"`
	StationCount int    `json:"stationcount"`
}

// Tag is one entry of the directory's community-maintained tag index. Tags
// include music genres as well as formats, eras, languages, and other useful
// station descriptors.
type Tag struct {
	Name         string `json:"name"`
	StationCount int    `json:"stationcount"`

	// variants holds every distinct raw spelling grouped under Name. The
	// directory matches exact tags case-insensitively but not across
	// whitespace or control-character differences, so a station lookup has
	// to ask for each spelling.
	variants []string
}

var catalogClient = &http.Client{Timeout: 10 * time.Second}

// maxCatalogBody bounds one Radio Browser response. The largest is the full
// tag index (FetchTags asks for up to 100,000 entries of a few dozen bytes
// each, a few megabytes); station pages are a few hundred entries.
const maxCatalogBody = 32 << 20

// StationQuery narrows a station listing. The zero value lists everything.
//
// Location is expressed as a country code and optional state rather than a
// radius: only about 12% of directory entries carry coordinates at all, and
// the API ignores every distance ordering, so a "stations near me" search
// would silently hide most of the catalog and return it unsorted. The country
// code, by contrast, is present on ~99% of entries.
type StationQuery struct {
	Name        string // free-text station name
	Tag         string // exact directory tag
	CountryCode string // ISO 3166-1 alpha-2
	State       string // region within CountryCode
	Order       string // one of SortVotes, SortClicks, … ; defaults to SortVotes
	Offset      int
	Limit       int
}

// Station listing orders accepted by the directory's search endpoint.
const (
	SortVotes  = "votes"
	SortClicks = "clickcount"
	SortTrend  = "clicktrend"
	SortName   = "name"
	SortRandom = "random"
)

// values renders the query as request parameters. Name, countrycode, and state
// are matched exactly where the API allows it, so that filtering on "Georgia"
// cannot also pull in "South Georgia".
func (q StationQuery) values() url.Values {
	limit := q.Limit
	if limit <= 0 {
		limit = 50
	}
	order := q.Order
	if order == "" {
		order = SortVotes
	}
	v := url.Values{}
	v.Set("limit", strconv.Itoa(limit))
	v.Set("offset", strconv.Itoa(max(0, q.Offset)))
	v.Set("order", order)
	v.Set("hidebroken", "true")
	// Ascending reads naturally for names and means nothing for random;
	// every other order wants the biggest numbers first.
	if order != SortName && order != SortRandom {
		v.Set("reverse", "true")
	}
	if name := strings.TrimSpace(q.Name); name != "" {
		v.Set("name", name)
	}
	if tag := strings.TrimSpace(q.Tag); tag != "" {
		v.Set("tag", tag)
		v.Set("tagExact", "true")
	}
	if code := normalizeCountryCode(q.CountryCode); code != "" {
		v.Set("countrycode", code)
	}
	if state := strings.TrimSpace(q.State); state != "" {
		v.Set("state", state)
		v.Set("stateExact", "true")
	}
	return v
}

// Stations runs a station query against the directory. The /stations/search
// endpoint subsumes the directory's /topvote and /byname shortcuts: with no
// name and no country it returns the same top-voted feed, in the same order.
func Stations(q StationQuery) ([]CatalogStation, error) {
	return StationsContext(context.Background(), q) // ddsonic: mirror fallback
}

// FetchCountries returns the directory's country index, most stations first.
// Entries without a usable ISO code are dropped, and the directory's handful
// of lowercase duplicates ("de" beside "DE") are folded into one another.
func FetchCountries() ([]Country, error) {
	return fetchCountries(context.Background()) // ddsonic: shared call budget
}

func fetchCountries(ctx context.Context) ([]Country, error) {
	var raw []Country
	if err := fetchJSONContext(ctx, radioBrowserBase+"/countries", &raw); err != nil {
		return nil, err
	}

	byCode := make(map[string]*Country, len(raw))
	merged := make([]Country, 0, len(raw))
	for _, c := range raw {
		code := normalizeCountryCode(c.Code)
		if code == "" {
			continue
		}
		if existing, ok := byCode[code]; ok {
			existing.StationCount += c.StationCount
			continue
		}
		merged = append(merged, Country{
			Name:         displayCountryName(c.Name),
			Code:         code,
			StationCount: c.StationCount,
		})
		byCode[code] = &merged[len(merged)-1]
	}
	slices.SortFunc(merged, func(a, b Country) int {
		if a.StationCount != b.StationCount {
			return b.StationCount - a.StationCount
		}
		return strings.Compare(a.Name, b.Name)
	})
	return merged, nil
}

// FetchStates returns the regions the directory knows for a country, named by
// its full country name (not its code), most stations first. The directory's
// "- None -" bucket and its inconsistent casing are cleaned up here.
func FetchStates(country string) ([]State, error) {
	return fetchStates(context.Background(), country) // ddsonic: shared call budget
}

func fetchStates(ctx context.Context, country string) ([]State, error) {
	country = strings.TrimSpace(country)
	if country == "" {
		return nil, nil
	}
	var raw []State
	if err := fetchJSONContext(ctx, radioBrowserBase+"/states/"+url.PathEscape(country)+"/", &raw); err != nil {
		return nil, err
	}

	// State names are submitter-entered, so the same region turns up as both
	// "oslo" and "Oslo". The API matches them case-insensitively, so folding
	// the two into one row loses nothing and spares the listener a duplicate.
	states := make([]State, 0, len(raw))
	byName := make(map[string]int, len(raw))
	for _, s := range raw {
		name := strings.TrimSpace(s.Name)
		if name == "" || name == "- None -" || s.StationCount <= 0 {
			continue
		}
		key := strings.ToLower(name)
		if i, seen := byName[key]; seen {
			states[i].StationCount += s.StationCount
			continue
		}
		byName[key] = len(states)
		states = append(states, State{
			Name:         displayStateName(name),
			Country:      country,
			StationCount: s.StationCount,
		})
	}
	slices.SortFunc(states, func(a, b State) int {
		if a.StationCount != b.StationCount {
			return b.StationCount - a.StationCount
		}
		return strings.Compare(a.Name, b.Name)
	})
	return states, nil
}

// FetchTags returns the complete tag index, most stations first. Empty tags,
// tags without stations, and duplicates are removed. Duplicates are tags that
// read the same once case, terminal controls, and runs of whitespace are
// ignored; their counts are combined under the most popular spelling, and
// each distinct raw spelling is kept so that a station lookup loses none.
func FetchTags() ([]Tag, error) {
	return fetchTags(context.Background()) // ddsonic: cancellable (#297)
}

func fetchTags(ctx context.Context) ([]Tag, error) {
	v := url.Values{}
	v.Set("order", "stationcount")
	v.Set("reverse", "true")
	v.Set("hidebroken", "true")
	v.Set("limit", "100000")

	var raw []Tag
	if err := fetchJSONContext(ctx, radioBrowserBase+"/tags?"+v.Encode(), &raw); err != nil {
		return nil, fmt.Errorf("fetch tags: %w", err)
	}

	tags := make([]Tag, 0, len(raw))
	byKey := make(map[string]int, len(raw))
	for _, tag := range raw {
		name := strings.TrimSpace(tag.Name)
		key := tagKey(name)
		if key == "" || tag.StationCount <= 0 {
			continue
		}
		if i, seen := byKey[key]; seen {
			tags[i].StationCount += tag.StationCount
			// Case-only variants already match each other in the directory.
			if !slices.ContainsFunc(tags[i].variants, func(v string) bool { return strings.EqualFold(v, name) }) {
				tags[i].variants = append(tags[i].variants, name)
			}
			continue
		}
		byKey[key] = len(tags)
		tags = append(tags, Tag{Name: name, StationCount: tag.StationCount, variants: []string{name}})
	}
	slices.SortFunc(tags, func(a, b Tag) int {
		if a.StationCount != b.StationCount {
			return b.StationCount - a.StationCount
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return tags, nil
}

// tagKey is the grouping identity of a directory tag: its readable label,
// compared without case.
func tagKey(name string) string {
	return strings.ToLower(sanitizeTagLabel(name))
}

// fetchJSON reads a JSON document from the Radio Browser API, reading at most
// maxCatalogBody bytes. ddsonic: a transient failure falls back to a mirror
// (catalog_mirrors_ddsonic.go).
func fetchJSON(u string, out any) error {
	return fetchJSONContext(context.Background(), u, out)
}

// decodeBounded decodes the JSON document in r into out, failing when r holds
// more than limit bytes. One byte past the cap is read so an oversized
// response is reported as such rather than truncated into a partial document.
func decodeBounded(r io.Reader, limit int64, out any) error {
	body, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return err
	}
	if int64(len(body)) > limit {
		return fmt.Errorf("response exceeds %d bytes", limit)
	}
	return json.Unmarshal(body, out)
}

// get performs one GET as ddsonic and fails on any status but 200. Callers
// close the body.
func get(ctx context.Context, client *http.Client, u string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", appmeta.UserAgent()) // ddsonic

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, &httpStatusError{resp.StatusCode} // ddsonic: classified by mirror fallback
	}
	return resp, nil
}
