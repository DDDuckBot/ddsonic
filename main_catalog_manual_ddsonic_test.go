package main

// ddsonic: a manual-only source ([spotify] refresh = "off", #318) syncs only
// when the user asks: not at startup, whatever its stored status, with no
// background work of its own and no automatic retry.

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/catalog/sqlite"
)

func manualRuntime(t *testing.T, src *flakySource, w worker, history func(*sqlite.Store)) *catalogRuntime {
	t.Helper()
	store, err := sqlite.Open(context.Background(), filepath.Join(t.TempDir(), "library.db"))
	if err != nil {
		t.Fatal(err)
	}
	if history != nil {
		history(store)
	}
	rt := &catalogRuntime{store: store, providers: map[string]*providerSync{},
		retryMin: 5 * time.Millisecond, retryMax: 10 * time.Millisecond}
	rt.ctx, rt.cancel = context.WithCancel(context.Background())
	rt.setSources(source{Source: src, manual: true, worker: w})
	t.Cleanup(func() { rt.close(); store.Close() })
	return rt
}

func TestManualOnlySourceIsNotSyncedAtStartup(t *testing.T) {
	ctx := context.Background()
	for _, tt := range []struct {
		name    string
		history func(*sqlite.Store)
	}{
		{"never synced", nil},
		{"last sync failed", func(s *sqlite.Store) {
			if err := s.RecordSyncFailure(ctx, catalog.Spotify, "albums", errors.New("offline")); err != nil {
				t.Fatal(err)
			}
		}},
		{"synced long ago", func(s *sqlite.Store) {
			if err := s.RecordSyncSuccess(ctx, catalog.Spotify, "albums"); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := &flakySource{done: make(chan struct{})}
			w := &countingWorker{}
			rt := manualRuntime(t, src, w, tt.history)
			ps := rt.providers[catalog.Spotify]
			if ps == nil || ps.stale {
				t.Fatalf("manual Spotify = %+v, want not synced at startup", ps)
			}
			rt.startSyncs()
			rt.mu.Lock()
			started := ps.stopWork != nil
			rt.mu.Unlock()
			if started {
				t.Error("startup ran the manual source's background work")
			}
			rt.close()
			if n := w.runs.Load(); n != 0 {
				t.Errorf("background work ran %d times", n)
			}
			src.mu.Lock()
			defer src.mu.Unlock()
			if src.syncs != 0 {
				t.Errorf("synced %d times at startup", src.syncs)
			}
		})
	}
}

// A failed sync of a manual-only source arms no retry: the next one is the
// user's.
func TestManualOnlySourceDoesNotRetry(t *testing.T) {
	rt := manualRuntime(t, &flakySource{done: make(chan struct{})}, nil, nil)
	if got := rt.scheduleRetry(catalog.Spotify, errDown); got != 0 {
		t.Errorf("retry in %v, want none", got)
	}
	rt.mu.Lock()
	defer rt.mu.Unlock()
	if ps := rt.providers[catalog.Spotify]; ps.retry != nil {
		t.Error("a retry is armed")
	}
}

// r still syncs a manual-only source, once even when it fails.
func TestManualOnlySourceSyncsWhenAsked(t *testing.T) {
	src := &flakySource{fails: 1, done: make(chan struct{})}
	rt := manualRuntime(t, src, nil, nil)
	syncs := func() int {
		src.mu.Lock()
		defer src.mu.Unlock()
		return src.syncs
	}
	idle := func() bool {
		rt.mu.Lock()
		defer rt.mu.Unlock()
		return !rt.providers[catalog.Spotify].running
	}
	rt.refresh(catalog.Spotify)
	deadline := time.Now().Add(5 * time.Second)
	for syncs() < 1 || !idle() {
		if time.Now().After(deadline) {
			t.Fatal("r did not sync")
		}
		time.Sleep(time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond) // ten times the retry ceiling
	if n := syncs(); n != 1 {
		t.Fatalf("synced %d times after one r that failed, want 1", n)
	}
	rt.refresh(catalog.Spotify)
	select {
	case <-src.done:
	case <-time.After(5 * time.Second):
		t.Fatal("a second r did not sync")
	}
}
