//go:build unix

package main

// ddsonic (#302, Lean Duck): the inactive podcast directory is not built at
// startup. supportedOnly dropped it from every list the player shows, but
// main still constructed it, and its constructor read
// podcast_subscriptions.json and podcast_progress.json from the config
// directory and registered a progress flush on exit. A start now leaves
// both files alone: not opened, not written, and kept as they are.

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/config"
	"github.com/bjarneo/cliamp/internal/ytretired"
)

// podcastFiles are the files the podcast provider keeps in the config
// directory.
var podcastFiles = []string{"podcast_subscriptions.json", "podcast_progress.json"}

// startThroughProviders runs the real startup with the retired "search"
// word, which run refuses right after it has built the providers: every
// provider construction happens, and nothing past it (no terminal, no
// player loop).
func startThroughProviders() error {
	return run(config.Overrides{}, []string{"search"}, false, false, soundStart{})
}

func requireRefusedSearch(t *testing.T, err error) {
	t.Helper()
	if !errors.Is(err, ytretired.ErrRetired) {
		t.Fatalf("run = %v, want the retired search refused after the providers are built", err)
	}
}

// Each podcast file is a FIFO, so a startup that opens it for reading is
// seen: its open blocks until a writer appears, and only then does a
// non-blocking open for writing succeed. The watcher answers such a reader
// with an empty write end so the start can go on and the test reports it
// instead of hanging.
func TestStartupDoesNotOpenPodcastFiles(t *testing.T) {
	net := refuseNetwork(t)
	dir := shortConfigDir(t)
	for _, name := range podcastFiles {
		if err := syscall.Mkfifo(filepath.Join(dir, name), 0o600); err != nil {
			t.Skipf("mkfifo: %v", err)
		}
	}

	done := make(chan struct{})
	var mu sync.Mutex
	opened := map[string]bool{}
	var watch sync.WaitGroup
	watch.Go(func() {
		for {
			for _, name := range podcastFiles {
				f, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|syscall.O_NONBLOCK, 0)
				if err == nil { // a reader holds it open
					mu.Lock()
					opened[name] = true
					mu.Unlock()
					_ = f.Close()
				}
			}
			select {
			case <-done:
				return
			case <-time.After(2 * time.Millisecond):
			}
		}
	})
	finished := make(chan error, 1)
	go func() { finished <- startThroughProviders() }()
	select {
	case err := <-finished:
		close(done)
		watch.Wait()
		requireRefusedSearch(t, err)
	case <-time.After(30 * time.Second):
		t.Fatal("startup did not return within 30s")
	}

	for _, name := range podcastFiles {
		if opened[name] {
			t.Errorf("startup opened %s", name)
		}
		info, err := os.Lstat(filepath.Join(dir, name))
		if err != nil || info.Mode()&os.ModeNamedPipe == 0 {
			t.Errorf("%s was replaced: %v %v", name, info, err)
		}
	}
	if n := net.count(); n != 0 {
		t.Errorf("%d requests", n)
	}
}

// Historical podcast files, readable and well formed, are kept byte for
// byte with their times and permissions.
func TestStartupKeepsHistoricalPodcastFiles(t *testing.T) {
	refuseNetwork(t)
	dir := shortConfigDir(t)
	contents := map[string][]byte{
		"podcast_subscriptions.json": []byte(`[{"feedUrl":"https://podcast.invalid/feed.xml","title":"Synthetic Show"}]` + "\n"),
		"podcast_progress.json":      []byte(`{"version":2,"episodes":{"https://podcast.invalid/ep1.mp3":{"position":42}},"aliases":{}}` + "\n"),
	}
	past := time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)
	before := map[string]os.FileInfo{}
	for name, data := range contents {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, past, past); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		before[name] = info
	}

	requireRefusedSearch(t, startThroughProviders())

	for name, data := range contents {
		path := filepath.Join(dir, name)
		got, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(got, data) {
			t.Errorf("%s now holds %q (%v)", name, got, err)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if !info.ModTime().Equal(before[name].ModTime()) || info.Mode() != before[name].Mode() {
			t.Errorf("%s changed: %v %v, was %v %v", name, info.ModTime(), info.Mode(), before[name].ModTime(), before[name].Mode())
		}
	}
	matches, _ := filepath.Glob(filepath.Join(dir, "podcast_*"))
	if len(matches) != len(contents) {
		t.Errorf("podcast files after startup: %q", matches)
	}
}
