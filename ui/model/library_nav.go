package model

// ddsonic: the library navigation stack (Music → source → concept → item).
// The library owns the main screen; the playback chrome around it is
// cliamp's, untouched. Upstream files reach this code only through small
// "// ddsonic:" hooks (handleKey, Update, activeScreen, activeOverlay, the
// layout, the key bar and the SRC row).

import (
	"cmp"
	"context"
	"errors"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/favorites"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/playlist"
)

// libraryLoadTimeout bounds one level load. Spotify libraries page slowly
// until Milestone 2's catalog removes the wait.
const libraryLoadTimeout = 5 * time.Minute

type libraryState struct {
	// visible is false while Tab has handed the screen to the queue.
	visible bool
	stack   []libFrame
	gen     uint64 // request generation shared by loads, plays and sign-ins
	// fits caches the queue's and Up next's row columns (library_rows.go).
	fits *libFits
	// border draws the frame's border and rules (library_frame.go).
	border bool
	// art is the info view's artwork, nil when off (ddsonic: library_info.go).
	art *libArt
	// artwork is the Artwork in Track Info setting (library_settings.go).
	artwork *libArtworkSetting
	// enrich is the metadata_enrichment setting (ddsonic: library_info.go).
	enrich bool
	// favicons looks up a station's directory favicon, nil when none is
	// wired in (ddsonic: radio_artwork_ddsonic.go).
	favicons func(context.Context, playlist.Track) (string, error)
	// lookup is Track Info's metadata lookup, nil when no service is wired
	// in (ddsonic: metadata_lookup_ddsonic.go).
	lookup *lookupState
	// enrichSave persists Metadata Enrichment changed in Settings, nil
	// persists nothing; enrichAsking is its question, open before it is
	// turned on (ddsonic: library_settings_metadata_ddsonic.go).
	enrichSave   func(on bool) error
	enrichAsking bool
	// borderSave persists Border changed in Settings, nil persists
	// nothing (ddsonic: library_settings.go).
	borderSave func(on bool) error
	// autoPlay is the Auto Play setting (ddsonic: library_settings.go).
	autoPlay libAutoPlaySetting
	// sources are Settings → Music Sources → each source's Enabled, by
	// source (library_settings_sources_ddsonic.go).
	sources map[string]*libSourceSetting
	// radioRefresh is Settings → Music Sources → Radio → Automatic
	// Refresh (library_settings_radio_ddsonic.go).
	radioRefresh libRadioRefreshSetting
	// homeCountry is Settings → Music Sources → Radio → Home Country
	// (library_settings_home_country_ddsonic.go).
	homeCountry libHomeCountrySetting
	// spotifyRefresh is Settings → Music Sources → Spotify → Automatic
	// Refresh (library_settings_spotify_ddsonic.go).
	spotifyRefresh libSpotifyRefreshSetting
	// normalization is Settings → Playback → Volume Normalization
	// (library_settings_normalization_ddsonic.go).
	normalization libNormalizationSetting
	// albumSort is Settings → Sorting → Albums
	// (library_settings_sorting_ddsonic.go).
	albumSort libAlbumSortSetting

	// ctx is the library's lifetime: foreground work (loads, plays,
	// artwork) derives its timeouts from it, and quitting cancels it, so
	// nothing keeps fetching or writing once ddsonic is on its way out.
	ctx  context.Context
	stop context.CancelFunc

	playGen   uint64
	authGen   uint64
	signingIn bool
	authURL   string
	// signInProvider is the source signing in (library_signin.go).
	signInProvider string

	// Catalog sync status per provider, and the action behind "r".
	sync    map[string]*libSync
	refresh func(provider string)
	// ddsonic: #297. syncLine: the sync line shows; syncLineGen moves on
	// with each sync's start and end, so a dismissal scheduled before
	// either is stale (library_syncline_ddsonic.go).
	syncLine    bool
	syncLineGen uint64
	// refreshRequired is refresh for the sync a sign-in requires
	// (SetCatalogSyncRequired); nil without a catalog runtime.
	refreshRequired func(provider string) uint64
	// auth is who signs in for each synced source that can be signed in to
	// from the library (library_signin.go).
	auth map[string]playlist.Authenticator

	// Search: whether the search frame's input has focus (else its
	// results), the last query (kept when search reopens), and the
	// debounced query waiting to run.
	searchInput   bool
	lastQuery     string
	searchGen     uint64
	filterGen     uint64 // ddsonic: a paged list's filter still settling (#329)
	searchPending bool   // a typed query is waiting for its debounce tick
	// searchTab is the source whose search tab shows, once one is chosen
	// (library_search_tabs.go).
	searchTab string
	// searchType is the result type the shown tab is narrowed to, "" for
	// All; choosing another source resets it.
	searchType string

	// barRows is how many rows the layout gave the key bar (0 before any).
	barRows int

	// favSaving holds the stream URLs of the stations whose f is still
	// being saved (library_favorite.go).
	favSaving map[string]bool

	// ddsonic: #135. The IDs of the channels whose f is still being saved
	// (library_channel_favorite.go).
	chanSaving map[string]bool

	// ddsonic: #324. The Local favorites whose f is still being saved
	// (library_local_favorite.go).
	localSaving map[favorites.LocalItem]bool

	// clearArmed is set by a first X in Recently Played: a second X
	// clears it, any other key cancels (library_recent.go).
	clearArmed bool

	// details is the station Station Details shows while the info view is
	// open from a station list (library_station_details.go); nil for the
	// queue's Track Info.
	details *playlist.Track

	// adding is the add-station form while a has it open in Favorites
	// (library_add_station.go).
	adding *libAddStation

	// removing is the question x asks before removing a station of the
	// listener's own (library_edit_station.go).
	removing *libRemoveStation

	// pins are the root's pinned destinations, and pinSave what persists
	// them; nil pins pins nothing (library_pins.go, ddsonic: #319).
	pins    *library.Pins
	pinSave func([]library.Pin) error
}

// libSync is one provider's catalog sync status as the library shows it.
type libSync struct {
	running     bool
	lastSuccess time.Time
	lastErr     string
	// needsAuth: the source asked for sign-in, in a sync, in playback or in
	// its own search (library_signin.go).
	needsAuth bool
	// authTicket is the ticket of the sync a sign-in required, until that
	// sync has ended: a sync that ends with an older ticket began before the
	// sign-in, and says nothing about it (librarySignedIn).
	authTicket uint64
	// emptyUntilSuccess: the source has nothing to browse before its first
	// success (CatalogStatus.EmptyUntilSuccess).
	emptyUntilSuccess bool
	// listed: an enabled, sync-capable source, given to SetCatalogSync or
	// seen syncing; the sync line lists every one (library_syncline_ddsonic.go).
	listed bool
	// completed: a sync of the source succeeded since the sync line
	// appeared. current: its last success is not yet due for a sync
	// (CatalogStatus.Current, or a success since). unavailable: it cannot
	// sync (CatalogStatus.Unavailable).
	completed, current, unavailable bool
}

// CatalogSyncPhase is the stage a CatalogSyncMsg reports.
type CatalogSyncPhase int

const (
	CatalogSyncStarted CatalogSyncPhase = iota
	CatalogSyncCollectionDone
	CatalogSyncFinished
)

// CatalogSyncMsg reports catalog sync progress to the library. main sends it
// from the sync engine's events.
type CatalogSyncMsg struct {
	Provider   string
	Phase      CatalogSyncPhase
	Collection string // CatalogSyncCollectionDone only
	Err        error
	// Ticket is the latest sync a sign-in required that this run was started
	// to serve (SetCatalogSyncRequired); zero when none.
	Ticket uint64
}

// CatalogChangedMsg reports that a sync changed provider's catalog rows, for
// a source that shows no sync status (radio, whose sync follows a station
// starred or unstarred). main sends it when such a sync finishes.
type CatalogChangedMsg struct {
	Provider string
}

// CatalogStatus is a provider's last sync outcome, read at startup.
type CatalogStatus struct {
	LastSuccess time.Time
	LastError   string
	// EmptyUntilSuccess marks a source with nothing to browse until it
	// has synced once, such as the radio directory before its first
	// import: until then the library does not call it cached.
	EmptyUntilSuccess bool
	// Current: the stored success is not yet due for a sync (ddsonic,
	// Omakase V §4). False for a source that syncs only when asked.
	Current bool
	// Unavailable: the source is on but cannot sync, such as a radio
	// directory whose database did not open (ddsonic, Omakase V §4).
	Unavailable bool
}

// SetCatalogSync gives the library each provider's stored sync status and
// the function "r" calls to sync now: with the provider of the catalog level
// being browsed, or "" for every provider. refresh must not block.
func (m *Model) SetCatalogSync(status map[string]CatalogStatus, refresh func(provider string)) {
	m.lib.sync = make(map[string]*libSync, len(status))
	for provider, st := range status {
		m.lib.sync[provider] = &libSync{lastSuccess: st.LastSuccess, lastErr: st.LastError,
			emptyUntilSuccess: st.EmptyUntilSuccess, listed: true,
			current: st.Current, unavailable: st.Unavailable}
	}
	m.lib.refresh = refresh
}

// SetCatalogSyncRequired gives the library the function a successful sign-in
// calls: it syncs provider even when an older sync still runs, after it, and
// returns the ticket that sync's messages will carry. It must not block.
func (m *Model) SetCatalogSyncRequired(required func(provider string) uint64) {
	m.lib.refreshRequired = required
}

// libCatalogProvider is the provider of the nearest catalog level on the
// stack, from the top down, or "" outside any (the Music root).
func (m *Model) libCatalogProvider() string {
	for i := len(m.lib.stack) - 1; i >= 0; i-- {
		if cl, ok := m.lib.stack[i].level.(library.CatalogLevel); ok {
			return cl.CatalogProvider()
		}
	}
	return ""
}

func (m *Model) libSyncState(provider string) *libSync {
	if m.lib.sync == nil {
		m.lib.sync = map[string]*libSync{}
	}
	st := m.lib.sync[provider]
	if st == nil {
		st = &libSync{}
		m.lib.sync[provider] = st
	}
	return st
}

// libFrame is one level on the navigation stack. Popping keeps the parent's
// cursor, so Back returns to the row that was opened.
type libFrame struct {
	level   library.Level
	entries []library.Entry
	cursor  int
	scroll  int
	err     error
	gen     uint64
	cancel  context.CancelFunc // non-nil while a load is in flight
	// keepID, set by a refresh, is the entry ID the cursor returns to once
	// the reloaded rows arrive.
	keepID string
	// stale marks a catalog level below the top whose provider synced since
	// it loaded; it reloads when it becomes the top again.
	stale bool
	// source is the catalog provider of the level's content, from the row
	// that opened it (or its frame); "" where sources mix.
	source string
	// needs is each row's width, and column the widest (setEntries,
	// library_rows.go).
	needs  []int
	column int
	// rows are the entries as rendered lines (with section headings),
	// numbers each track's number, and rowOf each entry's line: set with
	// the entries, so a render costs the lines in view, not the list.
	rows    []libRow
	numbers []int
	rowOf   []int
	cols    libCols // the fields of its browsable rows
	// trackCols are the fields of its track rows.
	trackCols libCols
	// tabs, on search, are every source tab's rows, of which entries are
	// the shown tab's (library_search_tabs.go).
	tabs *libSearchTabs
	// In a list S sorts (library_sort.go): the rows as the last load
	// returned them, the order they show in, and which loaded row each
	// shown row is.
	loaded []library.Entry
	sort   library.Sort
	order  []int
	// fresh is set until the frame's first rows land: they show in the
	// order it opened in (library_sort.go).
	fresh bool
	// cut is what the load whose rows the frame shows said about a limit
	// cutting them (library.CappedLevel), for its note.
	cut bool
	// In a paged list (library_paging.go): the next page's token, "" once
	// every row is loaded, and the load of that page in flight. total is
	// how many rows a library.CountedLevel holds in all, 0 when unknown.
	next     string
	total    int
	moreGen  uint64
	moreStop context.CancelFunc
	// ddsonic (#329): the inline filter (library_filter_ddsonic.go). all
	// are the rows in the order shown before it narrows them, allNumbers
	// their track numbers; entries are the rows it keeps and shown which
	// row of all each is (nil while it keeps every row).
	all        []library.Entry
	allNumbers []int
	shown      []int
	folded     []string // each row of all's name as the filter matches it, once asked
	filter     libFilter
}

func (f *libFrame) loading() bool { return f.cancel != nil }

type libraryLoadedMsg struct {
	gen     uint64
	entries []library.Entry
	err     error
	cut     bool // library.CappedLevel's, kept only with the entries
	// next is a paged list's next page token, total its rows in all when
	// it counts them (library_paging.go).
	next  string
	total int
	// unchanged: a catalog reread found the rows came from the provider,
	// so they stay (library.CachedLevel).
	unchanged bool
}

type libraryPlayMsg struct {
	gen    uint64
	title  string
	source string
	tracks []playlist.Track
	index  int // the track to start at
	err    error
}

type libraryAuthDoneMsg struct {
	gen uint64
	err error
	// provider is the source that signed in (library_signin.go).
	provider string
}

// SetLibrary makes the library the main screen, starting at root. root must
// load without I/O (a static menu), because Init cannot issue its load.
func (m *Model) SetLibrary(root library.Level) {
	entries, err := root.Load(context.Background())
	m.lib = libraryState{visible: true, stack: []libFrame{{level: root, err: err}}, fits: &libFits{}}
	m.lib.ctx, m.lib.stop = context.WithCancel(context.Background())
	m.lib.stack[0].setEntries(entries)
	m.focus = focusPlaylist
}

func (m Model) libraryEnabled() bool { return len(m.lib.stack) > 0 }

// libContext is the parent of foreground library work: the library's
// lifetime, or Background for a model without a library (tests).
func (m Model) libContext() context.Context {
	if m.lib.ctx != nil {
		return m.lib.ctx
	}
	return context.Background()
}

// libStop cancels foreground library work as ddsonic quits.
func (m *Model) libStop() {
	m.lookupQuit() // ddsonic: metadata_lookup_ddsonic.go
	if m.lib.stop != nil {
		m.lib.stop()
	}
}

// StopLibrary cancels foreground library work once the program has ended.
// main calls it on every way out: a signal ends the program without the
// model's own quit.
func (m Model) StopLibrary() { m.libStop() }

func (m Model) libraryVisible() bool { return m.libraryEnabled() && m.lib.visible }

func (m *Model) libTop() *libFrame { return &m.lib.stack[len(m.lib.stack)-1] }

// libFrameByGen is the frame whose load has generation gen, or nil once
// that frame was popped or reloaded since.
func (m *Model) libFrameByGen(gen uint64) *libFrame {
	for i := range m.lib.stack {
		if m.lib.stack[i].gen == gen {
			return &m.lib.stack[i]
		}
	}
	return nil
}

func (m *Model) libraryPush(level library.Level, source string) tea.Cmd {
	m.lib.stack = append(m.lib.stack, libFrame{level: level, source: source, sort: m.libOpeningSort(level), fresh: true})
	return m.libraryLoad()
}

// libraryLoad (re)loads the top level, superseding any load in flight.
func (m *Model) libraryLoad() tea.Cmd { return m.libraryLoadAt("") }

// libraryLoadAt is libraryLoad, which in a paged list reads on until the
// row whose ID is seek is loaded, so it can be highlighted (#329).
func (m *Model) libraryLoadAt(seek string) tea.Cmd {
	f := m.libTop()
	if f.cancel != nil {
		f.cancel()
	}
	f.stopMore()
	ctx, cancel := context.WithTimeout(m.libContext(), libraryLoadTimeout)
	f.gen = nextRequest(&m.lib.gen)
	f.cancel = cancel
	f.err = nil
	level, gen, sort := f.level, f.gen, f.sort
	return func() tea.Msg {
		defer cancel()
		if pl, ok := level.(library.PagedLevel); ok { // ddsonic: library_paging.go
			return libSeekPages(ctx, pl, sort, libFirstPage(ctx, pl, sort, gen).(libraryLoadedMsg), seek)
		}
		if cl, ok := level.(library.CappedLevel); ok {
			entries, cut, err := cl.LoadCapped(ctx)
			return libraryLoadedMsg{gen: gen, entries: entries, err: err, cut: cut}
		}
		entries, err := level.Load(ctx)
		return libraryLoadedMsg{gen: gen, entries: entries, err: err}
	}
}

func (m *Model) libraryPop() tea.Cmd {
	if len(m.lib.stack) <= 1 {
		return nil
	}
	if f := m.libTop(); f.cancel != nil {
		f.cancel()
	}
	m.libTop().stopMore()
	m.lib.stack = m.lib.stack[:len(m.lib.stack)-1]
	if f := m.libTop(); f.stale {
		return m.libraryRefreshTop()
	}
	return nil
}

// libraryRefreshCached rereads the top level from the catalog alone
// (library.CachedLevel), keeping the cursor on its row, so a sync never sets
// off the live calls its Load may make.
func (m *Model) libraryRefreshCached(cl library.CachedLevel) tea.Cmd {
	f := m.libTop()
	keep := ""
	if f.cursor >= 0 && f.cursor < len(f.entries) {
		keep = f.entries[f.cursor].ID
	}
	if f.cancel != nil {
		f.cancel()
	}
	ctx, cancel := context.WithTimeout(m.libContext(), libraryLoadTimeout)
	f.gen = nextRequest(&m.lib.gen)
	f.cancel = cancel
	f.keepID, f.stale = keep, false
	gen := f.gen
	return func() tea.Msg {
		defer cancel()
		entries, ok, err := cl.LoadCached(ctx)
		return libraryLoadedMsg{gen: gen, entries: entries, err: err, unchanged: !ok}
	}
}

// libraryRereadIfStale rereads frame f, the top, when a sync changed its
// rows while its load ran.
func (m *Model) libraryRereadIfStale(f *libFrame) tea.Cmd {
	if _, ok := f.level.(library.CachedLevel); ok && f.stale && f == m.libTop() {
		return m.libraryRefreshTop()
	}
	return nil
}

// libraryRefreshTop rereads the top level after a sync changed its rows:
// a catalog level loads again; a cached level rereads the catalog, or, while
// its first load (perhaps live) is still running, once that load lands.
func (m *Model) libraryRefreshTop() tea.Cmd {
	f := m.libTop()
	if cl, ok := f.level.(library.CachedLevel); ok {
		if f.loading() {
			f.stale = true
			return nil
		}
		return m.libraryRefreshCached(cl)
	}
	return m.libraryRefresh()
}

// libraryRefresh reloads the top level in place: the rows stay on screen
// until the new ones arrive, and the cursor returns to the same item.
func (m *Model) libraryRefresh() tea.Cmd {
	f := m.libTop()
	keep := ""
	if f.cursor >= 0 && f.cursor < len(f.entries) {
		keep = f.entries[f.cursor].ID
	}
	cmd := m.libraryLoad()
	f.keepID, f.stale = keep, false
	return cmd
}

// libraryCatalogChanged refreshes the visible level if a sync of provider
// changed it, and marks the catalog levels beneath it stale. The starred
// stations change with radio's (library_favorite.go).
func (m *Model) libraryCatalogChanged(provider string) tea.Cmd {
	if !m.libraryEnabled() {
		return nil
	}
	// A level of every source (CatalogProvider "") changes with each.
	isCatalog := func(f *libFrame) bool {
		if cl, ok := f.level.(library.CachedLevel); ok {
			return cl.CachedProvider() == provider
		}
		if _, ok := f.level.(library.StarredStationsLevel); ok {
			return provider == catalog.Radio
		}
		cl, ok := f.level.(library.CatalogLevel)
		return ok && (cl.CatalogProvider() == provider || cl.CatalogProvider() == "")
	}
	for i := range m.lib.stack[:len(m.lib.stack)-1] {
		if isCatalog(&m.lib.stack[i]) {
			m.lib.stack[i].stale = true
		}
	}
	// A load in flight may have read the rows before this sync wrote them;
	// refreshing supersedes it.
	if top := m.libTop(); isCatalog(top) {
		return m.libraryRefreshTop()
	}
	return nil
}

// handleLibraryMsg handles the library's own messages. ok reports whether msg
// was consumed; the auth URL is also left for cliamp's handler.
func (m *Model) handleLibraryMsg(msg tea.Msg) (tea.Cmd, bool) {
	if m.handleArtworkMsg(msg) { // the info view's artwork (library_info.go)
		return nil, true
	}
	if m.handleLookupMsg(msg) { // Track Info's metadata lookup (metadata_lookup_ddsonic.go)
		return nil, true
	}
	if m.handleAlbumMsg(msg) { // a station's album cover (radio_album_cover_ddsonic.go)
		return nil, true
	}
	switch msg := msg.(type) {
	case libraryLoadedMsg:
		// The load goes to the frame that asked for it, which may no longer
		// be the top: a refresh can land after its level opened a child.
		f := m.libFrameByGen(msg.gen)
		if f == nil {
			return nil, true
		}
		f.cancel = nil
		if msg.unchanged {
			f.keepID = ""
			return m.libraryRereadIfStale(f), true
		}
		f.err = msg.err
		if msg.err == nil {
			msg.entries = m.libSettingValues(msg.entries) // a setting row shows its value (library_settings.go)
			f.next, f.total = msg.next, msg.total         // a paged list's next page and size (library_paging.go)
			f.cut = msg.cut                               // a failed load keeps what the rows shown said
			if !m.libSearchLoaded(f, msg.entries) {       // search's tabs keep their own cursors
				f.setLoaded(msg.entries) // in its order, where S sorts it (library_sort.go)
				f.cursor = min(f.cursor, max(len(f.entries)-1, 0))
				if f.keepID != "" {
					for i, e := range f.entries {
						if e.ID == f.keepID {
							f.cursor = i
							break
						}
					}
				}
			}
			m.libApplySignInRow(f)
			if f == m.libTop() {
				m.libAdjustScroll()
			}
		}
		f.keepID = ""
		return m.libraryRereadIfStale(f), true

	case CatalogSyncMsg:
		st := m.libSyncState(msg.Provider)
		if msg.Provider == library.RadioDirectorySource || msg.Provider == catalog.Spotify {
			// ddsonic: Settings' Refresh Now shows it (library_settings_radio_ddsonic.go,
			// library_settings_spotify_ddsonic.go).
			defer m.libShowSettingValues()
		}
		switch msg.Phase {
		case CatalogSyncStarted:
			st.running = true
			m.libSyncLineStarted(msg.Provider)
		case CatalogSyncCollectionDone:
			if msg.Err == nil {
				return m.libraryCatalogChanged(msg.Provider), true
			}
		case CatalogSyncFinished:
			if st.authTicket != 0 && msg.Ticket < st.authTicket {
				// A sync that began before the sign-in: the one the sign-in
				// required follows it. Its rows are reread; its verdict on
				// the sign-in, and its error, are about the old sign-in.
				return m.libraryCatalogChanged(msg.Provider), true
			}
			st.authTicket = 0
			st.running = false
			switch {
			case msg.Err == nil:
				st.lastSuccess, st.lastErr = time.Now(), ""
				st.completed, st.current, st.unavailable = true, true, false
			case !errors.Is(msg.Err, context.Canceled):
				st.lastErr, st.current = msg.Err.Error(), false
			}
			m.libSyncEndedAuth(msg.Provider, msg.Err)
			// The sync's final sweep may have deleted rows the collections'
			// rereads still found; reread after it (failed collections
			// included: the sweep runs after those too).
			return tea.Batch(m.libraryCatalogChanged(msg.Provider), m.libSyncLineSettle()), true
		}
		return nil, true

	case libSyncDismissMsg: // ddsonic: #297
		m.libSyncLineDismiss(msg)
		return nil, true

	case CatalogChangedMsg:
		return m.libraryCatalogChanged(msg.Provider), true

	case libraryMoreMsg: // ddsonic: library_paging.go
		return m.libraryMoreLoaded(msg), true

	case libFavoriteSavedMsg:
		return m.libFavoriteSaved(msg), true

	case libStationAddedMsg: // ddsonic: library_add_station.go
		return m.libStationAdded(msg), true

	case libStationRemovedMsg: // ddsonic: library_edit_station.go
		return m.libStationRemoved(msg), true

	case libStationsTransferredMsg: // ddsonic: library_transfer_station.go
		return m.libStationsTransferred(msg), true

	case libChannelFavoriteSavedMsg: // ddsonic: #135
		return m.libChannelFavoriteSaved(msg), true
	case libLocalFavoriteSavedMsg: // ddsonic: #324
		return m.libLocalFavoriteSaved(msg), true

	case libraryPlayMsg:
		if msg.gen != m.lib.playGen {
			return nil, true
		}
		if msg.err != nil {
			m.status.Errorf(statusTTLDefault, "%s: %s", msg.title, msg.err)
			return nil, true
		}
		if len(msg.tracks) == 0 {
			m.status.Warningf(statusTTLDefault, "%s: nothing to play", msg.title)
			return nil, true
		}
		return m.libraryPlayTracks(msg.tracks, min(max(msg.index, 0), len(msg.tracks)-1), msg.source), true

	case librarySearchTickMsg:
		return m.handleLibrarySearchTick(msg), true
	case libFilterTickMsg: // ddsonic: #329
		return m.handleLibFilterTick(msg), true

	case libraryAuthDoneMsg:
		if msg.gen != m.lib.authGen || !m.libraryEnabled() {
			return nil, true
		}
		return m.librarySignedIn(msg), true

	case ProvAuthURLMsg:
		if m.lib.signingIn {
			m.lib.authURL = msg.URL
		}
	}
	return nil, false
}

// librarySkip plays the next track, or the previous one, as cliamp's < and >
// do.
func (m *Model) librarySkip(next bool) tea.Cmd {
	refresh := m.scrobbleCurrent()
	cmd := m.skipByUser(next)
	m.notifyPlayback()
	return tea.Batch(refresh, cmd)
}

// handleLibraryKey owns the main screen's keys when the library is enabled.
// handled=false passes the key on to cliamp's handlers.
func (m *Model) handleLibraryKey(msg tea.KeyPressMsg) (cmd tea.Cmd, handled bool) {
	if !m.libraryEnabled() {
		return nil, false
	}
	key := msg.String()

	if !m.lib.visible {
		switch key {
		case "tab", "esc", "b":
			m.lib.visible = true
			return nil, true
		case "p", "n":
			return m.librarySkip(key == "n"), true
		case "f":
			return m.libToggleFavorite(), true
		case "X":
			return m.libClearQueue(), true
		case "u": // ddsonic (#325): u, not Ctrl+Z
			return m.undoPlaylistMutation(), true
		}
		return nil, !queuePassthroughKeys[key] && !libraryPassthroughKeys[key]
	}

	if m.lib.adding != nil { // ddsonic: the form takes the keys (library_add_station.go)
		return m.handleLibAddStationKey(msg), true
	}
	if m.lib.removing != nil { // ddsonic: the question takes the keys (library_edit_station.go)
		return m.handleLibRemoveStationKey(msg), true
	}
	if m.lib.enrichAsking { // ddsonic: the question takes the keys (library_settings_metadata_ddsonic.go)
		m.handleLibMetadataAskKey(msg)
		return nil, true
	}

	if sl, ok := m.libSearchLevel(); ok {
		// The Shift+arrows choose the source and the type, from the query
		// too, ahead of the text editor (library_search_tabs.go).
		if m.libSearchSelectorKey(key) {
			m.libAdjustScroll()
			return nil, true
		}
		if m.lib.searchInput {
			return m.handleLibrarySearchInput(msg, sl), true
		}
		switch key {
		case "/", "esc", "h", "left", "backspace":
			m.lib.searchInput = true // back to the query
			return nil, true
		case "r":
			return nil, true // sync belongs to the browse views, not results
		}
	}

	if m.libTop().filter.input && m.lib.visible { // ddsonic: the filter's line takes the keys (#329)
		return m.handleLibFilterInput(msg), true
	}

	if key != "X" {
		m.lib.clearArmed = false // ddsonic: a second X clears (library_recent.go)
	}
	f := m.libTop()
	n := len(f.entries)
	page := max(m.libListBudget()-1, 1)
	switch key {
	case "X":
		return m.libClearRecent(), true
	case "up", "k":
		if f.hasMore() { // a paged list does not wrap to a row in its middle
			f.cursor = max(f.cursor-1, 0)
		} else if n > 0 {
			f.cursor = (f.cursor - 1 + n) % n
		}
	case "down", "j":
		if f.hasMore() {
			f.cursor = max(min(f.cursor+1, n-1), 0)
		} else if n > 0 {
			f.cursor = (f.cursor + 1) % n
		}
	case "g", "home":
		f.cursor = 0
	case "G", "end":
		f.cursor = max(n-1, 0)
	case "pgup", "ctrl+u":
		f.cursor = max(f.cursor-page, 0)
	case "pgdown", "ctrl+d":
		f.cursor = max(min(f.cursor+page, n-1), 0)
	case "enter", "l", "right":
		return m.libraryActivate(), true
	case "p", "n":
		return m.librarySkip(key == "n"), true
	case "esc", "h", "left", "backspace":
		if key == "esc" && f.filter.on { // ddsonic: Esc clears the filter first (#329)
			return m.libClearFilter(), true
		}
		cmd := m.libraryPop()
		m.libAdjustScroll()
		return cmd, true
	case "r":
		if m.lib.refresh != nil {
			m.status.Showf(statusTTLDefault, "Syncing library…")
			m.lib.refresh(m.libCatalogProvider()) // starts the sync in the background
			return nil, true
		}
	case "tab":
		m.lib.visible = false
		m.focus = focusPlaylist
		return nil, true
	case "/":
		// ddsonic: / is a list's filter and nothing else; Search opens from
		// its row at Music (#329, owner 7571189253).
		if m.libFilterable() {
			m.libOpenFilter()
		}
		return nil, true
	case "space":
		return m.togglePlayPause(), true
	case "f":
		return m.libToggleFavorite(), true
	case "a":
		m.libOpenAddStation()
		return nil, true
	case "e":
		m.libOpenEditStation()
		return nil, true
	case "x":
		m.libAskRemoveStation()
		return nil, true
	case "I", "E": // ddsonic: library_transfer_station.go
		m.libOpenTransfer(key == "E")
		return nil, true
	case "i":
		return m.libOpenStationDetails(), true
	case "P": // ddsonic: #319 (library_pins.go)
		m.libTogglePin()
		m.libAdjustScroll()
		return nil, true
	case "shift+up", "shift+down":
		m.libMovePin(key == "shift+down")
		m.libAdjustScroll()
		return nil, true
	case "z":
		m.libSurprise()
	case "S":
		// Sort the list S sorts; elsewhere S does nothing, as before. o,
		// which reordered Albums, is retired with no alias (#301).
		cmd := m.libSort()
		m.libAdjustScroll()
		return cmd, true
	default:
		return nil, !libraryPassthroughKeys[key]
	}
	m.libAdjustScroll()
	return m.libMore(), true // a paged list's next page, near its end
}

// libraryActivate acts on the highlighted row: open, play, or run its intent.
// On an error screen it signs in or retries instead.
func (m *Model) libraryActivate() tea.Cmd {
	f := m.libTop()
	if f.loading() || m.libSigningInHere(f) || f.libFilterPending() { // ddsonic: rows of an older filter text (#329)
		return nil
	}
	if provider, ok := m.libPending(f); ok {
		if m.libSyncState(provider).needsAuth {
			return m.librarySignInProvider(provider)
		}
		return nil
	}
	if f.err != nil {
		// Only a source that signs in from the library does: any other
		// provider's "sign-in required" is retried, never signed in to.
		if provider, ok := m.libFrameSignIn(f); ok && errors.Is(f.err, playlist.ErrNeedsAuth) {
			return m.librarySignInProvider(provider)
		}
		return m.libraryLoad()
	}
	if f.cursor < 0 || f.cursor >= len(f.entries) {
		return nil
	}
	e := f.entries[f.cursor]
	source := cmp.Or(e.Source, f.source)
	m.libSleepCommand(e) // a row that plays is a transport command (sleep_ddsonic.go)
	switch {
	case e.Open != nil:
		if sl, ok := e.Open.(library.SearchLevel); ok {
			return m.libraryOpenSearch(sl)
		}
		return m.libraryPush(e.Open, source)
	case e.Track != nil && e.PlayFrom != nil:
		return m.libraryPlayFrom(e, source)
	case e.Track != nil:
		// The whole list plays, as from it unfiltered (#329).
		tracks, at := library.Tracks(f.all, f.allIndex(f.cursor))
		return m.libraryPlayTracks(tracks, at, source)
	case e.Play != nil:
		gen := nextRequest(&m.lib.gen)
		m.lib.playGen = gen
		m.status.Showf(statusTTLLong, "Loading %s…", e.Title)
		play, title, parent, channel := e.Play, e.Title, m.libContext(), e.Channel
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(parent, libraryLoadTimeout)
			defer cancel()
			tracks, err := play(ctx)
			tracks = withChannel(tracks, channel) // ddsonic: Recently Played knows the channel
			return libraryPlayMsg{gen: gen, title: title, source: source, tracks: tracks, err: err}
		}
	case e.Intent == library.IntentSignIn:
		return m.librarySignInProvider(e.Source)
	case e.Intent == library.IntentFolders:
		m.openFileBrowser()
	case e.Intent == library.IntentSetting:
		return m.libToggleSetting(e.Setting) // library_settings.go
	case e.Intent == library.IntentSearch:
		if e.Query != "" {
			return m.openProviderSearchQuery(e.Provider, e.Query)
		}
		m.openProviderSearchWith(e.Provider)
	}
	return nil
}

// retireLibraryPlay drops a library play still resolving (an album or a
// searched track's album loading): a newer intent replaced the queue,
// stopped playback, or picked a track in the queue, and the old result must
// not land on top of it. Request generations start at 1, so 0 matches none.
func (m *Model) retireLibraryPlay() { m.lib.playGen = 0 }

// skipByUser is an explicit next or previous (a key, IPC, MPRIS, a
// plugin). Unlike the automatic advance at a track's end, it is a newer
// intent, so it retires a pending library play.
func (m *Model) skipByUser(next bool) tea.Cmd {
	m.sleepCommand() // a transport command (sleep_ddsonic.go)
	m.retireLibraryPlay()
	if next {
		return m.nextTrack()
	}
	return m.prevTrack()
}

// libEndSignIn clears the sign-in screen.
func (m *Model) libEndSignIn() {
	m.lib.signingIn = false
	m.lib.authURL = ""
	m.lib.signInProvider = ""
}

// libraryPlayTracks replaces the queue with tracks and plays tracks[index],
// the way an album or playlist plays in a library player. The library stays
// on screen; Tab shows the queue. Each track records source for SRC.
func (m *Model) libraryPlayTracks(tracks []playlist.Track, index int, source string) tea.Cmd {
	if index < 0 || index >= len(tracks) {
		return nil
	}
	tracks = withLibrarySource(tracks, source)
	m.player.Stop()
	m.player.ClearPreload()
	m.preloading = false
	m.retireTracksPaging()
	m.replacePlaylist(tracks)
	m.loadedPlaylist = ""
	m.activeProviderPlaylistID = ""
	m.setHeaderStateFromTracks(tracks)
	m.playlist.SetIndex(index)
	m.plCursor = index
	m.plScroll = 0
	m.adjustScroll()
	if len(tracks) > 1 {
		m.status.Showf(statusTTLMedium, "Playing: %s (%d tracks)", tracks[index].DisplayName(), len(tracks))
	} else {
		m.status.Showf(statusTTLMedium, "Playing: %s", tracks[index].DisplayName())
	}
	cmd := m.playCurrentTrack()
	m.notifyPlayback()
	return cmd
}
