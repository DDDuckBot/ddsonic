package main

// ddsonic: production wiring of practical radio artwork (#38): the
// broadcaster's image and the station favicon are guarded Refs, which
// artworkLoader fetches only through the any-public-host guard, never
// through the ordinary artwork client or a proxy; the favicon comes from
// the imported Radio Browser directory, for a track whose directory entry
// it is. Synthetic directory, loopback only; nothing leaves the host.

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/bjarneo/cliamp/artwork"
	"github.com/bjarneo/cliamp/external/radio"
	radiodir "github.com/bjarneo/cliamp/external/radio/directory"
	"github.com/bjarneo/cliamp/playlist"
)

// kittyCache sets a terminal that draws images and a temporary cache.
func kittyCache(t *testing.T) {
	t.Helper()
	for _, k := range []string{"TERM", "TMUX", "KITTY_WINDOW_ID", "TERM_PROGRAM"} {
		t.Setenv(k, "")
	}
	t.Setenv("TERM", "xterm-kitty")
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	clearProxyEnv(t)
}

// A guarded Ref goes through the guard: a loopback image is refused with
// nothing received, and with a proxy configured it is refused without
// reaching the proxy. An ordinary Ref to the same server still loads.
func TestArtworkLoaderGuardsRadioRefs(t *testing.T) {
	kittyCache(t)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Write(pngBytes(t))
	}))
	defer srv.Close()
	load := artworkLoader(true)
	if load == nil {
		t.Fatal("no loader")
	}
	u := srv.URL + "/now.png"
	if _, err := load(context.Background(), artwork.GuardedURLRef(u)); !errors.Is(err, artwork.ErrRefused) {
		t.Fatalf("guarded loopback image: %v, want refused", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("the loopback server received %d requests", hits.Load())
	}
	// Any host name is approved: one that does not resolve (offline, and
	// .invalid) fails resolving, not refused for its host or for want of a
	// guard.
	if _, err := load(context.Background(), artwork.GuardedURLRef("https://art.invalid/now.png")); err == nil || errors.Is(err, artwork.ErrRefused) {
		t.Fatalf("guarded image on an unlisted host: %v, want a resolution failure", err)
	}
	if _, err := load(context.Background(), artwork.URLRef(u)); err != nil || hits.Load() != 1 {
		t.Fatalf("ordinary image: %v after %d requests, want it loaded", err, hits.Load())
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	var accepted atomic.Int32
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			accepted.Add(1)
			c.Close()
		}
	}()
	t.Setenv("ALL_PROXY", "http://"+ln.Addr().String())
	if _, err := artworkLoader(true)(context.Background(), artwork.GuardedURLRef("https://art.example/now.png")); !errors.Is(err, artwork.ErrRefused) {
		t.Errorf("guarded image through a proxy: %v, want refused", err)
	}
	if accepted.Load() != 0 {
		t.Errorf("the proxy received %d connections", accepted.Load())
	}
}

// pngBytes is a small benign PNG.
func pngBytes(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// faviconExport is a gzip directory export: station i+1 streams from
// https://<i+1>.example/live with favicons[i].
func faviconExport(t *testing.T, favicons ...string) *bytes.Reader {
	t.Helper()
	var rows []map[string]any
	for i, fav := range favicons {
		rows = append(rows, map[string]any{
			"stationuuid": fmt.Sprintf("00000000-0000-4000-8000-%012x", i+1), "name": fmt.Sprintf("Station %d", i+1),
			"url_stream": fmt.Sprintf("https://%d.example/live", i+1), "url_homepage": "", "url_favicon": fav,
			"tags": "", "iso_3166_1": "SE", "iso_3166_2": nil, "iso_639": nil, "geo_lat": nil, "geo_long": nil,
		})
	}
	raw, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	w.Write(raw)
	w.Close()
	return bytes.NewReader(b.Bytes())
}

// A station's favicon is its directory entry's, for a track carrying the
// entry's UUID and stream; anything else has none.
func TestDirectoryFavicon(t *testing.T) {
	ctx := context.Background()
	store, err := radiodir.Open(ctx, filepath.Join(t.TempDir(), "radio-directory.db"), radiodir.Options{MinStations: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if _, err := store.Replace(ctx, faviconExport(t, "https://img.example/1.png", "", "data:image/png;base64,AAAA"), radiodir.Source{}); err != nil {
		t.Fatal(err)
	}
	st1, ok, err := store.Station(ctx, "00000000-0000-4000-8000-000000000001")
	if err != nil || !ok {
		t.Fatalf("setup: %v, %v", ok, err)
	}
	st2, _, _ := store.Station(ctx, "00000000-0000-4000-8000-000000000002")
	st3, _, _ := store.Station(ctx, "00000000-0000-4000-8000-000000000003")
	lookup := directoryFavicon(store)

	other := radio.DirectoryTrack(st1)
	other.Path = "https://elsewhere.example/live"
	other.ProviderMeta["radio.url"] = other.Path
	noUUID := radio.DirectoryTrack(st1)
	delete(noUUID.ProviderMeta, "radio.uuid")
	unknown := radio.DirectoryTrack(st1)
	unknown.ProviderMeta["radio.uuid"] = "00000000-0000-4000-8000-0000000000ff"
	for name, tt := range map[string]struct {
		track playlist.Track
		want  string
	}{
		"its entry":      {radio.DirectoryTrack(st1), "https://img.example/1.png"},
		"no favicon":     {radio.DirectoryTrack(st2), ""},
		"inline favicon": {radio.DirectoryTrack(st3), ""},
		"another stream": {other, ""},
		"no uuid":        {noUUID, ""},
		"unknown uuid":   {unknown, ""},
		"not a station":  {playlist.Track{Path: "https://1.example/live"}, ""},
	} {
		got, err := lookup(ctx, tt.track)
		if err != nil || got != tt.want {
			t.Errorf("%s: %q, %v; want %q", name, got, err, tt.want)
		}
	}

	if (&catalogRuntime{}).stationFavicons() != nil {
		t.Error("no directory: a favicon lookup")
	}
	if (&catalogRuntime{dirStore: store}).stationFavicons() == nil {
		t.Error("an open directory: no favicon lookup")
	}
}
