package model

// ddsonic: search's source and type selectors (#325). The search level
// loads every source's rows at once, each row naming its source's tab
// (library.SearchLevel), and the frame shows one tab's rows at a time,
// narrowed to one result type or All. The sources are the ones set up, in
// a fixed order, so they stay put while the user types; the types are what
// the shown source can really return (library.SearchTyper).
//
// Shift+Up and Shift+Down step to the previous and next source, Shift+Left
// and Shift+Right to the previous and next type, wrapping at both ends, from
// the query or the results. Every source and every type the source can
// return is reachable, matched or not: the options are capabilities, not
// matches, so they never change while the user types (#325, owner
// 2026-12-08). The query, its text cursor and the focus stay. A new
// source starts at All. Each source keeps its cursor across switches and
// refreshes. A single source has no source selector, and a source with a
// single type no type selector. The selectors only show rows already
// loaded: they never load anything.
//
// Search is three rows: the source selector, the query, then the type
// selector (libSearchSelectorRows).

import (
	"slices"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/ui"
)

// libSearchTabs is a search frame's rows of every tab, of which the frame's
// entries are the shown tab's, narrowed to the shown type.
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

// libSearchSources is frame f's sources, or nil when f is not search or
// has nothing to choose: a single source with a single type.
func libSearchSources(f *libFrame) []string {
	sl, ok := f.level.(library.SearchLevel)
	if !ok {
		return nil
	}
	sources := sl.Sources()
	if len(sources) > 1 || len(sources) == 1 && libSearchTypes(f, sources[0]) != nil {
		return sources
	}
	return nil
}

// libSearchTypes is the types f's source can be narrowed to, or nil when
// it has fewer than two: one type is no choice.
func libSearchTypes(f *libFrame, source string) []string {
	st, ok := f.level.(library.SearchTyper)
	if !ok {
		return nil
	}
	if types := st.SearchTypes(source); len(types) > 1 {
		return types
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

// libSearchShownType is the type f's tab source is narrowed to, "" for All.
func (m *Model) libSearchShownType(f *libFrame, source string) string {
	if slices.Contains(libSearchTypes(f, source), m.lib.searchType) {
		return m.lib.searchType
	}
	return ""
}

// libSearchSetSource chooses source; another source starts at All.
func (m *Model) libSearchSetSource(source string) {
	if source != m.lib.searchTab {
		m.lib.searchType = ""
	}
	m.lib.searchTab = source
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

// libSearchChoose chooses the tab to show when none is chosen yet: the
// first tab with matches, once. After that, the tab changes only when the
// user changes it, never as matches come and go while they type.
func (m *Model) libSearchChoose(f *libFrame, sources []string) {
	if slices.Contains(sources, m.lib.searchTab) {
		return
	}
	for _, s := range sources {
		if f.tabs.matched[s] {
			// The first tab chosen keeps a type chosen before the rows came,
			// when it has that type (#325).
			if !slices.Contains(libSearchTypes(f, s), m.lib.searchType) {
				m.lib.searchType = ""
			}
			m.lib.searchTab = s
			return
		}
	}
}

// libSearchShow shows tab source's rows in f, its cursor where it was.
func (m *Model) libSearchShow(f *libFrame, source string) {
	m.libSearchShowAt(f, source, f.tabs.marks[source])
}

// libSearchShowAt shows tab source's rows of the shown type in f, its
// cursor at mark.
func (m *Model) libSearchShowAt(f *libFrame, source string, mark libTabMark) {
	f.setEntries(m.libSearchRows(f, source))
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

// libSearchRows is tab source's rows narrowed to its shown type: that
// type's results, or a row saying there are none, then the rows that
// search beyond the catalog, which search every type.
func (m *Model) libSearchRows(f *libFrame, source string) []library.Entry {
	rows := f.tabs.rows[source]
	typ := m.libSearchShownType(f, source)
	if typ == "" {
		return rows
	}
	var out, beyond []library.Entry
	for _, e := range rows {
		switch {
		case e.Section == typ:
			out = append(out, e)
		case library.SearchBeyond(e):
			beyond = append(beyond, e)
		}
	}
	if len(out) == 0 {
		out = []library.Entry{{Title: "No " + strings.ToLower(typ) + " match in your library"}}
	}
	return append(out, beyond...)
}

// mark is where f's cursor is.
func (f *libFrame) mark() libTabMark {
	mark := libTabMark{index: f.cursor, scroll: f.scroll}
	if f.cursor >= 0 && f.cursor < len(f.entries) {
		mark.id, mark.section = f.entries[f.cursor].ID, f.entries[f.cursor].Section
	}
	return mark
}

// libSearchRowsKnown reports whether f's tabs hold the current query's
// rows, by which an option is judged to have something to show.
func libSearchRowsKnown(f *libFrame) bool {
	return f.tabs != nil && !f.tabs.newQuery
}

// libSearchTypeMatched reports whether source has a result of typ, for its
// option's styling: an option without one is dim, and still chosen as any
// other. All ("") always has something to show.
func libSearchTypeMatched(f *libFrame, source, typ string) bool {
	return typ == "" || !libSearchRowsKnown(f) || slices.ContainsFunc(f.tabs.rows[source], func(e library.Entry) bool { return e.Section == typ })
}

// libStepOption is the option step places on from cur among opts (-1 the
// previous, 1 the next), wrapping at both ends.
func libStepOption(opts []string, cur string, step int) string {
	n := len(opts)
	if n == 0 {
		return cur
	}
	i := max(slices.Index(opts, cur), 0)
	return opts[((i+step)%n+n)%n]
}

// libSearchStepSource shows the source step places on from the shown one,
// at All types. Before the first rows load it only chooses the source. It
// reports false when there is no source selector.
func (m *Model) libSearchStepSource(step int) bool {
	f := m.libTop()
	sources := libSearchSources(f)
	if len(sources) < 2 {
		return false
	}
	shown := m.libSearchShown(f)
	// Every source is a step away, matched or not: the next query may want
	// it, and the selector is the only way to choose it (#325).
	next := libStepOption(sources, shown, step)
	if next == shown {
		return true
	}
	if f.tabs != nil {
		f.tabs.marks[shown] = f.mark()
	}
	m.libSearchSetSource(next)
	if f.tabs != nil {
		m.libSearchShow(f, next)
	}
	return true
}

// libSearchStepType narrows the shown source to the type step places on
// from the shown one, All first. The row under the cursor stays when it is
// of the new type; otherwise the cursor goes to the top. It reports false
// when the source has no type selector.
func (m *Model) libSearchStepType(step int) bool {
	f := m.libTop()
	shown := m.libSearchShown(f)
	types := libSearchTypes(f, shown)
	if types == nil {
		return false
	}
	// A type with no match is a step away too: it says it has none
	// (libSearchRows), and the next query may have some (#325).
	cur := m.libSearchShownType(f, shown)
	next := libStepOption(slices.Concat([]string{""}, types), cur, step)
	if next == cur {
		return true
	}
	m.lib.searchType = next
	if f.tabs != nil {
		mark := f.mark()
		mark.index, mark.scroll = 0, 0
		m.libSearchShowAt(f, shown, mark)
	}
	return true
}

// libSearchSelectorKey applies key when it is a selector's: Shift+Up and
// Shift+Down the source, Shift+Left and Shift+Right the type. Where search
// has a selector it takes all four keys, even one with no selector to
// step, so none falls through to the text or to cliamp. It reports
// whether it took key.
func (m *Model) libSearchSelectorKey(key string) bool {
	if libSearchSources(m.libTop()) == nil {
		return false
	}
	switch key {
	case "shift+up":
		m.libSearchStepSource(-1)
	case "shift+down":
		m.libSearchStepSource(1)
	case "shift+left":
		m.libSearchStepType(-1)
	case "shift+right":
		m.libSearchStepType(1)
	default:
		return false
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

// libSearchTabsKey is the key table's rows for the top frame's selectors:
// each where it shows.
func (m *Model) libSearchTabsKey() []libKeyHelp {
	f := m.libTop()
	sources := libSearchSources(f)
	var rows []libKeyHelp
	if len(sources) > 1 {
		rows = append(rows, libSourceKey)
	}
	if sources != nil && libSearchTypes(f, m.libSearchShown(f)) != nil {
		rows = append(rows, libTypeKey)
	}
	return rows
}

// libSelector is a selector's options as shown: each one's label, styled.
type libSelector struct {
	plain, styled []string
	shown         string // the chosen option's label
}

func (s *libSelector) add(label string, chosen, lit bool) {
	style := dimStyle
	switch {
	case chosen:
		label, style = "["+label+"]", playlistSelectedStyle
	case lit:
		style = playlistItemStyle
	}
	if chosen {
		s.shown = strings.Trim(label, "[]")
	}
	s.plain, s.styled = append(s.plain, label), append(s.styled, style.Render(label))
}

// row is the selector on a row of its own within width: every option,
// "  [Local]  Spotify  Radio", or on a row too narrow for them, the chosen
// one alone between the step arrows, "  ◂ Spotify ▸". An empty selector
// is no row.
func (s libSelector) row(width int) (plain, styled string) {
	if len(s.plain) == 0 {
		return "", ""
	}
	plain = "  " + strings.Join(s.plain, "  ")
	if lipgloss.Width(plain) <= width {
		return plain, "  " + strings.Join(s.styled, "  ")
	}
	plain = truncate("  ◂ "+s.shown+" ▸", width)
	return plain, playlistSelectedStyle.Render(plain)
}

// libSearchSelectors are the top frame's selectors: the sources, and the
// shown source's types, each empty where it does not apply. A source or a
// type with no matches is dim, and as choosable as any other.
func (m *Model) libSearchSelectors() (sources, types libSelector) {
	f := m.libTop()
	all := libSearchSources(f)
	if all == nil {
		return
	}
	shown := m.libSearchShown(f)
	if len(all) > 1 {
		for _, src := range all {
			sources.add(library.SourceLabel(src), src == shown, f.tabs != nil && f.tabs.matched[src])
		}
	}
	if ts := libSearchTypes(f, shown); ts != nil {
		typ := m.libSearchShownType(f, shown)
		types.add("All", typ == "", true)
		for _, t := range ts {
			types.add(t, t == typ, libSearchTypeMatched(f, shown, t))
		}
	}
	return
}

// libSearchSelectorRows are search's selector rows, styled: the source
// row, shown above the query, and the type row, shown below it (#325).
// Each is "" where its selector does not apply.
func (m *Model) libSearchSelectorRows() (sourceRow, typeRow string) {
	sources, types := m.libSearchSelectors()
	_, sourceRow = sources.row(ui.PanelWidth)
	_, typeRow = types.row(ui.PanelWidth)
	return
}

// libSearchSelectorPlain is libSearchSelectorRows unstyled.
func (m *Model) libSearchSelectorPlain() (sourceRow, typeRow string) {
	sources, types := m.libSearchSelectors()
	sourceRow, _ = sources.row(ui.PanelWidth)
	typeRow, _ = types.row(ui.PanelWidth)
	return
}

// libSearchSelectorCount is how many rows the selectors take.
func (m *Model) libSearchSelectorCount() int {
	n := 0
	src, typ := m.libSearchSelectorPlain()
	for _, row := range []string{src, typ} {
		if row != "" {
			n++
		}
	}
	return n
}
