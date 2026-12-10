package model

// ddsonic: paged lists (#297). A library.PagedLevel, the full station
// directory under All Stations, is too long to load at once. Its frame
// loads the first page, then the next each time the cursor comes within
// libMoreAhead of the last row loaded, so it holds the rows looked at and
// a render costs the rows in view, as in any list. S reads the list again
// from its top in the next order (library_sort.go). The cursor stops at
// the last row loaded instead of wrapping while more are to come. A page
// that finds the list replaced (library.ErrPageExpired) reads it again
// from its first page, keeping the highlighted row when it is there.

import (
	"context"
	"errors"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/library"
)

// libraryMoreMsg is a paged list's next page.
type libraryMoreMsg struct {
	gen     uint64
	entries []library.Entry
	next    string
	err     error
}

// libPaged reports whether f lists a library.PagedLevel.
func (f *libFrame) libPaged() (library.PagedLevel, bool) {
	pl, ok := f.level.(library.PagedLevel)
	return pl, ok
}

// hasMore reports whether f is a paged list with rows not loaded yet.
func (f *libFrame) hasMore() bool { return f.next != "" }

// stopMore cancels f's next page in flight, if any; its result, should it
// still arrive, finds no frame and is dropped.
func (f *libFrame) stopMore() {
	if f.moreStop != nil {
		f.moreStop()
	}
	f.moreStop, f.moreGen = nil, 0
}

// libFirstPage is the load of a paged level's first page in frame order s,
// with how many rows the list holds in all when it counts them
// (library.CountedLevel), as the header shows them.
func libFirstPage(ctx context.Context, pl library.PagedLevel, s library.Sort, gen uint64) tea.Msg {
	if cl, ok := pl.(library.CountedLevel); ok {
		entries, next, total, err := cl.LoadFirstPage(ctx, s)
		return libraryLoadedMsg{gen: gen, entries: entries, err: err, next: next, total: total}
	}
	entries, next, err := pl.LoadPage(ctx, s, "")
	return libraryLoadedMsg{gen: gen, entries: entries, err: err, next: next}
}

// libTotal is the total the header shows for f: the rows of the whole list
// where it counts them, else the rows loaded.
func (f *libFrame) libTotal() int { return max(f.total, len(f.entries)) }

// libMoreAhead is how near the last loaded row the cursor comes before the
// next page loads: two screens, so paging down rarely waits.
func (m *Model) libMoreAhead() int { return 2 * m.libListBudget() }

// libMore loads the top list's next page when the cursor is near the end
// of the rows loaded, and none is loading. Elsewhere it is nil.
func (m *Model) libMore() tea.Cmd {
	if !m.libraryEnabled() {
		return nil
	}
	f := m.libTop()
	pl, ok := f.libPaged()
	if !ok || !f.hasMore() || f.moreStop != nil || f.loading() || f.err != nil {
		return nil
	}
	if f.cursor < len(f.entries)-m.libMoreAhead() {
		return nil
	}
	ctx, cancel := context.WithTimeout(m.libContext(), libraryLoadTimeout)
	f.moreGen, f.moreStop = nextRequest(&m.lib.gen), cancel
	gen, s, after := f.moreGen, f.sort, f.next
	return func() tea.Msg {
		defer cancel()
		entries, next, err := pl.LoadPage(ctx, s, after)
		return libraryMoreMsg{gen: gen, entries: entries, next: next, err: err}
	}
}

// libraryMoreLoaded adds a next page to the frame that asked for it.
func (m *Model) libraryMoreLoaded(msg libraryMoreMsg) tea.Cmd {
	var f *libFrame
	for i := range m.lib.stack {
		if m.lib.stack[i].moreGen == msg.gen {
			f = &m.lib.stack[i]
		}
	}
	if f == nil {
		return nil // superseded: the list was reloaded, re-sorted or left
	}
	f.moreStop, f.moreGen = nil, 0
	switch {
	case errors.Is(msg.err, library.ErrPageExpired):
		if f != m.libTop() {
			f.stale = true // read again when it is the top (libraryPop)
			return nil
		}
		return m.libraryRefresh()
	case errors.Is(msg.err, context.Canceled):
		return nil
	case msg.err != nil:
		// The rows loaded stay; moving the cursor asks again.
		m.status.Errorf(statusTTLDefault, "%s: %s", f.level.Title(), msg.err)
		return nil
	}
	f.loaded = append(f.loaded, msg.entries...)
	f.setEntries(f.loaded)
	f.next = msg.next
	if f != m.libTop() {
		return nil
	}
	m.libAdjustScroll()
	return m.libMore() // the cursor may still be near the end (End, a short page)
}
