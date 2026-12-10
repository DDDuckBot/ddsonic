package model

// ddsonic (Homeward §16, #301): Settings → Sorting → Albums, the root
// album_sort: the order every source's Albums list opens in, Album A–Z
// unless changed. S still changes an open list's order for as long as it
// is open and saves nothing (library_sort.go).

import (
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/library"
)

// libAlbumSortSetting is Albums' default order.
type libAlbumSortSetting struct {
	// sort is album_sort as loaded, then as last saved; SortNatural, the
	// zero value, while none is set up, where Albums open Album A–Z.
	sort library.Sort
	// save persists a new order; nil persists nothing.
	save func(library.Sort) error
}

// SetAlbumSortSetting sets up Settings → Sorting → Albums: s is album_sort
// as loaded, save what persists a change made in Settings. Albums lists
// opened from now on open in s.
func (m *Model) SetAlbumSortSetting(s library.Sort, save func(library.Sort) error) {
	m.lib.albumSort = libAlbumSortSetting{sort: s, save: save}
}

// albumSortChoicePrefix starts the setting of a row of the Albums list;
// the order's number follows.
const albumSortChoicePrefix = library.SettingAlbumSort + "="

// libAlbumSortLabel is Albums' value: its default order's name, Album
// A–Z while none is set up.
func (m Model) libAlbumSortLabel() string {
	if name := library.AlbumSortName(m.lib.albumSort.sort); name != "" {
		return name
	}
	return library.AlbumSortName(library.SortAZ)
}

// albumSortChoice is the order an Albums list row's setting chooses, and
// whether setting is such a row.
func albumSortChoice(setting string) (library.Sort, bool) {
	n, ok := strings.CutPrefix(setting, albumSortChoicePrefix)
	if !ok {
		return 0, false
	}
	i, err := strconv.Atoi(n)
	if err != nil || !slices.Contains(library.AlbumSorts(), library.Sort(i)) {
		return 0, false
	}
	return library.Sort(i), true
}

// libAlbumSortChoiceValue marks the row of the order in effect.
func (m Model) libAlbumSortChoiceValue(s library.Sort) string {
	if library.AlbumSortName(s) == m.libAlbumSortLabel() {
		return "Selected"
	}
	return ""
}

// libAlbumSortLevel is the Albums list: every order an Albums list offers,
// in S's cycle.
func (m Model) libAlbumSortLevel() library.Level {
	var entries []library.Entry
	for _, s := range library.AlbumSorts() {
		setting := albumSortChoicePrefix + strconv.Itoa(int(s))
		entries = append(entries, library.Entry{ID: "setting:" + setting, Title: library.AlbumSortName(s),
			Intent: library.IntentSetting, Setting: setting})
	}
	return library.Menu("Albums", entries...)
}

// libChooseAlbumSort saves s as Albums' default order, then goes back to
// Sorting, which shows it. An open Albums list keeps its order; the next
// one opens in s. A failed save keeps the order in effect, and the list,
// and says why.
func (m *Model) libChooseAlbumSort(s library.Sort) tea.Cmd {
	a := &m.lib.albumSort
	if a.save != nil {
		if err := a.save(s); err != nil {
			m.status.Errorf(statusTTLDefault, "Albums not changed: %s", err)
			return nil
		}
	}
	a.sort = s
	m.libShowSettingValues()
	m.status.Showf(statusTTLMedium, "Albums: %s", m.libAlbumSortLabel())
	return m.libraryPop()
}
