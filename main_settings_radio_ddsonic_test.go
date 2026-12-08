package main

// ddsonic (#318): Settings → Music Sources → Radio, as main wires it, over
// the runtime's real directory store and an in-memory export transport;
// nothing leaves the process. Opening Settings and changing Automatic
// Refresh send nothing, and the change moves the running directory
// schedule at once; Refresh Now is the runtime's own refresh of the
// directory, the one r asks for.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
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

// startSettingsHome starts the runtime over a private data folder, with
// the default weekly automatic refresh, and the library as main wires it
// (Settings included, Automatic Refresh saved to config.toml and applied
// to the running schedule), open at Settings → Music Sources → Radio.
func startSettingsHome(t *testing.T) *signInHome {
	t.Helper()
	rp := radio.New(radio.Options{Country: radio.CountryDeclined})
	rt := openCatalog(nil, rp, config.Config{Ddsonic: config.DdsonicConfig{RadioDirectoryRefresh: config.DefaultRadioDirectoryRefresh}})
	t.Cleanup(rt.close)
	h := &signInHome{t: t, rt: rt, msgs: make(chan tea.Msg, 64)}
	rt.send = func(msg tea.Msg) { h.msgs <- msg }
	rt.startRuns()
	h.m = model.New(idleEngine{}, playlist.New(), nil, "", nil, nil, config.SaveFunc{})
	h.m.SetLibrary(library.Root(library.Sources{Radio: rp, RadioDirectory: rt.radioDirectory(), Settings: true}))
	h.m.SetRadioRefreshSetting(config.DefaultRadioDirectoryRefresh, rt.radioRefreshSaver(config.SaveRadioDirectoryRefresh))
	rt.configure(&h.m)
	h.send(tea.WindowSizeMsg{Width: 110, Height: 32})
	for range 12 {
		if strings.Contains(h.screen(), "> Settings") {
			break
		}
		h.press("j")
	}
	h.open("Settings")
	h.open("Music Sources")
	h.open("Radio")
	return h
}

func TestSettingsRadioRefreshesOnlyWhenAsked(t *testing.T) {
	export := &fakeExport{t: t}
	useFakeExport(t, export)
	h := startSettingsHome(t)
	h.want("Settings → Radio", []string{"Automatic Refresh", "Weekly", "Refresh Now", "Not downloaded yet"})

	if got := h.rt.dir.(*directory.Syncer).Period(); got != config.DefaultRadioDirectoryRefresh {
		t.Fatalf("running schedule %v at start, want weekly", got)
	}

	// Changing Automatic Refresh saves [radio] directory_refresh, moves
	// the running schedule, and requests nothing.
	for _, step := range []struct {
		show, saved string
		period      time.Duration
	}{
		{"Every 2 weeks", `"336h"`, 14 * 24 * time.Hour},
		{"Monthly", `"720h"`, 30 * 24 * time.Hour},
		{"Manual only", `"off"`, 0},
	} {
		h.press("enter")
		h.want("after a change", []string{"Automatic Refresh", step.show})
		data, err := os.ReadFile(filepath.Join(os.Getenv("DDSONIC_CONFIG_DIR"), "config.toml"))
		if err != nil || !strings.Contains(string(data), "[radio]\ndirectory_refresh = "+step.saved) {
			t.Fatalf("config.toml = %q, %v; want [radio] directory_refresh = %s", data, err, step.saved)
		}
		if got := h.rt.dir.(*directory.Syncer).Period(); got != step.period {
			t.Fatalf("%s: running schedule %v, want %v", step.show, got, step.period)
		}
	}
	time.Sleep(50 * time.Millisecond)
	if n := len(export.sent()); n != 0 {
		t.Fatalf("%d requests from opening Settings and changing a row", n)
	}

	// Refresh Now is the runtime's refresh of the directory.
	h.press("j", "enter")
	if err := h.directoryRefreshEnds(); err != nil {
		t.Fatalf("the refresh failed: %v", err)
	}
	if n := len(export.sent()); n != 1 {
		t.Fatalf("Refresh Now made %d requests, want 1", n)
	}
	h.want("after Refresh Now", []string{"Refresh Now", "Checked just now"})
}

// directoryRefreshEnds delivers the runtime's messages until the
// directory's refresh ends, returning its error.
func (h *signInHome) directoryRefreshEnds() error {
	h.t.Helper()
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

// A period that cannot be saved does not reach the running schedule either.
func TestSettingsRadioFailedSaveKeepsTheSchedule(t *testing.T) {
	useFakeExport(t, &fakeExport{t: t})
	h := startSettingsHome(t)
	save := h.rt.radioRefreshSaver(func(time.Duration) error { return errors.New("disk full") })
	if err := save(24 * time.Hour); err == nil {
		t.Fatal("the failed save was not reported")
	}
	if got := h.rt.dir.(*directory.Syncer).Period(); got != config.DefaultRadioDirectoryRefresh {
		t.Errorf("running schedule %v after a failed save, want it kept weekly", got)
	}
}
