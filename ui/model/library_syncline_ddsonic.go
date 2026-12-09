package model

// ddsonic: #297. The sync line: the catalog syncs' status on its own line
// under the breadcrumb, while it matters, rather than in the breadcrumb.
//
// A sync's start shows the line: an overview of every enabled,
// sync-capable source, in name order, idle ones included, each in its
// state (Omakase V §4). Showing it asks nothing of any source. It goes,
// whole, libSyncDismissAfter after the last running sync ends,
// giving its row back to the list. A sync that starts before then takes
// over: each start and each end moves syncLineGen on, so a dismissal
// scheduled earlier finds it changed and leaves the line alone.
//
// What needs the listener stays discoverable once the line is gone: at the
// levels of a source whose last sync failed, or that needs sign-in, the
// line shows that source alone. Settings keeps the radio directory's status
// (library_settings_radio_ddsonic.go).

import (
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/bjarneo/cliamp/library"
)

// libSyncDismissAfter is how long the sync line stays after the last
// running sync ends.
const libSyncDismissAfter = 30 * time.Second

// libSyncDismissMsg is the sync line's dismissal, scheduled at generation
// gen of the line (lib.syncLineGen).
type libSyncDismissMsg struct{ gen uint64 }

// libSyncLineStarted shows the sync line, provider listed in it, and
// cancels any dismissal pending.
func (m *Model) libSyncLineStarted(provider string) {
	st := m.libSyncState(provider)
	st.listed, st.completed = true, false
	m.lib.syncLine = true
	m.lib.syncLineGen++
	m.libAdjustScroll()
}

// libSyncLineSettle schedules the line's dismissal once no sync runs.
func (m *Model) libSyncLineSettle() tea.Cmd {
	if !m.lib.syncLine {
		return nil
	}
	for _, st := range m.lib.sync {
		if st.running {
			return nil
		}
	}
	m.lib.syncLineGen++
	gen := m.lib.syncLineGen
	return teaTick(libSyncDismissAfter, func(time.Time) tea.Msg { return libSyncDismissMsg{gen: gen} })
}

// libSyncLineDismiss hides the line, unless a sync started or ended since
// msg was scheduled.
func (m *Model) libSyncLineDismiss(msg libSyncDismissMsg) {
	if msg.gen != m.lib.syncLineGen {
		return
	}
	m.lib.syncLine = false
	for _, st := range m.lib.sync {
		st.completed = false
	}
	m.libAdjustScroll()
}

// libSyncLabel is provider's name in the sync line: the radio directory is
// Radio there, as it is in Settings.
func libSyncLabel(provider string) string {
	if provider == library.RadioDirectorySource {
		return "Radio"
	}
	return library.SourceLabel(provider)
}

// libSyncLineProviders are the sources the line lists, in name order: while
// it shows, every listed source; else the source of the level being
// browsed when its last sync failed or it needs sign-in.
func (m *Model) libSyncLineProviders() []string {
	var providers []string
	for provider, st := range m.lib.sync {
		if m.lib.syncLine && st.listed {
			providers = append(providers, provider)
		}
	}
	if provider := libFrameProvider(m.libTop()); provider != "" && !slices.Contains(providers, provider) {
		if st := m.lib.sync[provider]; st != nil && (st.needsAuth || (!st.running && st.lastErr != "")) {
			providers = append(providers, provider)
		}
	}
	slices.Sort(providers)
	return providers
}

// libSyncLine is the sync line, rendered and cut to the body's width, or
// nil when it has nothing to say, while the sign-in it may ask for is
// under way here, or when the body is too short to give it a row
// (libNoteMinRows).
func (m *Model) libSyncLine() []string {
	if !m.libraryEnabled() || m.libSigningInHere(m.libTop()) {
		return nil
	}
	width, rows := m.bodySize()
	if rows-1 < libNoteMinRows {
		return nil
	}
	providers := m.libSyncLineProviders()
	if len(providers) == 0 {
		return nil
	}
	sep := dimStyle.Render(" · ")
	parts := make([]string, len(providers))
	for i, provider := range providers {
		parts[i] = libSyncLabel(provider) + " " + m.libSyncState(provider).render(m.libCachedSuffix(provider))
	}
	line := libNoteIndent + strings.Join(parts, sep)
	return []string{ansi.Truncate(line, width, "…")}
}

// render is one source's state in the sync line, its symbol and words in
// the theme's color for it, any "· cached" muted. Only a sync that
// succeeded while the line shows says Synced; one stopped says what was so
// before it.
func (st *libSync) render(cached string) string {
	switch {
	case st.needsAuth:
		return feedbackWarningStyle.Render("Sign-in required") + dimStyle.Render(cached)
	case st.running:
		return trackStyle.Render("↻ Syncing…")
	case st.unavailable:
		return feedbackWarningStyle.Render("Unavailable")
	case st.lastErr != "":
		return errorStyle.Render("✗ Sync failed") + dimStyle.Render(cached)
	case st.completed:
		return feedbackSuccessStyle.Render("✓ Synced")
	case st.lastSuccess.IsZero(): // never synced
		return dimStyle.Render("Not synced")
	case st.current: // synced before, its next sync not yet due
		return feedbackSuccessStyle.Render("✓ Current")
	}
	return dimStyle.Render("Cached") // synced before; due, or synced only when asked
}

// libSyncLinePrefix is the sync line as the body's first line, or "".
func libSyncLinePrefix(line []string) string {
	if len(line) == 0 {
		return ""
	}
	return line[0] + "\n"
}
