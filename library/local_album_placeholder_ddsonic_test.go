package library

// ddsonic (#350): a lone "-" album tag is a placeholder, not an album.
// Local → Albums leaves it out; its tracks stay where they are reached
// otherwise. Real catalog, real index, real tags in synthetic files.

import (
	"bytes"
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/catalog/sqlite"
	"github.com/bjarneo/cliamp/catalogsync"
	"github.com/bjarneo/cliamp/catalogsync/localsrc"
	"github.com/bjarneo/cliamp/favorites"
	"github.com/bjarneo/cliamp/playlist"
)

// flacTags is a FLAC head (metadata only) whose Vorbis comments are
// comments, as a tagger writes them.
func flacTags(comments ...string) []byte {
	var body bytes.Buffer
	binary.Write(&body, binary.LittleEndian, uint32(4))
	body.WriteString("test")
	binary.Write(&body, binary.LittleEndian, uint32(len(comments)))
	for _, c := range comments {
		binary.Write(&body, binary.LittleEndian, uint32(len(c)))
		body.WriteString(c)
	}
	n := body.Len()
	return append(append([]byte("fLaC"), 0x80|4, byte(n>>16), byte(n>>8), byte(n)), body.Bytes()...)
}

type placeholderHome struct {
	t     *testing.T
	music string
	db    string
	store *sqlite.Store
}

func newPlaceholderHome(t *testing.T) *placeholderHome {
	t.Helper()
	h := &placeholderHome{t: t, music: filepath.Join(t.TempDir(), "Music"), db: filepath.Join(t.TempDir(), "library.db")}
	h.open()
	return h
}

func (h *placeholderHome) open() {
	h.t.Helper()
	store, err := sqlite.Open(context.Background(), h.db)
	if err != nil {
		h.t.Fatal(err)
	}
	h.t.Cleanup(func() { store.Close() })
	h.store = store
}

// tag writes rel with comments, newer than any earlier write.
func (h *placeholderHome) tag(rel string, comments ...string) string {
	h.t.Helper()
	path := filepath.Join(h.music, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		h.t.Fatal(err)
	}
	if err := os.WriteFile(path, flacTags(comments...), 0o644); err != nil {
		h.t.Fatal(err)
	}
	time.Sleep(3 * time.Millisecond)
	return path
}

func (h *placeholderHome) index() {
	h.t.Helper()
	if err := catalogsync.New(h.store, nil, localsrc.New(h.music, h.store)).Sync(context.Background(), catalog.Local); err != nil {
		h.t.Fatal(err)
	}
}

func (h *placeholderHome) local() Level { return LocalCatalog(h.store, nil, h.music, nil) }

// albumTitles are Local → Albums' row titles, sorted.
func (h *placeholderHome) albumTitles() []string {
	h.t.Helper()
	got := titles(load(h.t, child(h.t, h.local(), "Albums")))
	slices.Sort(got)
	return got
}

// reachablePaths are the tracks reachable under l's rows, each row opened in turn
// down to its tracks.
func reachablePaths(t *testing.T, l Level) []string {
	t.Helper()
	var out []string
	for _, e := range load(t, l) {
		switch {
		case e.Track != nil:
			out = append(out, e.Track.Path)
		case e.Open != nil:
			out = append(out, reachablePaths(t, e.Open)...)
		}
	}
	return out
}

func TestLocalAlbumsLeaveOutPlaceholderAlbums(t *testing.T) {
	h := newPlaceholderHome(t)
	h.tag("Artist One/Blue Train/01.flac", "TITLE=Blue Train", "ARTIST=Artist One", "ALBUM=Blue Train", "TRACKNUMBER=1", "GENRE=Jazz")
	h.tag("Artist One/Blue Train/02.flac", "TITLE=Moment's Notice", "ARTIST=Artist One", "ALBUM=Blue Train", "TRACKNUMBER=2", "GENRE=Jazz")
	h.tag("Comp/01.flac", "TITLE=First", "ARTIST=Artist One", "ALBUM=Mix", "TRACKNUMBER=1")
	h.tag("Comp/02.flac", "TITLE=Second", "ARTIST=Artist Two", "ALBUM=Mix", "TRACKNUMBER=2")
	h.tag("Artist Two/Single/01.flac", "TITLE=Only Song", "ARTIST=Artist Two", "ALBUM=Only One")
	h.tag("Punct/01.flac", "TITLE=Double", "ARTIST=Artist Two", "ALBUM=--")
	h.tag("Punct/02.flac", "TITLE=Em", "ARTIST=Artist Two", "ALBUM=—")
	h.tag("Punct/03.flac", "TITLE=Hyphenated", "ARTIST=Artist Two", "ALBUM=-1-")
	dash := h.tag("Loose/dash.flac", "TITLE=Dashed", "ARTIST=Artist One", "ALBUM=-", "GENRE=Ambient")
	spaced := h.tag("Loose/spaced.flac", "TITLE=Spaced Dash", "ARTIST=Artist Two", "ALBUM= - ", "GENRE=Ambient")
	h.tag("Untagged/absent.flac", "TITLE=Absent", "ARTIST=Artist One")
	h.tag("Untagged/empty.flac", "TITLE=Empty", "ARTIST=Artist One", "ALBUM=")
	h.tag("Untagged/blank.flac", "TITLE=Blank", "ARTIST=Artist One", "ALBUM=   ")
	before, err := os.ReadFile(dash)
	if err != nil {
		t.Fatal(err)
	}
	h.index()

	// Absent, empty and blank albums are one album named by their folder,
	// as before; the dashes are no album; every real title stays.
	want := []string{"--", "-1-", "Blue Train", "Mix", "Only One", "Untagged", "—"}
	slices.Sort(want)
	if got := h.albumTitles(); !slices.Equal(got, want) {
		t.Fatalf("Albums = %q, want %q", got, want)
	}
	albums := load(t, child(t, h.local(), "Albums"))
	for _, e := range albums {
		if e.Title == "Mix" && e.Detail != "Various Artists" {
			t.Errorf("Mix credit = %q", e.Detail)
		}
	}
	if got := reachablePaths(t, child(t, child(t, h.local(), "Albums"), "Blue Train")); len(got) != 2 || filepath.Base(got[0]) != "01.flac" {
		t.Errorf("Blue Train plays %q", got)
	}

	// The dashed tracks stay under their artists and genre, and play.
	for artist, track := range map[string]string{"Artist One": dash, "Artist Two": spaced} {
		got := reachablePaths(t, child(t, child(t, h.local(), "Artists"), artist))
		if !slices.Contains(got, track) {
			t.Errorf("%s reaches %q, without the dashed track", artist, got)
		}
	}
	if got := reachablePaths(t, child(t, localGenresLevel(t, h.local()), "Ambient")); !slices.Contains(got, dash) || !slices.Contains(got, spaced) {
		t.Errorf("Ambient reaches %q", got)
	}

	// Search finds them, and plays from them.
	search := child(t, Root(Sources{Local: &fakeProvider{name: "Local"}, MusicDir: h.music, Catalog: h.store}), "Search")
	var found *Entry
	for _, e := range searchFor(t, search, "Dashed") {
		if e.Track != nil && e.Track.Path == dash {
			found = &e
		}
	}
	if found == nil || found.PlayFrom == nil {
		t.Fatalf("search for Dashed = %+v", found)
	}
	if queue, i := playFrom(t, *found); i < 0 || i >= len(queue) || queue[i] != "Dashed" {
		t.Errorf("Dashed plays %q from %d", queue, i)
	}

	// The file is as it was, and its tag still reads "-".
	if after, _ := os.ReadFile(dash); !bytes.Equal(before, after) {
		t.Error("indexing changed the file")
	}
	if got := playlist.TrackFromPath(dash).Album; got != "-" {
		t.Errorf("dash.flac album reads %q", got)
	}
}

// An index already holding a placeholder album, reopened and refreshed,
// still leaves it out; a retag moves a track in or out of Albums.
func TestLocalAlbumsPlaceholderAcrossRefresh(t *testing.T) {
	h := newPlaceholderHome(t)
	h.tag("Real/01.flac", "TITLE=Kept", "ARTIST=Artist One", "ALBUM=Real")
	h.tag("Loose/dash.flac", "TITLE=Dashed", "ARTIST=Artist One", "ALBUM=-")
	h.index()
	h.store.Close()

	h.open() // the persisted catalog, regrouped from stored tags
	h.index()
	if got := h.albumTitles(); !slices.Equal(got, []string{"Real"}) {
		t.Fatalf("Albums after reopening = %q", got)
	}

	h.tag("Loose/dash.flac", "TITLE=Dashed", "ARTIST=Artist One", "ALBUM=Found Later")
	h.tag("Real/01.flac", "TITLE=Kept", "ARTIST=Artist One", "ALBUM=-")
	h.index()
	if got := h.albumTitles(); !slices.Equal(got, []string{"Found Later"}) {
		t.Errorf("Albums after retagging = %q", got)
	}
}

// Music whose only albums are placeholders is not "No music found".
func TestLocalAlbumsOnlyPlaceholdersIsNotEmptyLibrary(t *testing.T) {
	h := newPlaceholderHome(t)
	h.tag("Loose/dash.flac", "TITLE=Dashed", "ARTIST=Artist One", "ALBUM=-")
	h.index()
	if got := h.albumTitles(); len(got) != 0 {
		t.Errorf("Albums = %q, want none listed", got)
	}
	if got := titles(load(t, child(t, child(t, h.local(), "Artists"), "Artist One"))); !slices.Equal(got, []string{"-"}) {
		t.Errorf("Artist One = %q", got)
	}
}

// surpriseMe opens Surprise Me's row of local and returns what it drew.
func surpriseMe(t *testing.T, local Level, row string) []string {
	t.Helper()
	return titles(load(t, child(t, child(t, child(t, local, "Discover"), "Surprise Me"), row)))
}

// Random Album draws a row Albums has: never a placeholder, however many
// there are, and an album that is one stays drawable from favorites.
func TestRandomAlbumLeavesOutPlaceholderAlbums(t *testing.T) {
	h := newPlaceholderHome(t)
	h.tag("Real/01.flac", "TITLE=Kept", "ARTIST=Artist One", "ALBUM=Real")
	for _, dir := range []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l"} {
		h.tag(dir+"/01.flac", "TITLE=Loose "+dir, "ARTIST=Artist One", "ALBUM=-")
	}
	h.index()
	for range 40 {
		if got := surpriseMe(t, h.local(), "Random Album"); !slices.Equal(got, []string{"Real"}) {
			t.Fatalf("Random Album = %q, want Real", got)
		}
	}

	favs := favorites.LoadLocalAt(filepath.Join(t.TempDir(), favorites.LocalFile))
	dash := filepath.Join(h.music, "a") + "\x00-"
	if _, err := favs.Toggle(favorites.LocalItem{Kind: favorites.LocalAlbum, ID: dash, Title: "-"}); err != nil {
		t.Fatal(err)
	}
	if got := surpriseMe(t, LocalCatalog(h.store, nil, h.music, favs), "Random Favorite Album"); !slices.Equal(got, []string{"-"}) {
		t.Errorf("Random Favorite Album = %q, want the favorite", got)
	}
}

// Music whose only albums are placeholders: Random Album draws none, as
// Albums lists none, and does not say there is no music.
func TestRandomAlbumOnlyPlaceholders(t *testing.T) {
	h := newPlaceholderHome(t)
	h.tag("a/01.flac", "TITLE=Loose a", "ARTIST=Artist One", "ALBUM=-")
	h.tag("b/01.flac", "TITLE=Loose b", "ARTIST=Artist One", "ALBUM=-")
	h.index()
	if got := surpriseMe(t, h.local(), "Random Album"); len(got) != 0 {
		t.Errorf("Random Album = %q, want none drawn", got)
	}
	if got := surpriseMe(t, h.local(), "Random Track"); len(got) != 1 || got[0] == "" {
		t.Errorf("Random Track = %q, want a track", got)
	}
}

// Characterizes the existing folder fallback (localsrc, M2.6) that #350
// leaves as it is: an untagged file's album is named by its folder. The
// catalog keeps the group's title, not the file's tag, so once indexed an
// untagged file and one tagged with its folder's name read back alike;
// reopening and refreshing keeps every album's identity.
func TestLocalFolderFallbackAcrossRefresh(t *testing.T) {
	h := newPlaceholderHome(t)
	h.tag("Artist One/Blue Train/01.flac", "TITLE=Blue Train", "ARTIST=Artist One", "ALBUM=Blue Train")
	untagged := h.tag("Holding/01.flac", "TITLE=Absent", "ARTIST=Artist One")
	named := h.tag("Holding/02.flac", "TITLE=Named", "ARTIST=Artist One", "ALBUM=Holding")
	h.index()
	ids := func() map[string]string {
		out := map[string]string{}
		for _, e := range load(t, child(t, h.local(), "Albums")) {
			out[e.Title] = e.ID
		}
		return out
	}
	before := ids()
	if len(before) != 2 || before["Blue Train"] == "" || before["Holding"] == "" {
		t.Fatalf("Albums = %v, want Blue Train and Holding", before)
	}
	h.store.Close()
	h.open()
	h.index()
	if after := ids(); after["Blue Train"] != before["Blue Train"] || after["Holding"] != before["Holding"] || len(after) != 2 {
		t.Errorf("album IDs after reopening = %v, were %v", after, before)
	}

	tracks, _, err := h.store.AlbumTracksByRef(context.Background(), catalog.Ref{Provider: catalog.Local, ProviderID: filepath.Join(h.music, "Holding") + "\x00holding"})
	if err != nil {
		t.Fatal(err)
	}
	if len(tracks) != 2 || tracks[0].AlbumTitle != "Holding" || tracks[1].AlbumTitle != "Holding" {
		t.Errorf("Holding's tracks = %+v, want both read back as Holding", tracks)
	}
	if got := playlist.TrackFromPath(untagged).Album; got != "" {
		t.Errorf("untagged file reads album %q", got)
	}
	if got := playlist.TrackFromPath(named).Album; got != "Holding" {
		t.Errorf("tagged file reads album %q", got)
	}
}
