// ddsonic: Local Music favorites (#324), ddsonic's own favorite tracks and
// albums of the local library, in local_favorites.toml. Apart from upstream's
// favorites.toml (Store, above), which keeps any track by its path for
// cliamp's playlists: this store keeps local catalog identities only, and
// albums as well as tracks.
//
// It follows the radio channel favorites' seam (external/radio): a snapshot
// in memory that readers use, toggles that apply this instance's intent to
// the file as it is now, under the file's lock, and whole-file atomic
// writes. Storage that cannot be read is never taken for no favorites: a
// toggle then fails and writes nothing. Nothing here touches music files.

package favorites

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/bjarneo/cliamp/internal/appdir"
	"github.com/bjarneo/cliamp/internal/fileutil"
	"github.com/bjarneo/cliamp/internal/tomlutil"
)

// LocalFile is the Local Music favorites' file in the config directory.
const LocalFile = "local_favorites.toml"

// LocalKind is what a Local Music favorite is: a track or an album.
type LocalKind string

const (
	LocalTrack LocalKind = "track"
	LocalAlbum LocalKind = "album"
)

// LocalItem is one Local Music favorite. ID is the local catalog's identity
// of it (catalog.Ref.ProviderID): a track's file path, an album's folder
// and title key. Title and Artist are what it showed when it was favorited,
// kept for display while the library does not have it.
type LocalItem struct {
	Kind   LocalKind
	ID     string
	Title  string
	Artist string
}

type localKey struct {
	kind LocalKind
	id   string
}

// Local holds the Local Music favorites. Its locks follow the channel
// favorites' order: mutate, then the file's lock, and mu only to read the
// intent and publish the result.
type Local struct {
	mutate sync.Mutex
	mu     sync.RWMutex
	items  []LocalItem
	set    map[localKey]struct{}
	err    error // the last read failed; nothing is known
	path   string
}

// LoadLocal reads the favorites from the config directory.
func LoadLocal() *Local {
	dir, err := appdir.Dir()
	if err != nil {
		return &Local{set: map[localKey]struct{}{}, err: fmt.Errorf("resolve config directory: %w", err)}
	}
	return LoadLocalAt(filepath.Join(dir, LocalFile))
}

// LoadLocalAt reads the favorites from path. A missing file is no
// favorites; one that cannot be read is remembered as an error.
func LoadLocalAt(path string) *Local {
	l := &Local{path: path, set: map[localKey]struct{}{}}
	l.items, l.err = loadLocal(path)
	l.set = localSet(l.items)
	return l
}

// Items returns the favorites of kind, in saved order (oldest first). If
// the favorites could not be read, it tries again and returns the error if
// they still cannot.
func (l *Local) Items(kind LocalKind) ([]LocalItem, error) {
	if err := l.retry(); err != nil {
		return nil, err
	}
	l.mu.RLock()
	defer l.mu.RUnlock()
	var out []LocalItem
	for _, it := range l.items {
		if it.Kind == kind {
			out = append(out, it)
		}
	}
	return out, nil
}

// retry rereads the file when the last read failed.
func (l *Local) retry() error {
	l.mu.RLock()
	failed := l.err
	l.mu.RUnlock()
	if failed == nil {
		return nil
	}
	if l.path == "" {
		return failed
	}
	l.mutate.Lock()
	defer l.mutate.Unlock()
	items, err := loadLocal(l.path)
	l.mu.Lock()
	defer l.mu.Unlock()
	if err != nil {
		l.err = err
		return err
	}
	l.items, l.set, l.err = items, localSet(items), nil
	return nil
}

// Contains reports whether the item of kind with id is a favorite, as this
// instance last read or saved them.
func (l *Local) Contains(kind LocalKind, id string) bool {
	l.mu.RLock()
	defer l.mu.RUnlock()
	_, ok := l.set[localKey{kind, id}]
	return ok
}

// Toggle applies the opposite of this instance's membership of item to the
// file as it is now, and returns whether item is now a favorite. An intent
// another ddsonic already applied writes nothing, and an existing entry
// keeps what it showed. It may wait for another ddsonic's save and for the
// disk: call it off the UI goroutine. A failed read or save changes
// nothing, in memory or on disk.
func (l *Local) Toggle(item LocalItem) (bool, error) {
	if item.ID == "" || (item.Kind != LocalTrack && item.Kind != LocalAlbum) {
		return false, errors.New("local favorite: no track or album")
	}
	l.mutate.Lock()
	defer l.mutate.Unlock()
	if l.path == "" {
		return false, l.err
	}
	favorite := !l.Contains(item.Kind, item.ID)
	unlock, err := fileutil.LockFile(l.path + ".lock")
	if err != nil {
		return false, fmt.Errorf("lock local favorites: %w", err)
	}
	defer func() { _ = unlock() }()

	items, err := loadLocal(l.path)
	if err != nil {
		return false, err
	}
	set := localSet(items)
	key := localKey{item.Kind, item.ID}
	if _, exists := set[key]; exists != favorite {
		if favorite {
			items = append(items, item)
			set[key] = struct{}{}
		} else {
			items = slices.DeleteFunc(items, func(x LocalItem) bool { return x.Kind == item.Kind && x.ID == item.ID })
			delete(set, key)
		}
		if err := saveLocal(l.path, items); err != nil {
			return false, fmt.Errorf("save local favorites: %w", err)
		}
	}
	l.mu.Lock()
	l.items, l.set, l.err = items, set, nil
	l.mu.Unlock()
	return favorite, nil
}

func localSet(items []LocalItem) map[localKey]struct{} {
	set := make(map[localKey]struct{}, len(items))
	for _, it := range items {
		set[localKey{it.Kind, it.ID}] = struct{}{}
	}
	return set
}

// loadLocal parses the file. An entry without an ID is skipped, a repeat
// keeps its first entry, and a missing title shows the ID's last part.
func loadLocal(path string) ([]LocalItem, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read local favorites: %w", err)
	}
	var items []LocalItem
	seen := map[localKey]struct{}{}
	tomlutil.ParseNamedSections(data, []string{string(LocalTrack), string(LocalAlbum)}, func(section string, kv map[string]string) {
		it := LocalItem{Kind: LocalKind(section), ID: kv["id"], Title: kv["title"], Artist: kv["artist"]}
		if it.ID == "" {
			return
		}
		key := localKey{it.Kind, it.ID}
		if _, dup := seen[key]; dup {
			return
		}
		seen[key] = struct{}{}
		if it.Title == "" {
			it.Title = localFallbackTitle(it)
		}
		items = append(items, it)
	})
	return items, nil
}

// localFallbackTitle is a track's file name, or an album's folder name.
func localFallbackTitle(it LocalItem) string {
	if it.Kind == LocalAlbum {
		folder, _, _ := strings.Cut(it.ID, "\x00")
		return filepath.Base(folder)
	}
	return filepath.Base(it.ID)
}

// saveLocal writes the whole file atomically, so a failed write never
// truncates the existing favorites. Values are Go-quoted, as the other
// ddsonic stores write them and tomlutil.Unquote reads them back.
func saveLocal(path string, items []LocalItem) error {
	var b strings.Builder
	for i, it := range items {
		if i > 0 {
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "[[%s]]\nid = %q\ntitle = %q\n", it.Kind, it.ID, it.Title)
		if it.Artist != "" {
			fmt.Fprintf(&b, "artist = %q\n", it.Artist)
		}
	}
	return fileutil.WriteFileAtomic(path, []byte(b.String()), 0o644)
}
