package model

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/bjarneo/cliamp/external/radio"
	"github.com/bjarneo/cliamp/playlist"
)

func radioFavoriteTestModel(t *testing.T) (Model, *radio.Provider, []playlist.Track) {
	t.Helper()
	t.Setenv("DDSONIC_CONFIG_DIR", t.TempDir())
	favorites := radio.LoadFavorites()
	p := radio.New(radio.Options{Favorites: favorites, Country: radio.CountryDeclined})
	p.AppendCatalog([]radio.CatalogStation{
		{Name: "Playing FM", URL: "https://radio.example/playing"},
		{Name: "Selected FM", URL: "https://radio.example/selected", Country: "Norway", Bitrate: 128},
	})
	var tracks []playlist.Track
	for _, id := range []string{"c:0", "c:1"} {
		got, err := p.Tracks(id)
		if err != nil {
			t.Fatal(err)
		}
		tracks = append(tracks, got...)
	}
	withFrameWidth(t, 180)
	m := keybindingTestModel()
	m.width, m.height = 180, 40
	m.SetRadioFavorites(favorites)
	m.provider = p
	m.providers = append(m.providers, ProviderEntry{Key: "radio", Name: "Radio", Provider: p})
	return m, p, tracks
}

func TestRadioFavoriteFollowsTrackAfterProviderSwitch(t *testing.T) {
	m, p, tracks := radioFavoriteTestModel(t)
	m.replacePlayerPlaylist(append(tracks, playlist.Track{Path: "/music/local.mp3", Title: "Local"}))
	m.plCursor = 1
	// Change the provider pill without replacing the mixed playback queue.
	other := commandsTestProvider{name: "Other"}
	m.provider = other
	cmd := m.handleKey(tea.KeyPressMsg{Text: "f"})
	if cmd != nil || !m.radioFavorites.Contains(tracks[1].Path) || m.provider.Name() != "Other" {
		t.Fatal("radio favorite depended on or refreshed the active provider")
	}
	// The Catalog adapter sees exactly the same favorite and removes it.
	if added, _, err := p.ToggleFavorite("c:1"); err != nil || added {
		t.Fatalf("catalog toggle = %v, %v; want removal", added, err)
	}
	if m.playlistTrackStarred(tracks[1]) {
		t.Fatal("playback star did not follow catalog removal")
	}

	m.plCursor = 2
	if m.selectedPlaylistStarAction() != starUnavailable {
		t.Fatal("ordinary mixed-queue track was treated as a radio station")
	}
	m.handleKey(tea.KeyPressMsg{Text: "f"})
	if m.radioFavorites.Count() != 0 {
		t.Fatal("ordinary track changed radio favorites")
	}
}

type radioBookmarkTestProvider struct {
	commandsTestProvider
	savedPlaylist, savedPath string
	err                      error
}

func (p *radioBookmarkTestProvider) SetBookmark(string, int) error { return p.err }
func (p *radioBookmarkTestProvider) SetBookmarkByPath(name, path string) error {
	p.savedPlaylist, p.savedPath = name, path
	return p.err
}

func TestRadioTrackInLocalPlaylistStillBookmarks(t *testing.T) {
	withFrameWidth(t, 140)
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "failure"}[fail], func(t *testing.T) {
			m, _, tracks := radioFavoriteTestModel(t)
			m.replacePlayerPlaylist(tracks)
			m.loadedPlaylist = "Saved radios"
			local := &radioBookmarkTestProvider{}
			if fail {
				local.err = errors.New("read-only playlist")
			}
			m.localProvider = local
			if help := m.commandHelp(commandModeMain); !strings.Contains(help, "Bookmark track") || strings.Contains(help, "Favorite station") {
				t.Fatalf("wrong local-playlist action: %q", help)
			}
			m.handleKey(tea.KeyPressMsg{Text: "f"})
			track, _ := m.playlist.Track(0)
			if local.savedPlaylist != "Saved radios" || local.savedPath != track.Path || track.Bookmark == fail {
				t.Fatal("local bookmark behavior changed")
			}
			if m.radioFavorites.Count() != 0 {
				t.Fatal("bookmark wrote radio favorites")
			}
			if !fail {
				m.handleKey(tea.KeyPressMsg{Text: "f"})
				track, _ = m.playlist.Track(0)
				if track.Bookmark {
					t.Fatal("second f did not remove bookmark")
				}
			}
		})
	}
}

func TestRadioFavoriteWriteFailure(t *testing.T) {
	m, _, tracks := radioFavoriteTestModel(t)
	m.replacePlayerPlaylist(tracks)
	before := m.markerColumns()
	cache := *m.radioMarkers
	// Prevent the atomic writer from replacing the target with a regular file.
	if err := os.Mkdir(filepath.Join(os.Getenv("DDSONIC_CONFIG_DIR"), "radio_favorites.toml"), 0o755); err != nil {
		t.Fatal(err)
	}
	if cmd := m.handleKey(tea.KeyPressMsg{Text: "f"}); cmd != nil {
		t.Fatal("failed write requested a list refresh")
	}
	if m.radioFavorites.Count() != 0 || m.playlistTrackStarred(tracks[0]) {
		t.Fatal("failed write published favorite state")
	}
	if m.markerColumns() != before || *m.radioMarkers != cache {
		t.Fatal("failed write invalidated or changed marker state")
	}
	if m.status.kind != feedbackError || !strings.Contains(m.status.text, "Favorite save failed") {
		t.Fatalf("missing error feedback: %q", m.status.text)
	}
}

func TestRadioHeartFavoritesRemainSeparate(t *testing.T) {
	m, _, tracks := radioFavoriteTestModel(t)
	m.replacePlayerPlaylist(tracks)
	hearts := &dirSourceTestProvider{}
	m.favMgr = hearts
	m.localProvider = hearts
	m.handleKey(tea.KeyPressMsg{Text: "n"})
	if !hearts.IsFavorited(tracks[0].Path) || m.radioFavorites.Count() != 0 {
		t.Fatal("heart favorite changed radio favorites")
	}
	m.handleKey(tea.KeyPressMsg{Text: "f"})
	m.handleKey(tea.KeyPressMsg{Text: "f"})
	if !hearts.IsFavorited(tracks[0].Path) {
		t.Fatal("radio favorite changed heart favorites")
	}
}

func TestRadioFavoriteMarkerColumnsFollowPlaylist(t *testing.T) {
	m, p, radioTracks := radioFavoriteTestModel(t)
	local := playlist.Track{Path: "/music/local.mp3", Title: "Local"}
	bookmarked := local
	bookmarked.Bookmark = true
	wrapper := radioTracks[0]
	wrapper.Path = "https://cdn.example/resolved"
	offscreen := make([]playlist.Track, 100)
	for i := range offscreen {
		offscreen[i] = local
	}
	offscreen = append(offscreen, radioTracks[0])
	for _, tc := range []struct {
		name   string
		tracks []playlist.Track
		saved  bool
		want   bool
	}{
		{name: "local files only", tracks: []playlist.Track{local}},
		{name: "unfavorited station", tracks: radioTracks[1:]},
		{name: "favorite station", tracks: radioTracks[:1], want: true},
		{name: "mixed queue", tracks: []playlist.Track{local, radioTracks[0]}, want: true},
		{name: "offscreen favorite", tracks: offscreen, want: true},
		{name: "resolved wrapper", tracks: []playlist.Track{wrapper}, want: true},
		{name: "saved playlist ignores radio favorite", tracks: radioTracks[:1], saved: true},
		{name: "local bookmark", tracks: []playlist.Track{bookmarked}, saved: true, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m.replacePlayerPlaylist(tc.tracks)
			if tc.saved {
				m.loadedPlaylist = "Saved"
			}
			before := m.renderPlaylist()
			wantAfterRemoval := m.playlist.BookmarkCount() > 0
			if _, _, err := p.ToggleFavorite("c:0"); err != nil {
				t.Fatal(err)
			}
			if got := m.markerColumns().bookmark; got != tc.want {
				t.Errorf("star column = %v, want %v", got, tc.want)
			}
			if !tc.want && m.renderPlaylist() != before {
				t.Error("unrelated favorite changed playlist rendering")
			}
			if tc.name == "offscreen favorite" && strings.Contains(m.renderPlaylist(), "★") {
				t.Error("test requires the favorite to be outside the visible rows")
			}
			if _, _, err := p.ToggleFavorite("c:0"); err != nil {
				t.Fatal(err)
			}
			if got := m.markerColumns().bookmark; got != wantAfterRemoval {
				t.Errorf("star column after removal = %v", got)
			}
		})
	}
}

func TestRadioMarkerCacheTracksInputs(t *testing.T) {
	m, p, tracks := radioFavoriteTestModel(t)
	m.replacePlayerPlaylist(tracks[:1])
	assertStar := func(want bool) {
		t.Helper()
		if got := m.markerColumns().bookmark; got != want {
			t.Fatalf("star column = %v, want %v", got, want)
		}
	}
	assertStar(false)
	// Provider mutations bypass playback keys but share the revisioned store.
	if _, _, err := p.ToggleFavorite("c:0"); err != nil {
		t.Fatal(err)
	}
	assertStar(true)
	m.playlist.SetTrack(0, tracks[1])
	assertStar(false)
	m.playlist.SetTrack(0, tracks[0])
	assertStar(true)
	m.loadedPlaylist = "Saved"
	assertStar(false)
	m.playlist.ToggleBookmark(0)
	assertStar(true)
	m.playlist.ToggleBookmark(0)
	assertStar(false)
	m.loadedPlaylist = ""
	assertStar(true)
	station, _ := radio.StationFromTrack(tracks[0])
	if added, err := m.radioFavorites.Toggle(station); err != nil || added {
		t.Fatalf("toggle = %v, %v", added, err)
	}
	assertStar(false)

	// Equal revisions from different playlist objects cannot reuse a result.
	a, b := playlist.New(), playlist.New()
	a.Replace(tracks[:1])
	b.Replace(tracks[1:])
	if a.Revision() != b.Revision() {
		t.Fatal("test needs equal revisions")
	}
	if added, err := m.radioFavorites.Toggle(station); err != nil || !added {
		t.Fatalf("toggle = %v, %v", added, err)
	}
	m.playlist = a
	assertStar(true)
	m.playlist = b
	assertStar(false)

	// Replacing the store also invalidates derived state.
	m.playlist = a
	assertStar(true)
	t.Setenv("DDSONIC_CONFIG_DIR", t.TempDir())
	m.SetRadioFavorites(radio.LoadFavorites())
	assertStar(false)
}

func TestRadioMarkerCacheDoesNotCopyTracksOnRepaint(t *testing.T) {
	m, p, tracks := radioFavoriteTestModel(t)
	if _, _, err := p.ToggleFavorite("c:0"); err != nil {
		t.Fatal(err)
	}
	providerTracks := make([]playlist.Track, 10000)
	for i := range providerTracks {
		providerTracks[i] = playlist.Track{
			Path: "https://nav.example/track", Stream: true,
			ProviderMeta: map[string]string{"navidrome.id": "track"},
		}
	}
	m.replacePlayerPlaylist(providerTracks)
	if m.markerColumns().bookmark {
		t.Fatal("unrelated radio favorite reserved a column")
	}
	if allocs := testing.AllocsPerRun(20, func() { m.markerColumns() }); allocs != 0 {
		t.Fatalf("unchanged marker state allocated %v times", allocs)
	}
	m.playlist.Add(tracks[0])
	if !m.markerColumns().bookmark {
		t.Fatal("appending an offscreen favorite did not invalidate the cache")
	}
}

// Compare warm repaints with a real revision change on every iteration. Keep
// SetIndex near the start of the order so its own lookup does not dominate the
// cost of recounting the playlist. Fixture construction and disk I/O are untimed.
func BenchmarkRadioMarkerColumns(b *testing.B) {
	b.Setenv("DDSONIC_CONFIG_DIR", b.TempDir())
	favorites := radio.LoadFavorites()
	if added, err := favorites.Toggle(radio.CatalogStation{Name: "Station 0", URL: "https://radio.example/0"}); err != nil || !added {
		b.Fatalf("toggle = %v, %v", added, err)
	}
	for _, kind := range []string{"local", "provider", "radio"} {
		for _, count := range []int{10, 2000, 20000} {
			for _, advance := range []bool{false, true} {
				b.Run(fmt.Sprintf("%s/tracks=%d/advance=%v", kind, count, advance), func(b *testing.B) {
					m := keybindingTestModel()
					m.SetRadioFavorites(favorites)
					tracks := make([]playlist.Track, count)
					for i := range tracks {
						switch kind {
						case "local":
							tracks[i] = playlist.Track{Path: fmt.Sprintf("/music/%d.mp3", i)}
						case "provider":
							tracks[i] = playlist.Track{
								Path: fmt.Sprintf("https://nav.example/%d", i), Stream: true,
								ProviderMeta: map[string]string{"navidrome.id": fmt.Sprint(i)},
							}
						case "radio":
							path := fmt.Sprintf("https://radio.example/%d", i)
							tracks[i] = playlist.Track{
								Path: path, Stream: true, Realtime: true,
								ProviderMeta: map[string]string{"radio.name": fmt.Sprintf("Station %d", i), "radio.url": path},
							}
						}
					}
					m.replacePlayerPlaylist(tracks)
					m.markerColumns()
					nextIndex := 1
					b.ReportAllocs()
					for b.Loop() {
						if advance {
							m.playlist.SetIndex(nextIndex)
							nextIndex = 1 - nextIndex
						}
						m.markerColumns()
					}
				})
			}
		}
	}
}

func TestRadioInitializationUsesCurrentState(t *testing.T) {
	m, p, _ := radioFavoriteTestModel(t)
	var notification tea.Msg
	for _, cmd := range m.Init()().(tea.BatchMsg) {
		if msg := cmd(); msg != nil {
			if _, ok := msg.(radioListsRefreshMsg); ok {
				notification = msg
			}
		}
	}
	if notification == nil {
		t.Fatal("initialization did not request current Radio state")
	}
	p.AppendCatalog([]radio.CatalogStation{{Name: "New FM", URL: "https://radio.example/new"}})
	updated, _ := m.Update(notification)
	m = updated.(Model)
	if m.providerLists[len(m.providerLists)-1].ID != "c:2" {
		t.Fatal("initialization used stale rows")
	}
}

// A local favorite mutation from playback must not turn an idle, unfinished
// catalog into a network request.
func TestRadioFavoriteDoesNotStartCatalogLoading(t *testing.T) {
	for _, pane := range []string{"playback"} {
		for _, remove := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/remove=%v", pane, remove), func(t *testing.T) {
				m, p, tracks := radioFavoriteTestModel(t)
				m.replacePlayerPlaylist(tracks)
				if remove {
					if _, _, err := p.ToggleFavorite("c:0"); err != nil {
						t.Fatal(err)
					}
				}
				if err := m.refreshProviderListsNow(); err != nil {
					t.Fatal(err)
				}
				providerGen := m.requests.provider

				updated, cmd := m.Update(tea.KeyPressMsg{Text: "f"})
				m = updated.(Model)
				if cmd != nil {
					t.Fatal("local favorite scheduled provider work")
				}
				if m.requests.provider == providerGen {
					t.Fatal("favorite did not invalidate pending provider refreshes")
				}
				if m.radioFavorites.Contains(tracks[0].Path) == remove {
					t.Fatal("favorite did not change")
				}
				hasFavorite := false
				for _, row := range m.providerLists {
					hasFavorite = hasFavorite || row.ID == "f:"+tracks[0].Path
				}
				if hasFavorite == remove {
					t.Fatal("favorite rows were not refreshed synchronously")
				}
			})
		}
	}
}

func TestHeartFavoriteHelpRequiresPlaylistFocus(t *testing.T) {
	for _, tc := range []struct {
		name    string
		focus   focusArea
		enabled bool
	}{
		{"playlist", focusPlaylist, true},
		{"volume", focusVolume, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, _, tracks := radioFavoriteTestModel(t)
			m.replacePlayerPlaylist(tracks)
			hearts := &dirSourceTestProvider{}
			m.favMgr, m.localProvider = hearts, hearts
			m.focus = tc.focus
			m.layout.tier = layoutMinimal
			found := false
			for _, entry := range m.buildKeymapEntries() {
				found = found || entry.action == "Favorite track"
			}
			if found != tc.enabled {
				t.Fatalf("heart favorite keymap visibility = %v, want %v", found, tc.enabled)
			}
			m.handleKey(tea.KeyPressMsg{Text: "n"})
			if hearts.IsFavorited(tracks[0].Path) != tc.enabled {
				t.Fatal("heart favorite handler disagrees with help")
			}
		})
	}
}

func TestRadioStarBadgeMatchesRows(t *testing.T) {
	m, p, tracks := radioFavoriteTestModel(t)
	if _, _, err := p.ToggleFavorite("c:0"); err != nil {
		t.Fatal(err)
	}
	local := playlist.Track{Path: "/music/local.mp3", Title: "Local"}
	bookmarked := local
	bookmarked.Bookmark = true
	unfavoritedBookmark := tracks[1]
	unfavoritedBookmark.Bookmark = true
	favoritedBookmark := tracks[0]
	favoritedBookmark.Bookmark = true
	wrapper := tracks[0]
	wrapper.Path = "https://cdn.example/resolved"
	offscreen := append(make([]playlist.Track, 100), tracks[0])
	for _, tc := range []struct {
		name   string
		tracks []playlist.Track
		saved  bool
		want   int
	}{
		{name: "unrelated favorites", tracks: []playlist.Track{local}},
		{name: "radio favorite", tracks: tracks, want: 1},
		{name: "local bookmark", tracks: []playlist.Track{bookmarked}, want: 1},
		{name: "mixed meanings", tracks: []playlist.Track{bookmarked, tracks[0]}, want: 2},
		{name: "wrapper endpoints count as rows", tracks: []playlist.Track{tracks[0], wrapper}, want: 2},
		{name: "radio favorite overrides bookmark", tracks: []playlist.Track{unfavoritedBookmark}},
		{name: "no double count", tracks: []playlist.Track{favoritedBookmark}, want: 1},
		{name: "saved playlist uses bookmarks", tracks: []playlist.Track{unfavoritedBookmark, tracks[0]}, saved: true, want: 1},
		{name: "offscreen stars count", tracks: offscreen, want: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m.replacePlayerPlaylist(tc.tracks)
			if tc.saved {
				m.loadedPlaylist = "Saved"
			}
			header := ansi.Strip(m.renderPlaybackHeader())
			if tc.want == 0 {
				if strings.Contains(header, "[★ ") {
					t.Fatalf("unexpected star badge: %s", header)
				}
			} else if !strings.Contains(header, fmt.Sprintf("[★ %d]", tc.want)) {
				t.Fatalf("header = %s; want %d starred rows", header, tc.want)
			}
			if m.markerColumns().bookmark != (tc.want > 0) {
				t.Fatal("star badge and column disagree")
			}
		})
	}
}

func TestRadioStarBadgeCountInvalidation(t *testing.T) {
	m, p, tracks := radioFavoriteTestModel(t)
	m.replacePlayerPlaylist(tracks)
	for _, step := range []struct {
		id   string
		want int
	}{
		{"c:0", 1},
		{"c:1", 2},
		{"c:0", 1},
	} {
		if _, _, err := p.ToggleFavorite(step.id); err != nil {
			t.Fatal(err)
		}
		if header := ansi.Strip(m.renderPlaybackHeader()); !strings.Contains(header, fmt.Sprintf("[★ %d]", step.want)) {
			t.Fatalf("stale count after toggling %s: %s", step.id, header)
		}
	}
	m.playlist.Remove(1)
	if strings.Contains(ansi.Strip(m.renderPlaybackHeader()), "[★ ") || m.markerColumns().bookmark {
		t.Fatal("removed row still contributes a star")
	}
}

func TestRadioFavoriteKeyFollowsDisplayedState(t *testing.T) {
	for _, pane := range []string{"playback"} {
		for _, remove := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/remove=%v", pane, remove), func(t *testing.T) {
				m, p, tracks := radioFavoriteTestModel(t)
				m.replacePlayerPlaylist(tracks)
				if remove {
					if _, _, err := p.ToggleFavorite("c:0"); err != nil {
						t.Fatal(err)
					}
				}
				if err := m.refreshProviderListsNow(); err != nil {
					t.Fatal(err)
				}
				station, _ := radio.StationFromTrack(tracks[0])
				remote := radio.LoadFavorites()
				if _, err := remote.Toggle(station); err != nil {
					t.Fatal(err)
				}
				if m.playlistTrackStarred(tracks[0]) != remove {
					t.Fatal("test requires the displayed state to remain stale")
				}
				m.markerColumns() // Warm the cache before the local toggle.
				updated, cmd := m.Update(tea.KeyPressMsg{Text: "f"})
				m = updated.(Model)
				if cmd != nil || m.playlistTrackStarred(tracks[0]) == remove || radio.LoadFavorites().Contains(station.URL) == remove {
					t.Fatal("f did not apply the displayed add/remove intent")
				}
				if m.markerColumns().bookmark == remove {
					t.Fatal("local toggle did not invalidate the star cache")
				}
				wantStatus := "Favorited"
				if remove {
					wantStatus = "Removed"
				}
				if !strings.Contains(m.status.text, wantStatus) {
					t.Fatalf("feedback disagrees with visible intent: %s", m.status.text)
				}
			})
		}
	}
}
