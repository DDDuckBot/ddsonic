package model

// ddsonic: search's source tabs. The search level loads every source's rows
// at once, each row naming its source's tab (library.SearchLevel), and the
// frame shows one tab's rows at a time. The tabs are the sources set up, in
// a fixed order, so they stay put while the user types; a single source
// shows none. While the results have focus, 1–9 choose a tab, and each tab
// keeps its cursor across switches and refreshes.

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/ui"
)

// libSearchTabs is a search frame's rows of every tab, of which the frame's
// entries are the shown tab's.
type libSearchTabs struct {
	rows    map[string][]library.Entry
	matched map[string]bool // the tab has a result, not only "no matches"
	// marks are each tab's cursor when another tab was shown, or when the
	// rows reloaded.
	marks map[string]libTabMark
	// newQuery is set while the rows are an older query's: their cursors
	// are not the new query's, which starts every tab at the top.
	newQuery bool
}

// libTabMark is where a tab's cursor was: on the row with id, else on the
// first row of its section (the same kind), else at index.
type libTabMark struct {
	id, section   string
	index, scroll int
}

// libSearchSources is frame f's tabs, or nil when f is not search or has a
// single source, which needs no tabs.
func libSearchSources(f *libFrame) []string {
	sl, ok := f.level.(library.SearchLevel)
	if !ok {
		return nil
	}
	if sources := sl.Sources(); len(sources) > 1 {
		return sources
	}
	return nil
}

// libSearchShown is the tab f shows: the chosen one, or until one is chosen,
// the first.
func (m *Model) libSearchShown(f *libFrame) string {
	sources := libSearchSources(f)
	if len(sources) == 0 {
		return ""
	}
	if slices.Contains(sources, m.lib.searchTab) {
		return m.lib.searchTab
	}
	return sources[0]
}

// libSearchLoaded takes a search load's rows into f's tabs and shows the
// shown tab's, its cursor where it was: on the same row after a refresh
// (keepID), or for a new query's first rows, at the top. It reports false,
// doing nothing, when f has no tabs.
func (m *Model) libSearchLoaded(f *libFrame, entries []library.Entry) bool {
	sources := libSearchSources(f)
	if sources == nil {
		return false
	}
	if f.tabs == nil {
		f.tabs = &libSearchTabs{marks: map[string]libTabMark{}}
	}
	t := f.tabs
	if t.newQuery {
		// Marks taken since, by a tab switch, are on the old rows too.
		clear(t.marks)
		t.newQuery = false
	} else {
		mark := f.mark()
		if f.keepID != "" {
			mark.id = f.keepID
		}
		t.marks[m.libSearchShown(f)] = mark
	}
	t.rows, t.matched = map[string][]library.Entry{}, map[string]bool{}
	for _, e := range entries {
		t.rows[e.Source] = append(t.rows[e.Source], e)
	}
	for source, rows := range t.rows {
		t.matched[source] = library.SearchMatched(rows)
	}
	m.libSearchChoose(f, sources)
	f.keepID = ""
	m.libSearchShow(f, m.libSearchShown(f))
	return true
}

// libSearchChoose chooses the tab to show when the query asks for one, or
// none is chosen yet. A source: query names the tabs it wants, and one of
// them shows. Otherwise the first tab with matches is chosen, once: after
// that, the tab changes only when the user changes it, never as matches
// come and go while they type.
func (m *Model) libSearchChoose(f *libFrame, sources []string) {
	sl, _ := f.level.(library.SearchLevel)
	if named := catalog.ParseQuery(sl.Query()).Providers; len(named) > 0 && !slices.Contains(named, m.lib.searchTab) {
		for _, s := range sources {
			if slices.Contains(named, s) {
				m.lib.searchTab = s
				return
			}
		}
	}
	if slices.Contains(sources, m.lib.searchTab) {
		return
	}
	for _, s := range sources {
		if f.tabs.matched[s] {
			m.lib.searchTab = s
			return
		}
	}
}

// libSearchShow shows tab source's rows in f, its cursor where it was.
func (m *Model) libSearchShow(f *libFrame, source string) {
	f.setEntries(f.tabs.rows[source])
	mark := f.tabs.marks[source]
	f.cursor, f.scroll = min(mark.index, max(len(f.entries)-1, 0)), mark.scroll
	for _, match := range []func(library.Entry) bool{
		func(e library.Entry) bool { return mark.id != "" && e.ID == mark.id },
		func(e library.Entry) bool { return mark.section != "" && e.Section == mark.section },
	} {
		if i := slices.IndexFunc(f.entries, match); i >= 0 {
			f.cursor = i
			break
		}
	}
}

// mark is where f's cursor is.
func (f *libFrame) mark() libTabMark {
	mark := libTabMark{index: f.cursor, scroll: f.scroll}
	if f.cursor >= 0 && f.cursor < len(f.entries) {
		mark.id, mark.section = f.entries[f.cursor].ID, f.entries[f.cursor].Section
	}
	return mark
}

// libSearchSwitch shows the top frame's tab n (from 1), for its digit key.
// It reports false when there is no such tab.
func (m *Model) libSearchSwitch(n int) bool {
	f := m.libTop()
	sources := libSearchSources(f)
	if n < 1 || n > len(sources) || f.tabs == nil {
		return false
	}
	if shown := m.libSearchShown(f); sources[n-1] != shown {
		f.tabs.marks[shown] = f.mark()
		m.lib.searchTab = sources[n-1]
		m.libSearchShow(f, sources[n-1])
	}
	return true
}

// libSearchNewQuery forgets the tabs' cursors, now and when the new query's
// rows load: its results start at the top of each tab. With no query, the
// rows go too.
func (f *libFrame) libSearchNewQuery(query string) {
	if f.tabs == nil {
		return
	}
	clear(f.tabs.marks)
	f.tabs.newQuery = true
	if query == "" {
		f.tabs = nil
	}
}

// libSearchTabKey reads key as a tab's digit, 1–9.
func libSearchTabKey(key string) (int, bool) {
	if len(key) != 1 || key[0] < '1' || key[0] > '9' {
		return 0, false
	}
	n, err := strconv.Atoi(key)
	return n, err == nil
}

// libSearchTabsKey is the key table's row for the top frame's tabs, if it
// has any: "1-3 Source".
func (m *Model) libSearchTabsKey() []libKeyHelp {
	n := min(len(libSearchSources(m.libTop())), 9)
	if n == 0 {
		return nil
	}
	keys := make([]string, n)
	for i := range keys {
		keys[i] = strconv.Itoa(i + 1)
	}
	return []libKeyHelp{{keys, fmt.Sprintf("1-%d", n), "Source"}}
}

// libSearchTabLine is the tab strip under the search input, or "" without
// tabs: "  [Local]  Spotify  Radio", the shown tab bracketed and a tab with
// no matches dim. On a panel too narrow for every tab it is the shown tab
// alone, with its place: "  ◂ Spotify 2/3 ▸".
func (m *Model) libSearchTabLine() string {
	f := m.libTop()
	sources := libSearchSources(f)
	if sources == nil {
		return ""
	}
	shown := m.libSearchShown(f)
	parts := make([]string, len(sources))
	plain := make([]string, len(sources))
	for i, s := range sources {
		label := library.SourceLabel(s)
		style := dimStyle
		switch {
		case s == shown:
			label, style = "["+label+"]", playlistSelectedStyle
		case f.tabs != nil && f.tabs.matched[s]:
			style = playlistItemStyle
		}
		parts[i], plain[i] = style.Render(label), label
	}
	if lipgloss.Width("  "+strings.Join(plain, "  ")) <= ui.PanelWidth {
		return "  " + strings.Join(parts, "  ")
	}
	at := slices.Index(sources, shown)
	compact := fmt.Sprintf("◂ %s %d/%d ▸", library.SourceLabel(shown), at+1, len(sources))
	return playlistSelectedStyle.Render(truncate("  "+compact, ui.PanelWidth))
}
