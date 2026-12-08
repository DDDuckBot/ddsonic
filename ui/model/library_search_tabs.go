package model

// ddsonic: search's source and type selectors (#325). The search level
// loads every source's rows at once, each row naming its source's tab
// (library.SearchLevel), and the frame shows one tab's rows at a time,
// narrowed to one result type or All. The sources are the ones set up, in
// a fixed order, so they stay put while the user types; the types are what
// the shown source can really return (library.SearchTyper).
//
// Shift+Up and Shift+Down step to the previous and next source, Shift+Left
// and Shift+Right to the previous and next type, wrapping at both ends and
// skipping an option with nothing to show, from the query or the results:
// the query, its text cursor and the focus stay. A new source starts at
// All. Each source keeps its cursor across switches and refreshes. A
// single source has no source selector, and a source with a single type
// no type selector. The selectors only show rows already loaded: they
// never load anything.

import (
	"slices"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/bjarneo/cliamp/catalog"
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

// libSearchChoose chooses the tab to show when the query asks for one, or
// none is chosen yet. A source: still being typed names the tabs it wants,
// and one of them shows. Otherwise the first tab with matches is chosen,
// once: after that, the tab changes only when the user changes it, never as
// matches come and go while they type.
func (m *Model) libSearchChoose(f *libFrame, sources []string) {
	sl, _ := f.level.(library.SearchLevel)
	if named := catalog.ParseQuery(sl.Query()).Providers; len(named) > 0 && !slices.Contains(named, m.lib.searchTab) {
		for _, s := range sources {
			if slices.Contains(named, s) {
				m.libSearchSetSource(s)
				return
			}
		}
	}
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

// libSearchSourceEnabled reports whether source has something to show: a
// result, or a row that searches beyond the catalog. Until the rows are
// known every source has.
func libSearchSourceEnabled(f *libFrame, source string) bool {
	return !libSearchRowsKnown(f) || slices.ContainsFunc(f.tabs.rows[source], func(e library.Entry) bool { return e.Section != "" })
}

// libSearchTypeEnabled reports whether source has a result of typ. All
// ("") always has something to show.
func libSearchTypeEnabled(f *libFrame, source, typ string) bool {
	return typ == "" || !libSearchRowsKnown(f) || slices.ContainsFunc(f.tabs.rows[source], func(e library.Entry) bool { return e.Section == typ })
}

// libStepOption is the option step places on from cur among opts (-1 the
// previous, 1 the next), wrapping at both ends and passing over the ones
// not enabled; cur when no other is.
func libStepOption(opts []string, cur string, step int, enabled func(string) bool) string {
	n := len(opts)
	i := max(slices.Index(opts, cur), 0)
	for k := 1; k < n; k++ {
		if o := opts[((i+step*k)%n+n)%n]; enabled(o) {
			return o
		}
	}
	return cur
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
	next := libStepOption(sources, shown, step, func(s string) bool { return libSearchSourceEnabled(f, s) })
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
	cur := m.libSearchShownType(f, shown)
	next := libStepOption(slices.Concat([]string{""}, types), cur, step, func(typ string) bool {
		return libSearchTypeEnabled(f, shown, typ)
	})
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

// full is every option: "[Local]  Spotify  Radio".
func (s libSelector) full() (plain, styled string) {
	return strings.Join(s.plain, "  "), strings.Join(s.styled, "  ")
}

// compact is the chosen option alone between the step arrows, for a panel
// too narrow for every option: "◂ Spotify ▸".
func (s libSelector) compact(width int) string {
	return playlistSelectedStyle.Render(truncate("  ◂ "+s.shown+" ▸", width))
}

// libSearchSelectorLines are the selectors under the search input, or none:
// the sources, then the shown source's types, each where it applies. On a
// wide panel they share a line, "  [Local]  Spotify  Radio  │  [All]
// Artists  Albums"; otherwise each has its own, and a selector too wide
// for its line shows its chosen option alone. A source or a type with no
// matches is dim.
func (m *Model) libSearchSelectorLines() []string {
	f := m.libTop()
	sources := libSearchSources(f)
	if sources == nil {
		return nil
	}
	shown := m.libSearchShown(f)
	var selectors []libSelector
	if len(sources) > 1 {
		var s libSelector
		for _, src := range sources {
			s.add(library.SourceLabel(src), src == shown, f.tabs != nil && f.tabs.matched[src])
		}
		selectors = append(selectors, s)
	}
	if types := libSearchTypes(f, shown); types != nil {
		var s libSelector
		typ := m.libSearchShownType(f, shown)
		s.add("All", typ == "", true)
		for _, t := range types {
			s.add(t, t == typ, libSearchTypeEnabled(f, shown, t))
		}
		selectors = append(selectors, s)
	}
	width := ui.PanelWidth
	if len(selectors) == 2 {
		p0, s0 := selectors[0].full()
		p1, s1 := selectors[1].full()
		const sep = "  │  "
		if lipgloss.Width("  "+p0+sep+p1) <= width {
			return []string{"  " + s0 + dimStyle.Render(sep) + s1}
		}
	}
	lines := make([]string, len(selectors))
	for i, s := range selectors {
		plain, styled := s.full()
		if lipgloss.Width("  "+plain) <= width {
			lines[i] = "  " + styled
		} else {
			lines[i] = s.compact(width)
		}
	}
	return lines
}

// libSearchHintLines are shown under an empty query: what is searched. They
// teach no query syntax and no keys: the selector keys are the key bar's
// and the keymap's, under the hint policy (key_hints.go).
func (m *Model) libSearchHintLines(sl library.SearchLevel) []string {
	var labels []string
	for _, s := range sl.Sources() {
		labels = append(labels, library.SourceLabel(s))
	}
	what := "your library"
	if n := len(labels); n > 0 {
		what = labels[n-1]
		if n > 1 {
			what = strings.Join(labels[:n-1], ", ") + " and " + what
		}
	}
	return []string{"  Type to search " + what + "."}
}
