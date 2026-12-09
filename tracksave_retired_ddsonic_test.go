package main

// ddsonic: Track Save was retired. "remote call save" says so without
// dialing, the IPC registries no longer offer "save", a "save" sent over the
// socket is refused before any runtime sees it, and the headless daemon has
// no save left to run. Nothing is copied anywhere.

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/bjarneo/cliamp/internal/appdir"
	"github.com/bjarneo/cliamp/ipc"
)

// saveRetiredConfigDir is a config folder whose socket path fits the limit even
// under a long TMPDIR (see TestCommandsReportAnOverlongSocketPath).
func saveRetiredConfigDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "dd")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	home := t.TempDir()
	setConfigDirEnv(t, map[string]string{"DDSONIC_CONFIG_DIR": dir, "HOME": home})
	return home
}

func TestRemoteCallSaveSaysRetiredWithoutAPlayer(t *testing.T) {
	home := saveRetiredConfigDir(t)
	for _, args := range [][]string{
		{"remote", "call", "save"},
		{"remote", "call", "--wait", "save"},
		{"remote", "call", "--params", "{}", " save "},
	} {
		err := ddsonicApp().Run(context.Background(), append([]string{appdir.Name}, args...))
		if !errors.Is(err, errTrackSaveRetired) {
			t.Errorf("%q = %v, want the retirement", args, err)
		}
		if err != nil && strings.Contains(err.Error(), "not running") {
			t.Errorf("%q hid the retirement behind the socket: %v", args, err)
		}
	}
	// Other operations still go to the player, which is not running.
	err := ddsonicApp().Run(context.Background(), []string{appdir.Name, "remote", "call", "lyrics"})
	if err == nil || errors.Is(err, errTrackSaveRetired) || !strings.Contains(err.Error(), "is not running") {
		t.Errorf("remote call lyrics = %v, want not running", err)
	}
	if _, err := os.Stat(filepath.Join(home, "Music")); !os.IsNotExist(err) {
		t.Errorf("a Music folder appeared (stat: %v)", err)
	}
}

func TestRemoteCallSaveSendsNothingToAPlayer(t *testing.T) {
	saveRetiredConfigDir(t)
	ln, err := net.Listen("unix", ipc.DefaultSocketPath())
	if err != nil {
		t.Fatal(err)
	}
	var accepted atomic.Int32
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			accepted.Add(1)
			_ = conn.Close()
		}
	}()
	err = ddsonicApp().Run(context.Background(), []string{appdir.Name, "remote", "call", "save"})
	_ = ln.Close()
	<-done
	if !errors.Is(err, errTrackSaveRetired) {
		t.Errorf("remote call save = %v, want the retirement", err)
	}
	if n := accepted.Load(); n != 0 {
		t.Errorf("remote call save connected %d times, want none", n)
	}
}

func TestIPCRegistriesDoNotOfferSave(t *testing.T) {
	for name, ops := range map[string]*ipc.OperationRegistry{
		"default": ipc.DefaultOperationRegistry(),
		"ddsonic": ddsonicOperations(),
	} {
		if op, ok := ops.Lookup("save"); ok {
			t.Errorf("%s registry offers %#v", name, op)
		}
		// The adjacent operations stay.
		for _, keep := range []string{"url.load", "lyrics", "playlist.add", "provider.favorite", "queue"} {
			if _, ok := ops.Lookup(keep); !ok {
				t.Errorf("%s registry lost %q", name, keep)
			}
		}
	}
}

// A "save" sent over the socket, as an operation or as a method, is refused
// by the server with the protocol's answer for what it does not offer, and
// never reaches the runtime.
func TestIPCServerRefusesSave(t *testing.T) {
	saveRetiredConfigDir(t)
	srv, err := ipc.NewServer(ipc.DefaultSocketPath())
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	var dispatched atomic.Int32
	srv.SetV2Dispatcher(ipc.V2DispatcherFunc(func(context.Context, ipc.V2Request) (ipc.V2Result, *ipc.V2Error) {
		dispatched.Add(1)
		return ipc.V2Result{}, nil
	}))
	srv.SetOperationRegistry(ddsonicOperations())

	for _, tt := range []struct {
		req  ipc.V2Request
		code string
	}{
		{ipc.V2Request{Method: "operation.submit", Operation: "save", Params: json.RawMessage(`{}`)}, ipc.V2ErrorCodeUnknownOperation},
		{ipc.V2Request{Method: "save"}, ipc.V2ErrorCodeInvalidRequest},
	} {
		tt.req.ID = json.RawMessage(`"t"`)
		resp, err := ipc.SendV2(ipc.DefaultSocketPath(), tt.req)
		if err != nil {
			t.Fatal(err)
		}
		if resp.OK || resp.Error == nil || resp.Error.Code != tt.code {
			t.Errorf("%+v answered %+v, want %s", tt.req, resp, tt.code)
		}
	}
	resp, err := ipc.SendV2(ipc.DefaultSocketPath(), ipc.V2Request{ID: json.RawMessage(`"t"`), Method: "capabilities"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(resp.Result), `"save"`) {
		t.Errorf("capabilities advertise save: %s", resp.Result)
	}
	if n := dispatched.Load(); n != 0 {
		t.Errorf("the runtime saw %d requests, want none", n)
	}
}

// The headless daemon has no save: the operation's job fails as
// unavailable, and nothing is copied.
func TestDaemonV2HasNoSave(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	d, engine := newDaemonV2TestDaemon()
	d.control = make(chan any, 1)
	jobs := ipc.NewJobStore()
	dispatcher := newDaemonV2Dispatcher(d, jobs)
	result, protocolErr := dispatcher.DispatchV2(context.Background(), ipc.V2Request{Operation: "save"})
	if protocolErr != nil {
		t.Fatal(protocolErr)
	}
	if result.Job == nil {
		t.Fatalf("result = %#v, want a job", result)
	}
	drainDaemonControl(t, d)
	job, ok := jobs.Get(result.Job.ID)
	if !ok || job.State != ipc.JobFailed || job.Error == nil || job.Error.Code != ipc.V2ErrorCodeUnavailable {
		t.Fatalf("job = %#v, found=%v", job, ok)
	}
	if !engine.playing || d.playlist.Len() != 2 {
		t.Errorf("save changed playback or the playlist")
	}
	if _, err := os.Stat(filepath.Join(home, "Music")); !os.IsNotExist(err) {
		t.Errorf("a Music folder appeared (stat: %v)", err)
	}
}
