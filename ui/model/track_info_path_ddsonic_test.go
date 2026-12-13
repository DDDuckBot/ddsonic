package model

// ddsonic: Track Info fits the Path row to its column (#330), keeping the
// file's or URL's identifying tail, and marks rows hidden below.

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/bjarneo/cliamp/playlist"
)

// Synthetic paths: an ASCII deep path, wide Unicode, a URL, a filename
// without spaces or separators, and one that fits at 120 columns.
const (
	infoPathDeep     = "/srv/archive/listening-room/Field Recordings Collection/2024 Northern Expedition/Disc 03 Supplementary/First Light.flac"
	infoPathWide     = "/srv/音楽/北の探検隊/フィールド録音集 第三巻/補足ディスク/夜明けの光 — ファーストライト.flac"
	infoPathURL      = "https://stream.example.invalid/radio/archive/2024/night-signals/collections/episode-0042-river-glass.mp3?part=2"
	infoPathUnbroken = "/srv/x/AVeryLongUnbrokenFilenameWithoutAnySpacesOrSeparatorsThatIsLongerThanTheWholePathColumnEvenAtOneHundredTwentyColumns.flac"
	infoPathShort    = "/srv/music/Field Notes/River Glass.flac"
)

// infoPathTail is the identifying tail of each path that must stay visible.
var infoPathTail = map[string]string{
	infoPathDeep:  "/First Light.flac",
	infoPathWide:  "/夜明けの光 — ファーストライト.flac",
	infoPathURL:   "/episode-0042-river-glass.mp3?part=2",
	infoPathShort: "/srv/music/Field Notes/River Glass.flac",
}

func TestFitInfoPath(t *testing.T) {
	for _, path := range []string{infoPathDeep, infoPathWide, infoPathURL, infoPathUnbroken, infoPathShort} {
		for _, width := range []int{1, 2, 12, 30, 40, 60, 68, 108, 200} {
			got := fitInfoPath(path, width)
			if ansi.StringWidth(path) <= width {
				if got != path {
					t.Errorf("fitInfoPath(%q, %d) = %q, want it whole", path, width, got)
				}
				continue
			}
			if w := ansi.StringWidth(got); w > width || w < width-1 {
				t.Errorf("fitInfoPath(%q, %d) = %q, %d cells", path, width, got, w)
			}
			if !strings.Contains(got, "…") {
				t.Errorf("fitInfoPath(%q, %d) = %q, no visible ellipsis", path, width, got)
			}
			tail := infoPathTail[path]
			if tail != "" && ansi.StringWidth(tail) < width && !strings.HasSuffix(got, tail) {
				t.Errorf("fitInfoPath(%q, %d) = %q, lost %q", path, width, got, tail)
			}
			if !strings.HasSuffix(got, path[len(path)-min(len(path), 5):]) && width > 5 {
				t.Errorf("fitInfoPath(%q, %d) = %q, lost the end", path, width, got)
			}
		}
	}
	// Room enough for the head: it keeps the root too.
	if got := fitInfoPath(infoPathDeep, 68); !strings.HasPrefix(got, "/srv/") || !strings.HasSuffix(got, "/First Light.flac") {
		t.Errorf("fitInfoPath(deep, 68) = %q, want the root, an ellipsis and the filename", got)
	}
}

// infoView is the queue at w×h with track selected and Track Info open,
// with artwork for it when art is true: a URL is a live station playing,
// with its station artwork.
func infoView(t *testing.T, w, h int, track playlist.Track, art bool) Model {
	t.Helper()
	f := &fakeArt{have: map[string]bool{}}
	m, eng := newQueueModel(t)
	m.SetFrameBorder(true)
	m.SetArtwork(f.load)
	m = resized(t, m, w, h)
	if playlist.IsURL(track.Path) {
		track.Stream, track.Realtime = true, true
		m.playlist.Replace([]playlist.Track{track})
		m.playlist.SetIndex(0)
		m.plCursor = 0
		m.setPlaybackTrack(track)
		eng.playing = true
		if art {
			f.have[stationA] = true
			m, _ = send(t, m, stationArtworkMsg{station: track.Path, url: stationA})
		}
	} else {
		m.playlist.SetTrack(m.plCursor, track)
		if art {
			f.have[m.libArtRef().Key] = true
		}
	}
	m, _ = press(t, m, "i")
	if !m.showInfo {
		t.Fatal("Track Info did not open")
	}
	if hasArt(m) != art {
		t.Fatalf("artwork shown %v, want %v:\n%s", hasArt(m), art, stripAnsi(m.View().Content))
	}
	checkFrame(t, m, w, h)
	return m
}

// scrollInfoTo scrolls Track Info down until a row contains want.
func scrollInfoTo(t *testing.T, m Model, want string) (Model, string) {
	t.Helper()
	for range 40 {
		for _, row := range strings.Split(stripAnsi(m.View().Content), "\n") {
			if strings.Contains(row, want) {
				return m, row
			}
		}
		m, _ = press(t, m, "j")
	}
	t.Fatalf("no row shows %q:\n%s", want, stripAnsi(m.View().Content))
	return m, ""
}

func TestInfoPathKeepsItsTail(t *testing.T) {
	sizes := []struct{ w, h int }{{80, 24}, {120, 40}}
	for _, art := range []bool{false, true} {
		for _, size := range sizes {
			for _, path := range []string{infoPathDeep, infoPathWide, infoPathURL, infoPathShort} {
				m := infoView(t, size.w, size.h, playlist.Track{Path: path, Title: "First Light"}, art)
				m, row := scrollInfoTo(t, m, "Path: ")
				if !strings.Contains(row, infoPathTail[path]) {
					t.Errorf("art=%v %d×%d: Path row lost %q:\n%s", art, size.w, size.h, infoPathTail[path], row)
				}
				if whole := strings.Contains(row, path); whole == strings.Contains(row, "…") {
					t.Errorf("art=%v %d×%d: Path row %q, want the whole path or a visible ellipsis", art, size.w, size.h, row)
				}
				checkFrame(t, m, size.w, size.h)
			}
		}
	}
}

func TestInfoScrollCue(t *testing.T) {
	overflowed := map[bool]bool{}
	full := playlist.Track{Path: infoPathDeep, Title: "First Light", Artist: "Field Notes", Album: "Northern Expedition",
		Genre: "Field Recording", Year: 2024, TrackNumber: 3, DurationSecs: 180}
	for _, art := range []bool{false, true} {
		// The shorter sizes leave fewer rows than the metadata has.
		for _, size := range []struct{ w, h int }{{80, 24}, {120, 40}, {80, 20}, {120, 24}} {
			m := infoView(t, size.w, size.h, full, art)
			_, rows := m.bodySize()
			lines := len(m.infoLines())
			cue := func() bool {
				return strings.Contains(stripAnsi(m.renderInfoBody()), "↓")
			}
			if lines <= rows {
				if cue() {
					t.Errorf("art=%v %d×%d: cue with all %d rows shown in %d", art, size.w, size.h, lines, rows)
				}
				continue
			}
			overflowed[art] = true
			if !cue() {
				t.Errorf("art=%v %d×%d: no cue with %d rows in %d", art, size.w, size.h, lines, rows)
			}
			body := strings.Split(m.renderInfoBody(), "\n")
			if last := stripAnsi(body[len(body)-1]); !strings.HasSuffix(strings.TrimRight(last, " "), "↓") {
				t.Errorf("art=%v %d×%d: the cue is not on the last row: %q", art, size.w, size.h, last)
			}
			// Scrolling down, the Path keeps its filename on every row it
			// takes, the last row shown with the cue too.
			for range lines {
				for _, row := range strings.Split(stripAnsi(m.renderInfoBody()), "\n") {
					if strings.Contains(row, "Path: ") && !strings.Contains(row, "/First Light.flac") {
						t.Errorf("art=%v %d×%d scroll %d: Path row lost the filename: %q", art, size.w, size.h, m.infoScroll, row)
					}
				}
				m, _ = press(t, m, "j")
			}
			if cue() {
				t.Errorf("art=%v %d×%d: cue at the bottom:\n%s", art, size.w, size.h, stripAnsi(m.renderInfoBody()))
			}
			checkFrame(t, m, size.w, size.h)
		}
	}
	if !overflowed[false] || !overflowed[true] {
		t.Fatalf("no overflow covered: plain %v, artwork %v", overflowed[false], overflowed[true])
	}
}
