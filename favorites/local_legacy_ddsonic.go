// ddsonic: the inherited favorites.toml's Local tracks in Local Music
// favorites (#324). Local → Favorites retires the virtual Favorites
// playlist, which listed favorites.toml: any track by its path, a stream's
// URL or a provider's track as well as a local file. The entries that are
// tracks of the local library are added to local_favorites.toml once each,
// and recorded as added in local_favorites_imported.toml, so a later
// startup neither adds one again nor brings back one the listener removed.
// favorites.toml itself is only read: every entry stays there, those that
// are not Local tracks too. An entry the library does not have now is
// neither added nor recorded, so it is tried again at the next startup.

package favorites

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/bjarneo/cliamp/internal/fileutil"
	"github.com/bjarneo/cliamp/internal/tomlutil"
)

// LegacyImportedFile records the favorites.toml entries already added to
// the Local Music favorites, by path.
const LegacyImportedFile = "local_favorites_imported.toml"

// LegacyImport says what ImportLegacy did with favorites.toml's entries.
type LegacyImport struct {
	// Added are the Local tracks it added to the favorites.
	Added int
	// Present are the Local tracks it found already favorites.
	Present int
	// Unmapped are the entries it could not take for a Local track now:
	// another source's, or a file the library does not have. They stay in
	// favorites.toml alone.
	Unmapped int
}

// ImportLegacy adds legacy's entries that find says are Local tracks to l,
// before the favorites l has, oldest first as legacy has them newest first,
// and records them at recorded. find gets the absolute paths not recorded
// yet and returns the favorite of each it knows as a Local track, by path.
// It reads legacy without writing it. A read or save that fails changes
// nothing more: nothing is recorded that is not in the favorites.
func (l *Local) ImportLegacy(legacy *Store, recorded string, find func(paths []string) (map[string]LocalItem, error)) (LegacyImport, error) {
	var res LegacyImport
	if legacy == nil || l.path == "" {
		return res, nil
	}
	tracks, err := legacy.Tracks()
	if err != nil {
		return res, err
	}
	unlock, err := fileutil.LockFile(recorded + ".lock")
	if err != nil {
		return res, fmt.Errorf("lock %s: %w", LegacyImportedFile, err)
	}
	defer func() { _ = unlock() }()
	done, err := loadLegacyImported(recorded)
	if err != nil {
		return res, err
	}

	var paths []string
	seen := map[string]bool{}
	for _, t := range tracks {
		p := t.Path
		if done[p] || seen[p] {
			continue
		}
		seen[p] = true
		if filepath.IsAbs(p) && !t.Stream {
			paths = append(paths, p)
		} else {
			res.Unmapped++
		}
	}
	if len(paths) == 0 {
		return res, nil
	}
	found, err := find(paths)
	if err != nil {
		return res, err
	}
	var mapped []LocalItem // oldest first
	for i := len(paths) - 1; i >= 0; i-- {
		it, ok := found[paths[i]]
		if !ok || it.Kind != LocalTrack || it.ID == "" {
			res.Unmapped++
			continue
		}
		mapped = append(mapped, it)
	}
	if len(mapped) == 0 {
		return res, nil
	}

	if err := l.prepend(mapped, &res); err != nil {
		return LegacyImport{}, err
	}
	for i := range paths {
		if _, ok := found[paths[i]]; ok {
			done[paths[i]] = true
		}
	}
	if err := saveLegacyImported(recorded, done); err != nil {
		return res, fmt.Errorf("save %s: %w", LegacyImportedFile, err)
	}
	return res, nil
}

// prepend adds the items l does not have before its favorites, under the
// file's lock, as Toggle does.
func (l *Local) prepend(items []LocalItem, res *LegacyImport) error {
	l.mutate.Lock()
	defer l.mutate.Unlock()
	unlock, err := fileutil.LockFile(l.path + ".lock")
	if err != nil {
		return fmt.Errorf("lock local favorites: %w", err)
	}
	defer func() { _ = unlock() }()
	current, err := loadLocal(l.path)
	if err != nil {
		return err
	}
	set := localSet(current)
	var added []LocalItem
	for _, it := range items {
		key := localKey{it.Kind, it.ID}
		if _, ok := set[key]; ok {
			res.Present++
			continue
		}
		set[key] = struct{}{}
		added = append(added, it)
	}
	if len(added) > 0 {
		current = slices.Concat(added, current)
		if err := saveLocal(l.path, current); err != nil {
			return fmt.Errorf("save local favorites: %w", err)
		}
	}
	res.Added = len(added)
	l.mu.Lock()
	l.items, l.set, l.err = current, set, nil
	l.mu.Unlock()
	return nil
}

func loadLegacyImported(path string) (map[string]bool, error) {
	done := map[string]bool{}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return done, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", LegacyImportedFile, err)
	}
	tomlutil.ParseNamedSections(data, []string{"imported"}, func(_ string, kv map[string]string) {
		if p := kv["path"]; p != "" {
			done[p] = true
		}
	})
	return done, nil
}

func saveLegacyImported(path string, done map[string]bool) error {
	paths := make([]string, 0, len(done))
	for p := range done {
		paths = append(paths, p)
	}
	slices.Sort(paths)
	var b strings.Builder
	b.WriteString("# favorites.toml entries already added to local_favorites.toml, never added again.\n")
	for _, p := range paths {
		fmt.Fprintf(&b, "\n[[imported]]\npath = %q\n", p)
	}
	return fileutil.WriteFileAtomic(path, []byte(b.String()), 0o644)
}
