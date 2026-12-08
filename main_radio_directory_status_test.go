package main

// ddsonic (#297): what the library says of the radio directory's sync. It
// calls the directory cached only once an import has given it stations to
// browse; before that, Radio browses online and a failure says so alone.

import (
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/bjarneo/cliamp/config"
	"github.com/bjarneo/cliamp/external/radio"
	"github.com/bjarneo/cliamp/external/radio/directory"
	"github.com/bjarneo/cliamp/library"
	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/ui/model"
)

// failingExport answers 503 while fail is set, and is next otherwise.
type failingExport struct {
	next http.RoundTripper
	fail atomic.Bool
}

func (f *failingExport) RoundTrip(r *http.Request) (*http.Response, error) {
	if f.fail.Load() {
		return &http.Response{StatusCode: http.StatusServiceUnavailable, Header: http.Header{},
			Request: r, Body: http.NoBody}, nil
	}
	return f.next.RoundTrip(r)
}

// useFailingExport is useFakeExport, failing while the result's fail is set.
func useFailingExport(t *testing.T) *failingExport {
	t.Helper()
	export := &fakeExport{t: t}
	useFakeExport(t, export)
	f := &failingExport{next: export}
	radioDirectoryFetcher = &directory.Fetcher{Client: &http.Client{Transport: f}}
	return f
}

// startDirectoryHome starts the runtime over the data folder, with
// automatic refresh off, and the library as main wires it, open at Radio →
// Browse Stations.
func startDirectoryHome(t *testing.T) *signInHome {
	t.Helper()
	rp := radio.New(radio.Options{Country: radio.CountryDeclined})
	rt := openCatalog(nil, rp, config.Config{})
	h := &signInHome{t: t, rt: rt, msgs: make(chan tea.Msg, 64)}
	rt.send = func(msg tea.Msg) { h.msgs <- msg }
	rt.startRuns()
	h.m = model.New(idleEngine{}, playlist.New(), nil, "", nil, nil, config.SaveFunc{})
	h.m.SetLibrary(library.Root(library.Sources{Radio: rp, RadioDirectory: rt.radioDirectory()}))
	rt.configure(&h.m)
	h.send(tea.WindowSizeMsg{Width: 110, Height: 32})
	h.open("Radio")
	h.open("Browse Stations")
	return h
}

// refreshDirectory presses r and delivers the directory's sync messages
// until its refresh ends, returning its error.
func (h *signInHome) refreshDirectory() error {
	h.t.Helper()
	h.press("r")
	for {
		select {
		case msg := <-h.msgs:
			h.send(msg)
			if m, ok := msg.(model.CatalogSyncMsg); ok && m.Provider == radioDirectoryProvider && m.Phase == model.CatalogSyncFinished {
				return m.Err
			}
		case <-time.After(10 * time.Second):
			h.t.Fatal("the radio directory's refresh did not finish")
			return nil
		}
	}
}

// A first import that fails leaves Radio browsing online: the sync line
// says the sync failed, as Radio, and does not call the directory cached;
// after a restart, with no sync running, there is no sync line (Settings
// keeps the status) and still nothing cached to browse.
func TestRadioDirectoryFailureBeforeAnImportIsNotCached(t *testing.T) {
	export := useFailingExport(t)
	export.fail.Store(true)

	h := startDirectoryHome(t)
	if err := h.refreshDirectory(); err == nil {
		t.Fatal("the first import did not fail")
	}
	h.want("after a failed first import", []string{"Radio ✗ Sync failed"}, "Radio ✗ Sync failed · cached", "Radio directory", "All Stations")
	h.rt.close()

	h = startDirectoryHome(t)
	t.Cleanup(h.rt.close)
	h.want("restarted after a failed first import", []string{"Browse Stations"}, "Radio ✗ Sync failed", "All Stations")
}

// Once imported, a failed refresh keeps the last import to browse, and the
// sync line says so: Sync failed · cached. After a restart the import is
// still there to browse.
func TestRadioDirectoryFailureAfterAnImportIsCached(t *testing.T) {
	export := useFailingExport(t)

	h := startDirectoryHome(t)
	if err := h.refreshDirectory(); err != nil {
		t.Fatalf("the first import failed: %v", err)
	}
	h.want("after the first import", []string{"Radio ✓ Synced"}, "Radio directory")

	export.fail.Store(true)
	if err := h.refreshDirectory(); err == nil {
		t.Fatal("the refresh did not fail")
	}
	h.want("after a failed refresh", []string{"Radio ✗ Sync failed · cached"})
	h.rt.close()

	h = startDirectoryHome(t)
	t.Cleanup(h.rt.close)
	h.want("restarted after a failed refresh", []string{"All Stations"}, "Radio ✗ Sync failed")
}
