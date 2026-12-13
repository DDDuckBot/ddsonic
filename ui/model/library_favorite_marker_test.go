package model

// ddsonic (#330): a library row shows the favorite state the UI already
// holds, a ★ in the row's two trailing cells, so marking a row neither adds
// a column nor moves any text. The state is the in-memory stores f toggles:
// Local favorites, Radio station favorites and cliamp radio channel
// favorites. Spotify's rows carry no favorite state and stay unmarked.

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/external/radio"
	"github.com/bjarneo/cliamp/favorites"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/ui"
)

// libMarker is what a favorite row ends with.
const libMarker = " ★"

// favRow is the plain text of the one library row on screen that holds
// text, inside the frame's border and padding, with its trailing blanks.
func favRow(t *testing.T, m Model, text string) string {
	t.Helper()
	var found []string
	for line := range strings.SplitSeq(viewText(m), "\n") {
		// Not the status line that names it ("Favorited album: …").
		if strings.Contains(line, text) && !strings.Contains(line, ": "+text) {
			found = append(found, line)
		}
	}
	if len(found) != 1 {
		t.Fatalf("%d rows hold %q:\n%s", len(found), text, viewText(m))
	}
	return found[0]
}

// wantMarked checks that marked is unmarked with the marker in its two
// trailing panel cells: same width, same text before them.
func wantMarked(t *testing.T, what, unmarked, marked string) {
	t.Helper()
	if lipgloss.Width(marked) != lipgloss.Width(unmarked) {
		t.Fatalf("%s: the marked row is %d cells, unmarked %d:\n%q\n%q", what, lipgloss.Width(marked), lipgloss.Width(unmarked), unmarked, marked)
	}
	before, after, ok := strings.Cut(strings.TrimRight(marked, " │"), libMarker)
	if !ok || after != "" {
		t.Fatalf("%s: the row does not end in %q:\n%q", what, libMarker, marked)
	}
	if !strings.HasPrefix(unmarked, before) {
		t.Errorf("%s: marking moved the row's text:\n%q\n%q", what, unmarked, marked)
	}
	if strings.TrimRight(before, " ") != strings.TrimRight(strings.TrimRight(unmarked, " │"), " ") {
		t.Errorf("%s: marking changed the row's text:\n%q\n%q", what, unmarked, marked)
	}
}

func TestLocalFavoriteRowsShowTheMarker(t *testing.T) {
	for _, width := range []int{80, 120} {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			m, _, _ := newLocalFavModel(t)
			m = sized(m, width, 30)
			m = openRow(t, m, "Local")
			m = openRow(t, m, "Albums")
			libSelect(t, &m, "The Planets")
			unmarked := favRow(t, m, "The Planets")
			if strings.Contains(unmarked, "★") {
				t.Fatalf("an album that is no favorite is marked: %q", unmarked)
			}

			m = libPress(t, m, "f")
			wantMarked(t, "favorited album", unmarked, favRow(t, m, "The Planets"))

			// Its tracks: only the favorited one is marked, at the same cell.
			m = pressAll(t, m, "enter")
			mars, venus := favRow(t, m, "01 Mars"), favRow(t, m, "02 Venus")
			m = libPress(t, m, "f")
			wantMarked(t, "favorited track", mars, favRow(t, m, "01 Mars"))
			if got := favRow(t, m, "02 Venus"); got != venus {
				t.Errorf("the other track changed:\n%q\n%q", venus, got)
			}

			// Unfavoriting takes the marker away and restores the row.
			m = libPress(t, m, "f")
			if got := favRow(t, m, "01 Mars"); got != mars {
				t.Errorf("unfavorited track:\n%q, want\n%q", got, mars)
			}
		})
	}
}

func TestRadioFavoriteRowsShowTheMarker(t *testing.T) {
	for _, width := range []int{80, 120} {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			m, _ := newFavModel(t)
			m = sized(m, width, 40)
			m = libEnter(t, m, "Chile")
			libSelect(t, &m, "Radio Uno [Chile · MP3 128k]")
			uno, dos := favRow(t, m, "Radio Uno"), favRow(t, m, "Radio Dos")
			if strings.Contains(uno+dos, "★") {
				t.Fatalf("stations that are no favorites are marked:\n%q\n%q", uno, dos)
			}

			m = libPress(t, m, "f")
			wantMarked(t, "favorited station", uno, favRow(t, m, "Radio Uno"))
			if got := favRow(t, m, "Radio Dos"); got != dos {
				t.Errorf("the other station changed:\n%q\n%q", dos, got)
			}
			m = libPress(t, m, "f")
			if got := favRow(t, m, "Radio Uno"); got != uno {
				t.Errorf("unfavorited station:\n%q, want\n%q", got, uno)
			}

			// A cliamp radio channel, in its own store.
			m = libPress(t, m, "esc")
			m = libEnter(t, libEnter(t, libEnter(t, m, "Radio"), "Browse Stations"), library.ChannelsTitle)
			libSelect(t, &m, "Amiga")
			amiga := favRow(t, m, "Amiga")
			m = libPress(t, m, "f")
			wantMarked(t, "favorited channel", amiga, favRow(t, m, "Amiga"))
		})
	}
}

// spotifyLevel is a synthetic Spotify list that counts its loads, the only
// way the library asks a provider for rows.
type spotifyLevel struct {
	loads   *int
	entries []library.Entry
}

func (spotifyLevel) Title() string { return "Liked Songs" }
func (l spotifyLevel) Load(context.Context) ([]library.Entry, error) {
	*l.loads++
	return l.entries, nil
}

// Spotify's rows carry no favorite state the UI holds, so they stay
// unmarked, and drawing and selecting them asks Spotify for nothing and
// writes no favorite.
func TestSpotifyRowsStayUnmarked(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("DDSONIC_CONFIG_DIR", dir)
	stations, chans := radio.LoadFavorites(), radio.LoadChannelFavorites()
	local := favorites.LoadLocalAt(filepath.Join(dir, favorites.LocalFile))

	song := playlist.Track{Path: "spotify:track:0000000000000000000001", Title: "Synthetic Song", Artist: "Synthetic Artist", DurationSecs: 200}
	album := library.Entry{Title: "Synthetic Album", Detail: "Synthetic Artist", Source: catalog.Spotify, Open: library.Menu("Synthetic Album")}
	loads := 0
	m := Model{player: &playbackFakeEngine{}, playlist: playlist.New(), plVisible: 10}
	m.SetRadioFavorites(stations)
	m.SetChannelFavorites(chans)
	m.SetLocalFavorites(local)
	m.SetLibrary(library.Menu("Music", library.Entry{Title: "Spotify", Source: catalog.Spotify,
		Open: spotifyLevel{&loads, []library.Entry{{Title: song.DisplayName(), Track: &song, Source: catalog.Spotify}, album}}}))
	m = sized(m, 80, 24)
	m = libEnter(t, m, "Spotify")
	for range 3 {
		for _, text := range []string{"Synthetic Song", "Synthetic Album"} {
			if row := favRow(t, m, text); strings.Contains(row, "★") {
				t.Errorf("a Spotify row is marked: %q", row)
			}
		}
		m = libPress(t, m, "j")
	}
	if loads != 1 {
		t.Errorf("the Spotify list loaded %d times, want once", loads)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Errorf("drawing and selecting wrote %v (%v)", entries, err)
	}
}

// A marked row keeps within the panel whatever it holds: a title cut to its
// field, wide characters, a detail and the browsable row's "›". Each marked
// row is its unmarked row, padded, then the marker in the last two cells.
func TestFavoriteMarkerFitsThePanel(t *testing.T) {
	long := playlist.Track{Path: "/music/long.flac", Title: strings.Repeat("Interminable Overture ", 6), Artist: "東京 Ensemble", DurationSecs: 3725}
	short := playlist.Track{Path: "/music/short.flac", Title: "Coda", DurationSecs: 61}
	entries := []library.Entry{
		{ID: "a", Title: strings.Repeat("Very Long Album Title ", 5), Detail: "東京 Ensemble", Open: library.Menu("x")},
		{ID: "b", Title: "Brief", Detail: "Someone", Open: library.Menu("y")},
		{ID: "1", Title: long.Title, Track: &long},
		{ID: "2", Title: short.Title, Track: &short},
	}
	for _, panel := range []int{30, 74, 114} {
		t.Run(strconv.Itoa(panel), func(t *testing.T) {
			defer ui.WithPanelWidth(panel)()
			var f libFrame
			f.setEntries(entries)
			render := func(favorite func(library.Entry) bool) []string {
				lines := strings.Split(stripAnsi(renderLibraryRows(&f, len(entries), true, favorite)), "\n")
				return lines[:len(entries)]
			}
			plain := render(nil)
			marked := render(func(library.Entry) bool { return true })
			column := -1
			for i := range entries {
				if w := lipgloss.Width(marked[i]); w > panel {
					t.Errorf("row %d is %d cells in a %d-cell panel: %q", i, w, panel, marked[i])
				}
				before, ok := strings.CutSuffix(marked[i], libMarker)
				if !ok || strings.TrimRight(before, " ") != strings.TrimRight(plain[i], " ") {
					t.Errorf("row %d marked %q, unmarked %q", i, marked[i], plain[i])
				}
				// Rows of one kind end at one cell, so their markers align.
				if i == 0 || i == 2 {
					column = lipgloss.Width(marked[i])
				} else if w := lipgloss.Width(marked[i]); w != column {
					t.Errorf("row %d's marker ends at cell %d, its kind's at %d", i, w, column)
				}
			}
		})
	}
}
