package model

// ddsonic (#326): Local → Discover → Surprise Me through the library's own
// keys over the real index of a synthetic music folder. Opening a row
// shows what it drew and leaves playback and the queue alone; Enter plays
// it; Back and the row again draw afresh ("Go Fish").

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/catalog/sqlite"
	"github.com/bjarneo/cliamp/catalogsync"
	"github.com/bjarneo/cliamp/catalogsync/localsrc"
	"github.com/bjarneo/cliamp/library"
)

func TestLocalSurpriseMeDrawsWithoutPlaying(t *testing.T) {
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "Music")
	for _, rel := range []string{"A/Alpha/01 a.mp3", "A/Alpha/02 b.mp3", "B/Beta/01 c.mp3", "C/Gamma/01 d.mp3", "D/Delta/01 e.mp3"} {
		path := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(rel), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	if err := catalogsync.New(store, nil, localsrc.New(dir, store)).Sync(ctx, catalog.Local); err != nil {
		t.Fatal(err)
	}
	m := sized(newLibraryModel(library.Menu("Music", library.Entry{Title: "Local", Open: library.LocalCatalog(store, nil, dir, nil)})), 100, 30)
	eng := m.player.(*playbackFakeEngine)
	for _, row := range []string{"Local", "Discover", "Surprise Me", "Random Track"} {
		m = openRow(t, m, row)
	}
	rows := m.libTop().entries
	if len(rows) != 1 || rows[0].Track == nil {
		t.Fatalf("Random Track shows %+v, want one track", rows)
	}
	if len(eng.playCalls) != 0 || m.playlist.Len() != 0 {
		t.Fatalf("drawing a track played %q, queued %d", eng.playCalls, m.playlist.Len())
	}
	m = pressAll(t, m, "enter")
	if len(eng.playCalls) != 1 || eng.playCalls[0] != rows[0].Track.Path || m.playlist.Len() != 1 {
		t.Fatalf("Enter on %q played %q, queued %d", rows[0].Track.Path, eng.playCalls, m.playlist.Len())
	}

	drawn := map[string]bool{rows[0].Track.Path: true}
	for range 30 {
		m = openRow(t, pressAll(t, m, "esc"), "Random Track")
		drawn[m.libTop().entries[0].Track.Path] = true
	}
	if len(drawn) < 2 {
		t.Errorf("30 draws all drew %q", rows[0].Track.Path)
	}
	if len(eng.playCalls) != 1 || m.playlist.Len() != 1 {
		t.Errorf("drawing again played %q, queued %d", eng.playCalls, m.playlist.Len())
	}

	// A drawn album opens on Enter, its tracks in order, and plays
	// nothing until a track's Enter.
	m = openRow(t, pressAll(t, m, "esc"), "Random Album")
	album := m.libTop().entries[0]
	if album.Open == nil || album.Track != nil {
		t.Fatalf("Random Album shows %+v, want one album", album)
	}
	m = pressAll(t, m, "enter")
	if top := m.libTop(); top.level.Title() != album.Title || len(eng.playCalls) != 1 || m.playlist.Len() != 1 {
		t.Fatalf("Enter on album %q opened %q, played %q", album.Title, top.level.Title(), eng.playCalls)
	}
	m = pressAll(t, m, "enter")
	if len(eng.playCalls) != 2 || m.playlist.Len() != len(m.libTop().entries) {
		t.Errorf("Enter on the album's first track played %q, queued %d of %d", eng.playCalls, m.playlist.Len(), len(m.libTop().entries))
	}
}
