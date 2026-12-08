package library

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/internal/ambient"
	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/provider"
)

// SearchLevel is the search screen: its rows are the results for Query. The
// UI swaps in WithQuery's level as the user types, so a level never changes
// while it loads.
//
// Results are shown a source at a time, each source in its own tab. Sources
// are the tabs, in order: every source set up, whether or not it has
// matches, so the tabs stay put while the user types. Each row's Source
// names its tab, and the rows of each tab come together, in tab order.
type SearchLevel interface {
	Level
	Query() string
	WithQuery(query string) SearchLevel
	Sources() []string
}

// SearchTyper is a SearchLevel whose sources' results come in types (the
// headings of their sections) that a tab can be narrowed to. SearchTypes is
// what source can really return, in the order its sections show; a source
// with fewer than two has nothing to choose among.
type SearchTyper interface {
	SearchTypes(source string) []string
}

// SearchBeyond reports whether e is a row that searches beyond the catalog
// (a live search, the radio directory), which every type of its tab keeps.
func SearchBeyond(e Entry) bool { return e.Section == beyondSection }

// SearchMatched reports whether a tab's rows hold a result, rather than
// only the "no matches" row and the rows that search beyond the catalog.
func SearchMatched(rows []Entry) bool {
	return slices.ContainsFunc(rows, func(e Entry) bool { return e.Section != "" && e.Section != beyondSection })
}

// Search sections, in the order they are shown, and how many results each
// shows before a "More…" row.
var searchSections = []struct {
	kind    catalog.SearchKind
	heading string
	limit   int
}{
	{catalog.SearchArtist, "Artists", 5},
	{catalog.SearchAlbum, "Albums", 8},
	{catalog.SearchTrack, "Tracks", 20},
	{catalog.SearchPlaylist, "Playlists", 5},
	{catalog.SearchStation, "Stations", 5},
}

// searchFetch is one more than the largest section, so a full section
// knows it has more.
var searchFetch = func() int {
	n := 0
	for _, sec := range searchSections {
		n = max(n, sec.limit)
	}
	return n + 1
}()

const (
	// moreLimit caps a "More…" list.
	moreLimit = 200

	beyondSection = "Beyond your library"
	noMatches     = "No matches in your library"
)

// stationSearcher is the radio provider's directory search, each station
// with its votes.
type stationSearcher interface {
	SearchStations(query string) ([]provider.RankedTrack, error)
}

// cappedStationSearcher is a stationSearcher that can also say whether the
// directory's limit cut a search (provider.CappedGenreBrowser's cut).
type cappedStationSearcher interface {
	SearchStationsCapped(query string) ([]provider.RankedTrack, bool, error)
}

// contextStationSearcher is cappedStationSearcher stopped when the level's
// load is (ddsonic, #297): leaving or replacing the search stops the
// directory lookup.
type contextStationSearcher interface {
	SearchStationsCappedContext(ctx context.Context, query string) ([]provider.RankedTrack, bool, error)
}

// searchLoad is st's search for text, stopped with the load's context and
// saying whether the limit cut it when st can.
func searchLoad(st stationSearcher, text string) stationsLoad {
	if cs, ok := st.(contextStationSearcher); ok {
		return func(ctx context.Context) ([]provider.RankedTrack, bool, error) {
			return cs.SearchStationsCappedContext(ctx, text)
		}
	}
	if cs, ok := st.(cappedStationSearcher); ok {
		return func(context.Context) ([]provider.RankedTrack, bool, error) { return cs.SearchStationsCapped(text) }
	}
	return rankedLoad(func() ([]provider.RankedTrack, error) { return st.SearchStations(text) })
}

// catalogView reads the catalog across sources, for search and the Library
// menu, and builds rows with each source's own builders, so a row opens
// exactly as it does while browsing that source.
type catalogView struct {
	cat    catalog.Catalog
	synced map[string]*catalogBrowser // by catalog provider name
	// musicOrder is the synced sources in the order Root lists them.
	musicOrder []string
	local      *catalogBrowser
	// Beyond the catalog: the providers with their own live search, by
	// name, and the radio directory.
	liveSearch []liveSearcher
	// localTab is set when Local is indexed (it has a music folder): a
	// source search can find.
	localTab  bool
	radioProv playlist.Provider
	// ddsonic: radioDir is the persistent station directory, which the
	// radio directory row searches once it is imported (#297).
	radioDir StationDirectory
	// ddsonic: the favorite cliamp radio channels search lists (#135).
	channels    playlist.Provider
	channelFavs func() []ChannelRef
	// ddsonic: Sounds' tab, searched in memory (#47), and the ambient
	// recordings it offers.
	sounds        bool
	ambientSounds []ambient.Recording
}

func newCatalogView(cat catalog.Catalog, src Sources) *catalogView {
	s := &catalogView{cat: cat, synced: map[string]*catalogBrowser{},
		local: localBrowser(cat, src.Local, src.MusicDir), radioProv: src.Radio, radioDir: src.RadioDirectory,
		channels: src.Channels, channelFavs: src.ChannelFavorites, // ddsonic: #135
		localTab: src.MusicDir != "", sounds: src.Sounds, ambientSounds: src.AmbientSounds}
	for _, ss := range src.Synced {
		s.musicOrder = append(s.musicOrder, ss.Provider)
		s.synced[ss.Provider] = syncedBrowser(cat, ss)
		s.addLiveSearch(ss.Provider, ss.Title, ss.Player)
	}
	if s.synced[catalog.Spotify] == nil {
		s.addLiveSearch(catalog.Spotify, "Spotify", src.Spotify) // browsed live, searched live
	}
	return s
}

// liveSearcher is a provider that searches its own service live.
type liveSearcher struct {
	source string // its catalog provider name: its search tab
	name   string
	prov   playlist.Provider
}

func (s *catalogView) addLiveSearch(source, name string, prov playlist.Provider) {
	if _, ok := prov.(provider.Searcher); ok {
		s.liveSearch = append(s.liveSearch, liveSearcher{source, name, prov})
	}
}

// searchSources are search's tabs, in the Music root's curated order (#325):
// the synced sources as Root lists them, and Spotify searched live in its
// place after them, then Local, Radio and Sounds, each when set up.
func (s *catalogView) searchSources() []string {
	var out []string
	add := func(p string) {
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	for _, p := range s.musicOrder {
		add(p)
	}
	for _, ls := range s.liveSearch {
		add(ls.source)
	}
	if s.localTab {
		add(catalog.Local)
	}
	if s.radioProv != nil || s.channels != nil && s.channelFavs != nil {
		add(catalog.Radio)
	}
	if s.sounds {
		add(SoundsSource)
	}
	return out
}

// searchTypes are the result types source's tab can show: the kinds its
// rows are built for (a synced source's playlists, Radio's stations), as
// their section headings. Sounds' sections are its lists, not types, and a
// source searched only live has no catalog rows: neither has any.
func (s *catalogView) searchTypes(source string) []string {
	var kinds []catalog.SearchKind
	switch {
	case source == catalog.Radio && slices.Contains(s.searchSources(), catalog.Radio):
		kinds = []catalog.SearchKind{catalog.SearchStation}
	case s.synced[source] != nil:
		kinds = []catalog.SearchKind{catalog.SearchArtist, catalog.SearchAlbum, catalog.SearchTrack, catalog.SearchPlaylist}
	case source == catalog.Local && s.localTab:
		kinds = []catalog.SearchKind{catalog.SearchArtist, catalog.SearchAlbum, catalog.SearchTrack}
	}
	var types []string
	for _, sec := range searchSections {
		if slices.Contains(kinds, sec.kind) {
			types = append(types, sec.heading)
		}
	}
	return types
}

// SearchTypeOf is kind's type, the heading of its section: "Albums".
func SearchTypeOf(kind catalog.SearchKind) string {
	for _, sec := range searchSections {
		if sec.kind == kind {
			return sec.heading
		}
	}
	return ""
}

func (s *catalogView) level(query string) SearchLevel { return &searchLevel{s: s, query: query} }

type searchLevel struct {
	s     *catalogView
	query string
}

// CatalogProvider makes search a catalog level of every source: its results
// come from the catalog alone, so a sync rereads them.
func (l *searchLevel) CatalogProvider() string { return "" }

func (l *searchLevel) Title() string                      { return "Search" }
func (l *searchLevel) Query() string                      { return l.query }
func (l *searchLevel) WithQuery(query string) SearchLevel { return l.s.level(query) }
func (l *searchLevel) Sources() []string                  { return l.s.searchSources() }
func (l *searchLevel) SearchTypes(source string) []string { return l.s.searchTypes(source) }
func (l *searchLevel) Load(ctx context.Context) ([]Entry, error) {
	return l.s.results(ctx, l.query)
}

// results is the search screen for query: each source's tab of rows, in
// which each kind's best results are under its heading, then rows that
// search beyond the catalog.
func (s *catalogView) results(ctx context.Context, query string) ([]Entry, error) {
	q := catalog.ParseQuery(query)
	if q.PatternErr != nil { // ddsonic: #325
		return nil, fmt.Errorf("invalid pattern %w", q.PatternErr)
	}
	if q.Empty() {
		return nil, nil
	}
	// The screen's selectors choose the source and the type, so a source:
	// or type: in the query is ignored: every tab is searched (#325).
	q.Providers, q.Kinds = nil, nil
	channels := channelFavoriteMatches(q, s.channels, s.channelFavs) // ddsonic: #135
	var found catalog.SearchResults
	if scoped := q; s.restrict(&scoped) {
		// Each source's own best results: a large library's many matches
		// cannot take the places of another source's.
		scoped.BySource = true
		var err error
		if found, err = s.cat.Search(ctx, scoped, searchFetch); err != nil {
			return nil, err
		}
	}
	dir := s.importedDirectory(ctx) // ddsonic: #297
	var entries []Entry
	for _, source := range s.searchSources() {
		tab := s.tab(q, query, source, found, channels, dir)
		for i := range tab {
			tab[i].Source = source
		}
		entries = append(entries, tab...)
	}
	return entries, nil
}

// tab is source's rows of the search screen, from all sources' results.
func (s *catalogView) tab(q catalog.Query, query, source string, found catalog.SearchResults, channels []Entry, dir StationDirectory) []Entry {
	if source == SoundsSource { // ddsonic: #47
		if rows := soundMatches(q, s.ambientSounds); len(rows) > 0 {
			return rows
		}
		return []Entry{{Title: noMatches}}
	}
	if source != catalog.Radio {
		channels = nil
	}
	var entries []Entry
	for _, sec := range searchSections {
		var rs []catalog.SearchResult
		for _, r := range found[sec.kind] {
			if r.Provider == source {
				rs = append(rs, r)
			}
		}
		ch := sectionChannels(sec.kind, channels) // ddsonic: #135
		shown := slices.Clip(ch[:min(len(ch), sec.limit)])
		for _, e := range append(shown, s.rows(rs[:min(len(rs), sec.limit-len(shown))])...) {
			e.Section = sec.heading
			entries = append(entries, e)
		}
		if len(ch)+len(rs) > sec.limit { // ddsonic: #135
			one := q
			one.Providers = []string{source}
			// Its list is titled with the source, which its rows do not name.
			entries = append(entries, Entry{
				ID: "more:" + string(sec.kind), Section: sec.heading,
				Title: "More " + strings.ToLower(sec.heading) + "…",
				Open:  s.more(one, sec.kind, SourceLabel(source)+" "+strings.ToLower(sec.heading)),
			})
		}
	}
	if len(entries) == 0 {
		entries = append(entries, Entry{Title: noMatches})
	}
	return append(entries, s.beyond(q, query, source, dir)...)
}

// more lists up to moreLimit results of one kind.
func (s *catalogView) more(q catalog.Query, kind catalog.SearchKind, heading string) Level {
	q.Kinds = []catalog.SearchKind{kind}
	return &catalogLevel{funcLevel{heading, func(ctx context.Context) ([]Entry, error) {
		q := q // loads of this level can overlap; each restricts its own copy
		// ddsonic: #135
		channels := channelFavoriteMatches(q, s.channels, s.channelFavs)
		if !s.restrict(&q) {
			return channels, nil
		}
		found, err := s.cat.Search(ctx, q, moreLimit)
		if err != nil {
			return nil, err
		}
		return append(channels, s.rows(found[kind])...), nil
	}}, "", nil} // read from the catalog alone, so a sync rereads it
}

// restrict limits q to the configured sources, so results of a source that
// is no longer set up (its rows still in the catalog) neither show nor take
// the places of results that would. Providers already set (a "More…"
// list's source) keep only those configured. It reports false when none is left to search.
func (s *catalogView) restrict(q *catalog.Query) bool {
	var sources []string
	for _, p := range s.sources() {
		if len(q.Providers) == 0 || slices.Contains(q.Providers, p) {
			sources = append(sources, p)
		}
	}
	q.Providers = sources
	return len(sources) > 0
}

// sources are the catalog providers whose rows can open or play: the
// synced ones, Local when it has a music folder, and Radio when the radio
// provider is set up. Without a folder Local is not indexed, and the Local
// rows the catalog holds, from a folder set up before, are stale.
func (s *catalogView) sources() []string {
	var out []string
	if s.localTab {
		out = append(out, catalog.Local)
	}
	for p := range s.synced {
		out = append(out, p)
	}
	if s.radioProv != nil {
		out = append(out, catalog.Radio)
	}
	slices.Sort(out)
	return out
}

// rows builds the results' rows, skipping those of unconfigured sources.
func (s *catalogView) rows(results []catalog.SearchResult) []Entry {
	var entries []Entry
	for _, r := range results {
		if e, ok := s.entry(r); ok {
			entries = append(entries, e)
		}
	}
	return entries
}

// beyond is source's rows that search outside the catalog: its own live
// search (Spotify's) or the radio directory, run only when chosen. The
// radio directory row searches dir, the persistent directory, when set,
// and the directory online otherwise. A /pattern/ is never sent anywhere
// (#325): its only row searches dir, when set, as typed (query).
func (s *catalogView) beyond(q catalog.Query, query, source string, dir StationDirectory) []Entry {
	if q.HasPattern() {
		if _, ok := s.radioProv.(stationSearcher); !ok || source != catalog.Radio || dir == nil {
			return nil
		}
		return []Entry{{Section: beyondSection, Title: "Search the radio directory for “" + strings.TrimSpace(query) + "”",
			Open: &directoryPatternLevel{dir: dir, q: q}, Source: catalog.Radio}}
	}
	text := q.Text()
	if text == "" {
		return nil
	}
	var entries []Entry
	for _, ls := range s.liveSearch {
		if ls.source == source {
			entries = append(entries, Entry{Section: beyondSection, Title: "Search " + ls.name + " for “" + text + "”",
				Intent: IntentSearch, Provider: ls.prov, Query: text})
		}
	}
	if st, ok := s.radioProv.(stationSearcher); ok && source == catalog.Radio {
		open := directoryStationsLevel("Radio directory", s.radioProv, searchLoad(st, text))
		if dir != nil { // ddsonic: #297
			open = &directorySearchLevel{dir: dir, text: text}
		}
		entries = append(entries, Entry{Section: beyondSection, Title: "Search the radio directory for “" + text + "”",
			Open: open, Source: catalog.Radio})
	}
	return entries
}

// entry builds a result's row with its source's builder. Its source's tab
// names the source, so the row does not. ok is false for a result whose
// source is not configured.
func (s *catalogView) entry(r catalog.SearchResult) (e Entry, ok bool) {
	switch {
	case r.Artist != nil:
		e, ok = s.artistRow(*r.Artist)
	case r.Album != nil:
		e, ok = s.albumRow(*r.Album)
	case r.Playlist != nil && s.synced[r.Playlist.Ref.Provider] != nil:
		e, ok = s.synced[r.Playlist.Ref.Provider].playlistEntry(*r.Playlist), true
		e.Source = r.Playlist.Ref.Provider
	case r.Track != nil:
		e, ok = s.trackRow(*r.Track, r.Kind == catalog.SearchStation), slices.Contains(s.sources(), r.Track.Ref.Provider)
	}
	// Kinds share catalog IDs; the kind keeps a row's ID unique.
	e.ID = string(r.Kind) + ":" + e.ID
	return e, ok
}

// trackRow is a searched track's row: Enter plays its album from it, or
// plays a station alone as a live stream.
func (s *catalogView) trackRow(t catalog.Track, station bool) Entry {
	track := PlayableTrack(t)
	e := Entry{ID: catalogID(t.ID), Title: t.Title, Track: &track, PlayFrom: s.albumFrom(t), Source: t.Ref.Provider,
		LocalFavorite: localTrackFavorite(t)}
	if station {
		track.Stream, track.Realtime = true, true
		track.ProviderMeta = s.starredStationMeta(track.Path)
		e.PlayFrom = func(context.Context) ([]playlist.Track, int, error) {
			return []playlist.Track{track}, 0, nil
		}
	}
	return e
}

// starredStationMeta is the station streaming from url as the favorites hold
// it, or nil when it is not starred. The catalog keeps a station's name and
// stream alone, and its stations are the starred ones and radios.toml's; the
// favorite's own track says which directory station a result is, so it can
// be unstarred from the results and from the queue it plays into.
func (s *catalogView) starredStationMeta(url string) map[string]string {
	fs, ok := s.radioProv.(favoriteStations)
	if !ok {
		return nil
	}
	for _, t := range fs.FavoriteTracks() {
		if t.Path == url {
			return t.ProviderMeta
		}
	}
	return nil
}

// artistRow is an artist's row, built by its source. ok is false when the
// source is not configured.
func (s *catalogView) artistRow(a catalog.Artist) (Entry, bool) {
	var e Entry
	switch b := s.synced[a.Ref.Provider]; {
	case b != nil:
		e = b.artistEntry(a)
	case a.Ref.Provider == catalog.Local:
		e = s.local.localArtistEntry(a)
	default:
		return Entry{}, false
	}
	e.Source = a.Ref.Provider
	return e, true
}

// albumRow is an album's row, built by its source. ok is false when the
// source is not configured.
func (s *catalogView) albumRow(a catalog.Album) (Entry, bool) {
	var e Entry
	switch b := s.synced[a.Ref.Provider]; {
	case b != nil:
		e = b.albumEntry(a, a.Artist)
	case a.Ref.Provider == catalog.Local:
		e = s.local.localAlbumEntry(a)
	default:
		return Entry{}, false
	}
	e.Source = a.Ref.Provider
	return e, true
}

// albumFrom plays a searched track's album from that track: the catalog's
// track list, fetched and cached first for an uncached Spotify album. When
// the album cannot be had (offline, no album) it plays just the track.
func (s *catalogView) albumFrom(t catalog.Track) func(ctx context.Context) ([]playlist.Track, int, error) {
	return func(ctx context.Context) ([]playlist.Track, int, error) {
		single := []playlist.Track{PlayableTrack(t)}
		if t.AlbumID == 0 {
			return single, 0, nil
		}
		tracks, cached, err := s.cat.AlbumTracks(ctx, t.AlbumID)
		if err != nil {
			return single, 0, nil
		}
		// An uncached Spotify album holds only the tracks the catalog met
		// elsewhere (liked, in a playlist); playing those as the album would
		// silently skip the rest. A local album is always whole.
		if !cached && t.Ref.Provider != catalog.Local {
			tracks = s.fetchAlbum(ctx, t.AlbumID)
		}
		// The track is found by ref, not ID: if a sync replaced the album
		// and the track since, their old IDs may now be other entities'.
		for i, at := range tracks {
			if at.Ref == t.Ref {
				out := make([]playlist.Track, len(tracks))
				for j, tr := range tracks {
					out[j] = PlayableTrack(tr)
				}
				return out, i, nil
			}
		}
		return single, 0, nil
	}
}

// fetchAlbum fetches and caches an album's tracks, or returns none when it
// cannot (offline, or a catalog without a fetcher).
func (s *catalogView) fetchAlbum(ctx context.Context, albumID int64) []catalog.Track {
	f, ok := s.cat.(catalog.AlbumTrackFetcher)
	if !ok {
		return nil
	}
	album, err := s.cat.Album(ctx, albumID)
	if err != nil {
		return nil
	}
	tracks, err := f.FetchAlbumTracks(ctx, album)
	if err != nil {
		return nil
	}
	return tracks
}

// SourceLabel names a catalog provider for display: "spotify" → "Spotify".
func SourceLabel(provider string) string {
	if provider == "" {
		return ""
	}
	return strings.ToUpper(provider[:1]) + provider[1:]
}
