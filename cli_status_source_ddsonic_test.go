package main

// ddsonic (Homeward §17, #274): ddsonic status names the source of the
// media playing or paused, as the player's SRC row does, from the snapshot
// the player already sends. Stopped, or a source the player does not know,
// prints no Source line. status --json is the snapshot as before.

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/bjarneo/cliamp/internal/appdir"
	"github.com/bjarneo/cliamp/ipc"
)

// serveSnapshot answers state.get with snap on a loopback socket in a
// synthetic config directory, which it returns.
func serveSnapshot(t *testing.T, snap ipc.RuntimeSnapshot) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "dd")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	setConfigDirEnv(t, map[string]string{appdir.ConfigDirEnv: dir, "HOME": t.TempDir()})
	srv, err := ipc.NewServer(ipc.DefaultSocketPath())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = srv.Close() })
	srv.SetV2Dispatcher(ipc.V2DispatcherFunc(func(_ context.Context, req ipc.V2Request) (ipc.V2Result, *ipc.V2Error) {
		if req.Method != "state.get" {
			return ipc.V2Result{}, &ipc.V2Error{Code: ipc.V2ErrorCodeNotFound, Message: "not found"}
		}
		s := snap
		return ipc.V2Result{Snapshot: &s}, nil
	}))
	return dir
}

func TestBinaryStatusNamesTheSourceOfWhatIsPlaying(t *testing.T) {
	bin := builtDdsonic(t)
	spotify := &ipc.TrackInfo{Title: "Synthetic Song", Artist: "Synthetic Artist", Path: "/m/a.flac",
		ProviderMeta: map[string]string{appdir.Name + ".source": "spotify"}}
	station := &ipc.TrackInfo{Title: "Synthetic FM", Path: "https://radio.invalid/live", Stream: true, Realtime: true}
	unknown := &ipc.TrackInfo{Title: "Synthetic URL", Path: "https://example.invalid/a.mp3", Stream: true}
	for _, tc := range []struct {
		name   string
		snap   ipc.RuntimeSnapshot
		source string // "" for no Source line
	}{
		{"playing", ipc.RuntimeSnapshot{State: "playing", Track: spotify}, "Spotify"},
		{"paused", ipc.RuntimeSnapshot{State: "paused", Track: spotify}, "Spotify"},
		{"playing a station", ipc.RuntimeSnapshot{State: "playing", Track: station}, "Radio"},
		{"stopped", ipc.RuntimeSnapshot{State: "stopped", Track: spotify}, ""},
		{"an unknown source", ipc.RuntimeSnapshot{State: "playing", Track: unknown}, ""},
		{"no track", ipc.RuntimeSnapshot{State: "playing"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := serveSnapshot(t, tc.snap)
			stdout, stderr, exit := runDdsonic(t, bin, dir, "status")
			if exit != 0 || stderr != "" {
				t.Fatalf("status = exit %d, stderr %q", exit, stderr)
			}
			lines := strings.Split(stdout, "\n")
			if lines[0] != "State: "+tc.snap.State {
				t.Errorf("status starts %q, want the state first", lines[0])
			}
			got := strings.Count(stdout, "Source:")
			switch {
			case tc.source == "" && got != 0:
				t.Errorf("status names a source:\n%s", stdout)
			case tc.source != "" && (got != 1 || !strings.Contains(stdout, "\nSource: "+tc.source+"\n")):
				t.Errorf("status lacks \"Source: %s\":\n%s", tc.source, stdout)
			}
			if tc.source != "" && tc.snap.Track.Artist != "" &&
				!strings.Contains(stdout, "Artist: "+tc.snap.Track.Artist+"\nSource: "+tc.source+"\n") {
				t.Errorf("Source does not follow Artist:\n%s", stdout)
			}
		})
	}
}

// status --json is the machine contract: the snapshot as the player sent it,
// byte for byte as at the start of this work (362ed83d3), the library's
// record inside provider_meta included, with no source field added.
func TestBinaryStatusJSONIsUnchanged(t *testing.T) {
	bin := builtDdsonic(t)
	track := &ipc.TrackInfo{Title: "Synthetic Song", Path: "spotify:track:synthetic",
		ProviderMeta: map[string]string{appdir.Name + ".source": "local"}}
	dir := serveSnapshot(t, ipc.RuntimeSnapshot{State: "playing", Track: track, Volume: -6})
	stdout, stderr, exit := runDdsonic(t, bin, dir, "status", "--json")
	if exit != 0 || stderr != "" {
		t.Fatalf("status --json = exit %d, stderr %q", exit, stderr)
	}
	if stdout != statusJSONAtStart {
		t.Errorf("status --json =\n%s\nwant\n%s", stdout, statusJSONAtStart)
	}
	var got struct {
		Source *string `json:"source"`
		Track  struct {
			Source *string `json:"source"`
		} `json:"track"`
	}
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		t.Fatalf("status --json is not JSON: %v\n%s", err, stdout)
	}
	if got.Source != nil || got.Track.Source != nil {
		t.Errorf("status --json carries a source field:\n%s", stdout)
	}
}

// statusJSONAtStart is status --json for the snapshot above, as the start
// commit printed it.
const statusJSONAtStart = `{
  "ok": true,
  "state": "playing",
  "track": {
    "title": "Synthetic Song",
    "path": "spotify:track:synthetic",
    "provider_meta": {
      "ddsonic.source": "local"
    }
  },
  "volume": -6
}
`
