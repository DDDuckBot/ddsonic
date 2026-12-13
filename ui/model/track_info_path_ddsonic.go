package model

// ddsonic: Track Info's Path row fits its column (#330). A path or URL too
// wide for the row keeps its start and its identifying tail, the file's or
// URL's last segment, around a visible "…" in the middle, measured in
// terminal cells so wide characters never overflow the row. The plain view
// and the artwork view's metadata column each fit it to their own width.
// When more rows follow below the ones shown, the last row shown ends in a
// dim ↓; the Path then leaves room for it.

import (
	"slices"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// infoMoreCue marks the last row shown when more rows follow below.
const infoMoreCue = "↓"

// fitInfoPath fits path to width cells: whole when it fits, else a start,
// "…" and an end. When its last segment (from the last "/") fits beside the
// "…", the end is that segment, with at least two thirds of the room, and
// the start is the path's own. When even the last segment is too wide, the
// directories give way: the start is the start of the file's or URL's last
// part, often a track number or artist, and the end is its end, extension
// included, each half the room. A width below one cell is unknown, and path
// is left whole.
func fitInfoPath(path string, width int) string {
	total := ansi.StringWidth(path)
	if width < 1 || total <= width {
		return path
	}
	room := width - 1 // the "…"
	name := path
	if i := strings.LastIndex(strings.TrimRight(path, "/"), "/"); i >= 0 {
		if seg := ansi.StringWidth(path[i:]); seg <= room {
			tail := cellTail(path, total, max(seg, room-room/3))
			return ansi.Truncate(path, room-ansi.StringWidth(tail), "") + "…" + tail
		}
		name = path[i+1:]
	}
	tail := cellTail(name, ansi.StringWidth(name), room-room/2)
	return ansi.Truncate(name, room-ansi.StringWidth(tail), "") + "…" + tail
}

// cellTail is the end of s, total cells wide, at most n cells wide, never
// splitting a wide character.
func cellTail(s string, total, n int) string {
	if n <= 0 {
		return ""
	}
	for cut := total - n; ; cut++ {
		if tail := ansi.TruncateLeft(s, cut, ""); ansi.StringWidth(tail) <= n {
			return tail
		}
	}
}

// infoWindow is Track Info's rows shown in a column width cells wide and
// rows tall, from the scroll position, the Path fitted to the column and
// the last row ending in the cue when more rows follow below, cut short
// before it with clip, as the view cuts its other rows.
func (m Model) infoWindow(width, rows int, clip string) []string {
	gutter := 0
	if len(m.infoLines()) > rows {
		gutter = 2 // a blank cell and the cue
	}
	lines := m.infoLinesIn(width - gutter)
	start := min(m.infoScroll, max(0, len(lines)-rows))
	end := max(start, min(start+rows, len(lines)))
	shown := slices.Clone(lines[start:end])
	if end < len(lines) && len(shown) > 0 && width > gutter {
		last := ansi.Truncate(shown[len(shown)-1], width-gutter, clip)
		shown[len(shown)-1] = last + strings.Repeat(" ", width-1-ansi.StringWidth(last)) + dimStyle.Render(infoMoreCue)
	}
	return shown
}
