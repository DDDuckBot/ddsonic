package harness

import (
	"slices"
	"strings"
	"testing"
)

const libraryScreen = `╭──────────────────────────────────────────────────────────────────────────────╮
│  🦆 ddsonic dev                                                   [Library]  │
│  ♫ Test Artist - First Song · Test Album                                     │
│  00:01 / 00:02                                                    ▶ Playing  │
│  ●─────────────────────────────────────────────────────────────────────────  │
│  ── Music / Local / Albums · Album A–Z  2/3 ───────────────────────────────  │
│    Local ✓ Synced                                                            │
│    A note about this level.                                                  │
│    Keep Album                                                     Keeper ›   │
│  > Added Album                                                  Newcomer ›   │
│                                                                              │
│  ──────────────────────────────────────────────────────────────────────────  │
│   j k  Move  g G  Top, bottom  Enter l  Open  q  Quit                        │
╰──────────────────────────────────────────────────────────────────────────────╯
`

// musicScreen is the first start's Music level while the startup syncs'
// line shows: the sources' status above the rows, not one of them.
const musicScreen = `╭──────────────────────────────────────────────────────────────────────────────╮
│  🦆 ddsonic dev                                                   [Library]  │
│  ♫ No track loaded                                                           │
│  00:00 / 00:00                                                    ■ Stopped  │
│  ●─────────────────────────────────────────────────────────────────────────  │
│  ── Music  1/5 ────────────────────────────────────────────────────────────  │
│    Local ✓ Synced · Radio Not synced                                         │
│  > Local ›                                                                   │
│    Radio ›                                                                   │
│    Sounds ›                                                                  │
│    Search ›                                                                  │
│    Settings ›                                                                │
│                                                                              │
│  ──────────────────────────────────────────────────────────────────────────  │
│   j k  Move  g G  Top, bottom  Enter l  Open  q  Quit                        │
╰──────────────────────────────────────────────────────────────────────────────╯
`

func TestParseView(t *testing.T) {
	v := ParseView(libraryScreen)
	if !v.At("Music / Local / Albums · Album A–Z") {
		t.Errorf("breadcrumb = %q", v.Breadcrumb)
	}
	if !strings.Contains(v.Heading, "2/3") || strings.Contains(v.Heading, "─") {
		t.Errorf("heading = %q, want the position and no rule", v.Heading)
	}
	if v.SyncLine != "Local ✓ Synced" {
		t.Errorf("sync line = %q", v.SyncLine)
	}
	if want := []string{"A note about this level.", "Keep Album Keeper", "Added Album Newcomer"}; !slices.Equal(v.Rows, want) {
		t.Errorf("rows = %q, want %q", v.Rows, want)
	}
	if !v.HasRow("Added Album") || v.HasRow("Quit") || v.HasRow("Synced") {
		t.Errorf("HasRow reads outside the list: rows %q", v.Rows)
	}
	if v.NowPlaying != "♫ Test Artist - First Song · Test Album" || !strings.Contains(v.Transport, "Playing") {
		t.Errorf("now playing %q, transport %q", v.NowPlaying, v.Transport)
	}
	if len(v.Lines) != 4 || !strings.HasPrefix(v.Lines[3], "> ") {
		t.Errorf("lines = %q, want the cursor kept on the selected line", v.Lines)
	}
}

// The sync line is the sources' status, not a row: the rows are what the
// cursor can select.
func TestParseViewSyncLineIsNoRow(t *testing.T) {
	v := ParseView(musicScreen)
	if !v.At("Music") {
		t.Errorf("breadcrumb = %q", v.Breadcrumb)
	}
	if v.SyncLine != "Local ✓ Synced · Radio Not synced" {
		t.Errorf("sync line = %q", v.SyncLine)
	}
	if want := []string{"Local", "Radio", "Sounds", "Search", "Settings"}; !slices.Equal(v.Rows, want) {
		t.Errorf("rows = %q, want %q", v.Rows, want)
	}

	// Only the line under the heading, and only in the sync line's shape: a
	// row that merely mentions a state stays a row.
	for _, tt := range []struct {
		body     string
		syncLine string
		rows     []string
	}{
		{"  Spotify ✗ Sync failed · cached\n> Liked Songs ›\n", "Spotify ✗ Sync failed · cached", []string{"Liked Songs"}},
		{"  Jellyfin Cached · Local ↻ Syncing… · Radio Unavailable · Spotify Sign-in required\n> All Music ›\n", "Jellyfin Cached · Local ↻ Syncing… · Radio Unavailable · Spotify Sign-in required", []string{"All Music"}},
		{"  Local ✓ Current\n> Local ›\n", "Local ✓ Current", []string{"Local"}},
		{"> Not synced ›\n  Cached ›\n", "", []string{"Not synced", "Cached"}},
		{"  Radio Not synced ›\n> Local ›\n", "", []string{"Radio Not synced", "Local"}},
		{"> Album · cached\n", "", []string{"Album · cached"}},
	} {
		v := ParseView("── Music  1/2 ───\n" + tt.body + "──────\n")
		if v.SyncLine != tt.syncLine || !slices.Equal(v.Rows, tt.rows) {
			t.Errorf("%q: sync line %q, rows %q; want %q, %q", tt.body, v.SyncLine, v.Rows, tt.syncLine, tt.rows)
		}
	}
}

// A screen that is not the library has no breadcrumb, so no expectation
// about a level can match it by accident.
func TestParseViewOfAnotherScreen(t *testing.T) {
	for _, screen := range []string{"", "bash: ddsonic: command not found\n$ ", "ddsonic cannot use its control socket: the path is 108 bytes\n"} {
		if v := ParseView(screen); v.Breadcrumb != "" || len(v.Rows) != 0 {
			t.Errorf("ParseView(%q) = breadcrumb %q, rows %q", screen, v.Breadcrumb, v.Rows)
		}
	}
	// Without the frame, as on a short terminal.
	v := ParseView("♫ No track loaded\n00:00 / 00:00   ■ Stopped\n── Music  1/4 ───\n> All Music ›\n  Local ›\n──────\n q  Quit\n")
	if !v.At("Music") || !slices.Equal(v.Rows, []string{"All Music", "Local"}) {
		t.Errorf("frameless: breadcrumb %q, rows %q", v.Breadcrumb, v.Rows)
	}
}

func TestShellQuote(t *testing.T) {
	for in, want := range map[string]string{
		"plain":      "'plain'",
		"two words":  "'two words'",
		"it's":       `'it'\''s'`,
		"$HOME;rm x": "'$HOME;rm x'",
	} {
		if got := shellQuote(in); got != want {
			t.Errorf("shellQuote(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestSyncsafe(t *testing.T) {
	for n, want := range map[int][]byte{0: {0, 0, 0, 0}, 127: {0, 0, 0, 127}, 128: {0, 0, 1, 0}, 16384: {0, 1, 0, 0}} {
		if got := syncsafe(n); !slices.Equal(got, want) {
			t.Errorf("syncsafe(%d) = %v, want %v", n, got, want)
		}
	}
}
