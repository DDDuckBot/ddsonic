package harness

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/catalog/sqlite"
)

// RepoRoot is the repository the harness runs from: the nearest directory
// above the working directory that holds go.mod.
func RepoRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("no go.mod above the working directory")
		}
		dir = parent
	}
}

// Track is the tags of a generated music file.
type Track struct {
	Title, Artist, Album, Genre string
	Number                      int
}

// WriteTrack writes a playable, tagged MP3 at path under the music folder:
// the repository's generated two-second tone, repeated to last about
// seconds, behind an ID3v2.4 tag. Nothing but the Go standard library
// touches the file, so no encoder's version can change it.
func (e *Env) WriteTrack(rel string, tr Track, seconds int) string {
	e.t.Helper()
	root, err := RepoRoot()
	if err != nil {
		e.t.Fatal(err)
	}
	tone, err := os.ReadFile(filepath.Join(root, "player", "testdata", "tone-440hz.mp3"))
	if err != nil {
		e.t.Fatal(err)
	}
	var frames bytes.Buffer
	for name, value := range map[string]string{
		"TIT2": tr.Title, "TPE1": tr.Artist, "TALB": tr.Album, "TCON": tr.Genre, "TRCK": strconv.Itoa(tr.Number),
	} {
		if value == "" || value == "0" {
			continue
		}
		body := append([]byte{3}, value...) // 3: UTF-8
		frames.WriteString(name)
		frames.Write(syncsafe(len(body)))
		frames.Write([]byte{0, 0})
		frames.Write(body)
	}
	var file bytes.Buffer
	file.WriteString("ID3")
	file.Write([]byte{4, 0, 0})
	file.Write(syncsafe(frames.Len()))
	file.Write(frames.Bytes())
	for range max(1, seconds/2) {
		file.Write(tone)
	}
	path := filepath.Join(e.Music, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(path, file.Bytes(), 0o600); err != nil {
		e.t.Fatal(err)
	}
	return path
}

// syncsafe encodes n as ID3v2's four 7-bit bytes.
func syncsafe(n int) []byte {
	return []byte{byte(n >> 21 & 0x7f), byte(n >> 14 & 0x7f), byte(n >> 7 & 0x7f), byte(n & 0x7f)}
}

// Lines returns s's non-empty lines, trimmed.
func Lines(s string) []string {
	var lines []string
	for line := range strings.SplitSeq(s, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

// Catalog opens a copy of the player's catalog as it is now, for reading: a
// second source for what the screen shows, and the only one for identity
// (catalog IDs) and for when each collection last synced. It is a copy, so
// reading it cannot disturb the running player.
func (e *Env) Catalog() *sqlite.Store {
	e.t.Helper()
	var store *sqlite.Store
	var lastErr error
	// The files are copied while the player may be writing them; a torn
	// copy fails to open and is taken again.
	for range 20 {
		dir, err := os.MkdirTemp(e.Base, "cat")
		if err != nil {
			e.t.Fatal(err)
		}
		for _, suffix := range []string{"", "-wal"} {
			data, err := os.ReadFile(filepath.Join(e.Data, "library.db"+suffix))
			if err != nil {
				continue
			}
			if err := os.WriteFile(filepath.Join(dir, "library.db"+suffix), data, 0o600); err != nil {
				e.t.Fatal(err)
			}
		}
		if store, lastErr = sqlite.Open(context.Background(), filepath.Join(dir, "library.db")); lastErr == nil {
			e.t.Cleanup(func() { _ = store.Close() })
			return store
		}
		time.Sleep(pollEvery)
	}
	e.fail("cannot read the player's catalog: %v", lastErr)
	return nil
}

// SyncedAt is when every one of provider's collections last synced
// successfully (the oldest of them), or the zero time when one never has or
// the last attempt of one failed.
func (e *Env) SyncedAt(provider string) time.Time {
	e.t.Helper()
	status, err := e.Catalog().SyncStatus(context.Background(), provider)
	if err != nil || len(status) == 0 {
		return time.Time{}
	}
	oldest := status[0].LastSuccess
	for _, c := range status {
		if c.LastError != "" || c.LastSuccess.IsZero() {
			return time.Time{}
		}
		if c.LastSuccess.Before(oldest) {
			oldest = c.LastSuccess
		}
	}
	return oldest
}

// Status is provider's sync status per collection, from the catalog.
func (e *Env) Status(provider string) []catalog.CollectionStatus {
	e.t.Helper()
	status, err := e.Catalog().SyncStatus(context.Background(), provider)
	if err != nil {
		e.fail("sync status of %s: %v", provider, err)
	}
	return status
}

// WaitSynced waits until every collection of provider has synced
// successfully after the given time, and returns the new time. It is the
// completion point a negative assertion needs: "the row is absent" means
// something only once the sync that could have added it is known to be done.
func (e *Env) WaitSynced(provider string, after time.Time) time.Time {
	e.t.Helper()
	var at time.Time
	e.WaitFor(provider+" to finish a sync", func() bool {
		at = e.SyncedAt(provider)
		return at.After(after)
	})
	return at
}

// WaitSyncFailed waits until a collection of provider records a failed
// attempt made after the given time, and returns the error it stored.
func (e *Env) WaitSyncFailed(provider string, after time.Time) string {
	e.t.Helper()
	var msg string
	e.WaitFor(provider+" to record a failed sync", func() bool {
		for _, c := range e.Status(provider) {
			if c.LastError != "" && c.LastAttempt.After(after) {
				msg = c.LastError
				return true
			}
		}
		return false
	})
	return msg
}
