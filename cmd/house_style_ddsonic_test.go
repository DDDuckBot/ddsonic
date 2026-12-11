package cmd

// ddsonic (#318, Frozen Duck): the house style (AGENTS.md) on the human
// output of `ddsonic playlist` and `ddsonic history`. A short confirmation or
// status ends without a period; a complete explanatory sentence keeps its
// punctuation. Lines are checked whole, so a trailing "." fails.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/history"
	"github.com/bjarneo/cliamp/playlist"
)

// outputLines runs fn under captureStdout and returns its trimmed lines.
func outputLines(t *testing.T, what string, fn func() error) []string {
	t.Helper()
	out, err := captureStdout(t, fn)
	if err != nil {
		t.Fatalf("%s: %v", what, err)
	}
	var lines []string
	for _, l := range strings.Split(out, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			lines = append(lines, l)
		}
	}
	return lines
}

func wantOutputLine(t *testing.T, what string, lines []string, want string) {
	t.Helper()
	if !slices.Contains(lines, want) {
		t.Errorf("%s: no line %q in %q", what, want, lines)
	}
}

func TestPlaylistAndHistoryConfirmationsHaveNoPeriod(t *testing.T) {
	home := setupTestEnv(t)
	music := filepath.Join(home, "music")
	a := filepath.Join(music, "a.mp3")
	b := filepath.Join(music, "b.mp3")
	c := filepath.Join(music, "c.mp3")
	for _, p := range []string{a, b, c} {
		writeAudioFile(t, p)
	}
	dir := filepath.Join(home, "album")
	writeAudioFile(t, filepath.Join(dir, "d.mp3"))
	exported := filepath.Join(home, "mix.m3u")

	steps := []struct {
		what string
		fn   func() error
		want string
	}{
		{"create", func() error { return PlaylistCreate("mix", []string{a}, "", nil) }, `Created playlist "mix" with 1 track`},
		{"create empty", func() error { return PlaylistCreate("empty", nil, "", nil) }, `Created empty playlist "empty"`},
		{"create dir", func() error { return PlaylistCreate("dirs", nil, "", []string{dir}) }, `Created playlist "dirs" referencing directory ` + dir},
		{"show empty", func() error { return PlaylistShow("empty", false) }, `Playlist "empty" is empty`},
		{"add", func() error { return PlaylistAdd("mix", []string{b, c}, nil) }, `Added 2 tracks to "mix"`},
		{"add dir again", func() error { return PlaylistAdd("dirs", nil, []string{dir}) }, `No new directories added to "dirs" (already present)`},
		{"dirs", func() error { return PlaylistDirs("mix") }, `Playlist "mix" has no directory sources`},
		{"dedupe", func() error { return PlaylistDedupe("mix") }, `No duplicates found in "mix"`},
		{"sort", func() error { return PlaylistSort("mix", "path") }, `Sorted "mix" by path`},
		{"remove", func() error { return PlaylistRemove("mix", 3) }, `Removed track 3 from "mix"`},
		{"rename", func() error { return PlaylistRename("mix", "mix2") }, `Renamed playlist "mix" to "mix2"`},
		{"export", func() error { return PlaylistExport("mix2", "m3u", exported) }, `Exported "mix2" to ` + exported},
		{"import", func() error { return PlaylistImport(exported, "imported") }, `Imported 2 tracks into "imported"`},
		{"doctor", func() error { return PlaylistDoctor("", false) }, `No missing local files found`},
		{"delete", func() error { return PlaylistDelete("imported") }, `Deleted playlist "imported"`},
		{"history clear", HistoryClear, `History cleared`},
	}
	for _, s := range steps {
		lines := outputLines(t, s.what, s.fn)
		wantOutputLine(t, s.what, lines, s.want)
		for _, l := range lines {
			if strings.HasSuffix(l, ".") {
				t.Errorf("%s: short line %q ends in a period", s.what, l)
			}
		}
	}

	// Pruning a missing file reports without a period.
	if err := os.Remove(b); err != nil {
		t.Fatal(err)
	}
	lines := outputLines(t, "doctor --fix", func() error { return PlaylistDoctor("mix2", true) })
	if !slices.ContainsFunc(lines, func(l string) bool { return strings.HasPrefix(l, "Pruned 1 ") }) {
		t.Errorf("doctor --fix: no Pruned line in %q", lines)
	}
	for _, l := range lines {
		if strings.HasSuffix(l, ".") {
			t.Errorf("doctor --fix: short line %q ends in a period", l)
		}
	}
}

// Complete explanatory sentences keep their punctuation.
func TestPlaylistAndHistoryExplanationsKeepTheirPunctuation(t *testing.T) {
	setupTestEnv(t)
	wantOutputLine(t, "history", outputLines(t, "history", func() error { return HistoryShow(0, false) }),
		"No history yet — listen to a track for at least 50% of its duration to record it.")
	wantOutputLine(t, "bookmarks", outputLines(t, "bookmarks", PlaylistBookmarks),
		"No bookmarks yet. Press f on a track to bookmark it.")
}

// The counts in the `ddsonic playlist` and `ddsonic history` output and errors
// exercised below are singular for one ("1 track", "1 duplicate", "1 bookmark",
// "1 directory-sourced track") and plural for more (#318, Frozen Duck). Scope:
// only these paths, not all CLI copy.
func TestOneTrackCountsAreSingular(t *testing.T) {
	home := setupTestEnv(t)
	a := filepath.Join(home, "music", "a.mp3")
	b := filepath.Join(home, "music", "b.mp3")
	writeAudioFile(t, a)
	writeAudioFile(t, b)
	gone := filepath.Join(home, "music", "gone.mp3")
	writeAudioFile(t, gone)
	album := filepath.Join(home, "album")
	writeAudioFile(t, filepath.Join(album, "d.mp3"))
	exported := filepath.Join(home, "solo.m3u")
	dupList := filepath.Join(home, "dup.m3u")
	if err := os.WriteFile(dupList, []byte(a+"\n"+a+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	steps := []struct {
		what string
		fn   func() error
		want string
	}{
		{"create empty", func() error { return PlaylistCreate("solo", nil, "", nil) }, `Created empty playlist "solo"`},
		{"add", func() error { return PlaylistAdd("solo", []string{a}, nil) }, `Added 1 track to "solo"`},
		{"bookmark", func() error { return PlaylistBookmark("solo", 1) }, `★ a`},
		{"bookmarks", PlaylistBookmarks, `1 bookmark across 2 playlists`},
		{"add duplicate", func() error { return PlaylistAdd("solo", []string{a, b}, nil) }, `Added 1 track to "solo" (1 duplicate skipped)`},
		{"remove", func() error { return PlaylistRemove("solo", 2) }, `Removed track 2 from "solo"`},
		{"list", PlaylistList, `solo       1 track`},
		{"show", func() error { return PlaylistShow("solo", false) }, `Playlist: solo (1 track)`},
		{"enrich", func() error { return PlaylistEnrich("solo", "path") }, `Enriched 1 track in "solo"`},
		{"export", func() error { return PlaylistExport("solo", "m3u", exported) }, `Exported "solo" to ` + exported},
		{"import", func() error { return PlaylistImport(exported, "copy") }, `Imported 1 track into "copy"`},
		{"re-add", func() error { return PlaylistAdd("solo", []string{b}, nil) }, `Added 1 track to "solo"`},
		{"add two duplicates", func() error { return PlaylistAdd("solo", []string{a, b}, nil) }, `Added 0 tracks to "solo" (2 duplicates skipped)`},
		{"create two duplicates", func() error { return PlaylistCreate("again", []string{a, a, a}, "", nil) }, `Created playlist "again" with 1 track (2 duplicates skipped)`},
		{"import duplicate", func() error { return PlaylistImport(dupList, "dup") }, `Imported 2 tracks into "dup"`},
		{"dedupe", func() error { return PlaylistDedupe("dup") }, `Removed 1 duplicate track from "dup"`},
		{"create to prune", func() error { return PlaylistCreate("prune", []string{gone}, "", nil) }, `Created playlist "prune" with 1 track`},
		{"doctor fix", func() error {
			if err := os.Remove(gone); err != nil {
				return err
			}
			return PlaylistDoctor("prune", true)
		}, `Pruned 1 missing track from "prune"`},
		{"create mixed", func() error { return PlaylistCreate("mixed", nil, "", nil) }, `Created empty playlist "mixed"`},
		{"add with directory", func() error { return PlaylistAdd("mixed", []string{a}, []string{album}) }, `Added 1 directory and 1 track to "mixed"`},
		{"enrich mixed", func() error { return PlaylistEnrich("mixed", "path") }, `Enriched 1 track in "mixed" (1 directory-sourced track left to its file)`},
	}
	for _, s := range steps {
		wantOutputLine(t, s.what, outputLines(t, s.what, s.fn), s.want)
	}

	// "again" holds exactly one track here.
	for _, e := range []struct {
		what string
		fn   func() error
	}{
		{"remove out of range", func() error { return PlaylistRemove("again", 5) }},
		{"bookmark out of range", func() error { return PlaylistBookmark("again", 5) }},
	} {
		err := e.fn()
		if want := "track index 5 out of range (playlist has 1 track)"; err == nil || err.Error() != want {
			t.Errorf("%s: error = %v, want %q", e.what, err, want)
		}
	}

	store := history.New()
	if err := store.Record(playlist.Track{Path: a, Title: "A"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	wantOutputLine(t, "history", outputLines(t, "history", func() error { return HistoryShow(0, false) }),
		"Recently Played (1 track)")
}
