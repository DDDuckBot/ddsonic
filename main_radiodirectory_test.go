package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/catalog"
	"github.com/bjarneo/cliamp/config"
	"github.com/bjarneo/cliamp/external/radio"
	"github.com/bjarneo/cliamp/external/radio/directory"
	"github.com/bjarneo/cliamp/internal/appdir"
	"github.com/bjarneo/cliamp/ui/model"
)

// fakeDirectorySync counts what the runtime asks of the directory's
// synchronizer; it never makes a request.
type fakeDirectorySync struct {
	mu                       sync.Mutex
	starts, requests, closes int
}

func (f *fakeDirectorySync) Start()   { f.mu.Lock(); f.starts++; f.mu.Unlock() }
func (f *fakeDirectorySync) Request() { f.mu.Lock(); f.requests++; f.mu.Unlock() }
func (f *fakeDirectorySync) Close()   { f.mu.Lock(); f.closes++; f.mu.Unlock() }

func (f *fakeDirectorySync) SetPeriod(time.Duration) {}

func (f *fakeDirectorySync) counts() (int, int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.starts, f.requests, f.closes
}

// r asks the directory for one refresh wherever it covers radio: every
// source's r once, and none from another source's r.
func TestRefreshRequestsTheRadioDirectoryOnce(t *testing.T) {
	for _, tt := range []struct {
		provider string
		want     int
	}{
		{"", 1},
		{catalog.Radio, 1},
		{radioDirectoryProvider, 1},
		{catalog.Spotify, 0},
		{catalog.Local, 0},
	} {
		fake := &fakeDirectorySync{}
		// No engine: the catalog's own syncs are no-ops here.
		rt := &catalogRuntime{dir: fake, providers: map[string]*providerSync{
			catalog.Radio: {quiet: true}, catalog.Local: {}, catalog.Spotify: {},
		}}
		rt.refresh(tt.provider)
		if _, got, _ := fake.counts(); got != tt.want {
			t.Errorf("refresh(%q) requested the directory %d times, want %d", tt.provider, got, tt.want)
		}
	}
}

// The directory runs, shows its status and stops with the runtime, also
// when the catalog itself could not open.
func TestRadioDirectoryLifecycleWithoutCatalog(t *testing.T) {
	fake := &fakeDirectorySync{}
	rt := &catalogRuntime{providers: map[string]*providerSync{}, dir: fake,
		dirStatus: model.CatalogStatus{LastError: "HTTP 503"}}
	rt.ctx, rt.cancel = context.WithCancel(context.Background())
	sent := make(chan tea.Msg, 4)
	rt.send = func(m tea.Msg) { sent <- m }
	rt.startRuns()
	if s, _, _ := fake.counts(); s != 1 {
		t.Fatalf("start started the directory %d times", s)
	}
	if st := rt.syncStatus(); st[radioDirectoryProvider].LastError != "HTTP 503" || len(st) != 1 {
		t.Errorf("syncStatus() = %+v, want the directory's stored status", st)
	}

	rt.notifyDirectory(directory.SyncEvent{Started: true})
	failed := errors.New("down")
	rt.notifyDirectory(directory.SyncEvent{Err: failed})
	want := []model.CatalogSyncMsg{
		{Provider: radioDirectoryProvider, Phase: model.CatalogSyncStarted},
		{Provider: radioDirectoryProvider, Phase: model.CatalogSyncFinished, Err: failed},
	}
	for _, w := range want {
		if got := <-sent; got != w {
			t.Errorf("sent %+v, want %+v", got, w)
		}
	}

	rt.close()
	if _, _, c := fake.counts(); c != 1 {
		t.Errorf("close closed the directory %d times", c)
	}
}

// openCatalog opens the directory under the data folder, with automatic
// refresh as configured, and does not start it: nothing is requested.
func TestOpenCatalogOpensTheRadioDirectory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_MUSIC_DIR", filepath.Join(home, "none"))
	t.Setenv("DDSONIC_CONFIG_DIR", filepath.Join(home, "config"))
	rp := radio.New(radio.Options{Country: radio.CountryDeclined})
	rt := openCatalog(nil, rp, config.Config{})
	t.Cleanup(rt.close)
	if rt.dir == nil || rt.dirStore == nil {
		t.Fatal("the radio directory did not open")
	}
	path, _ := appdir.RadioDirectoryDBPath()
	if filepath.Dir(path) != filepath.Join(home, ".local", "share", "ddsonic") {
		t.Errorf("directory database at %s", path)
	}
	if st := rt.syncStatus()[radioDirectoryProvider]; !st.LastSuccess.IsZero() || st.LastError != "" {
		t.Errorf("a new directory's status = %+v, want none", st)
	}

	if rt := openCatalog(nil, nil, config.Config{}); rt.dir != nil {
		rt.close()
		t.Error("the directory opened without radio")
	}
}

// ddsonic, Omakase V §4. The directory is current while its automatic
// refresh is not yet due: imported, not failing, its period not past. Off,
// never imported, failing or due, it is not.
func TestRadioDirectoryCurrent(t *testing.T) {
	now := time.Now()
	ok := directory.Status{Generation: 1, CheckedAt: now.Add(-time.Hour), Seed: 1}
	for _, tt := range []struct {
		name   string
		st     directory.Status
		period time.Duration
		want   bool
	}{
		{"checked an hour ago, daily", ok, 24 * time.Hour, true},
		{"refresh off", ok, 0, false},
		{"due", ok, 30 * time.Minute, false},
		{"never imported", directory.Status{Seed: 1}, 24 * time.Hour, false},
		{"failing", directory.Status{Generation: 1, CheckedAt: now.Add(-time.Hour), Seed: 1, Failure: "HTTP 503", Failures: 1, FailedAt: now}, 24 * time.Hour, false},
	} {
		if got := radioDirectoryCurrent(tt.st, tt.period, now); got != tt.want {
			t.Errorf("%s: current = %v, want %v", tt.name, got, tt.want)
		}
	}
}

// With radio on, a directory that cannot open is still listed, as
// unavailable; with radio off it is not listed at all.
func TestUnopenedRadioDirectoryIsUnavailable(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_MUSIC_DIR", filepath.Join(home, "none"))
	t.Setenv("DDSONIC_CONFIG_DIR", filepath.Join(home, "config"))
	path, err := appdir.RadioDirectoryDBPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(path, 0o700); err != nil { // a folder where the database goes
		t.Fatal(err)
	}
	rt := openCatalog(nil, radio.New(radio.Options{Country: radio.CountryDeclined}), config.Config{})
	t.Cleanup(rt.close)
	if rt.dir != nil {
		t.Fatal("the directory opened over a folder")
	}
	if st, ok := rt.syncStatus()[radioDirectoryProvider]; !ok || !st.Unavailable {
		t.Errorf("syncStatus()[directory] = %+v, %v; want unavailable", st, ok)
	}
	off := openCatalog(nil, nil, config.Config{})
	t.Cleanup(off.close)
	if _, ok := off.syncStatus()[radioDirectoryProvider]; ok {
		t.Error("the directory is listed with radio off")
	}
}
