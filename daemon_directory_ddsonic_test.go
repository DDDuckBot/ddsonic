package main

// ddsonic (#297): headless directory lookups run off the control loop. The
// fake provider stands in for Radio Browser; nothing here uses the network.

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/ipc"
	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/ui/model"
)

// fakeLookupCall is one call the fake directory received.
type fakeLookupCall struct {
	id      string
	ctx     context.Context
	release chan []playlist.Track // the lookup's answer; close for an error
}

// fakeDirectory is a provider whose TracksContext, search and catalog calls
// wait until the test answers them or their context ends.
type fakeDirectory struct {
	calls chan *fakeLookupCall
}

func newFakeDirectory() *fakeDirectory {
	return &fakeDirectory{calls: make(chan *fakeLookupCall, 8)}
}

func (*fakeDirectory) Name() string { return "Radio" }
func (*fakeDirectory) Playlists() ([]playlist.PlaylistInfo, error) {
	return []playlist.PlaylistInfo{{ID: "c:0", Name: "Station"}}, nil
}
func (*fakeDirectory) Tracks(string) ([]playlist.Track, error) {
	return nil, errors.New("plain Tracks must not be used for a directory lookup")
}

func (f *fakeDirectory) wait(ctx context.Context, id string) ([]playlist.Track, error) {
	call := &fakeLookupCall{id: id, ctx: ctx, release: make(chan []playlist.Track, 1)}
	f.calls <- call
	select {
	case tracks, ok := <-call.release:
		if !ok {
			return nil, errors.New("directory unavailable")
		}
		return tracks, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func (f *fakeDirectory) TracksContext(ctx context.Context, id string) ([]playlist.Track, error) {
	return f.wait(ctx, id)
}

func (f *fakeDirectory) SearchDirectoryContext(ctx context.Context, query string) ([]playlist.Track, error) {
	return f.wait(ctx, "search:"+query)
}

func (f *fakeDirectory) LoadCatalogPageContext(ctx context.Context, offset, limit int) (int, error) {
	tracks, err := f.wait(ctx, "catalog")
	return len(tracks), err
}

func (f *fakeDirectory) nextCall(t *testing.T) *fakeLookupCall {
	t.Helper()
	select {
	case call := <-f.calls:
		return call
	case <-time.After(5 * time.Second):
		t.Fatal("the directory lookup did not start")
		return nil
	}
}

func newDirectoryDaemon(t *testing.T) (*daemon, *fakeDirectory, *ipc.JobStore, ipc.V2Dispatcher) {
	t.Helper()
	d, _ := newDaemonV2TestDaemon()
	d.control = make(chan any, daemonControlQueueCapacity)
	dir := newFakeDirectory()
	d.providers = []model.ProviderEntry{{Key: "radio", Name: "Radio", Provider: dir}}
	jobs := ipc.NewJobStore()
	return d, dir, jobs, newDaemonV2Dispatcher(d, jobs)
}

func submitJob(t *testing.T, dispatcher ipc.V2Dispatcher, operation, params string) string {
	t.Helper()
	result, protocolErr := dispatcher.DispatchV2(context.Background(), ipc.V2Request{Operation: operation, Params: json.RawMessage(params)})
	if protocolErr != nil {
		t.Fatal(protocolErr)
	}
	if result.Job == nil {
		t.Fatalf("%s returned no job", operation)
	}
	return result.Job.ID
}

// handleNext runs the next control message, failing if the loop would be
// held longer than a control step should take.
func handleNext(t *testing.T, d *daemon) {
	t.Helper()
	var message any
	select {
	case message = <-d.control:
	case <-time.After(5 * time.Second):
		t.Fatal("no control message arrived")
	}
	done := make(chan struct{})
	go func() {
		d.handleMessage(message)
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("control loop held by %T", message)
	}
}

func jobState(t *testing.T, jobs *ipc.JobStore, id string) ipc.Job {
	t.Helper()
	job, ok := jobs.Get(id)
	if !ok {
		t.Fatalf("job %s not found", id)
	}
	return job
}

func TestDaemonDirectoryLookupLeavesControlLoopFreeAndCancelReachesIt(t *testing.T) {
	d, dir, jobs, dispatcher := newDirectoryDaemon(t)

	lookupJob := submitJob(t, dispatcher, "provider.tracks", `{"provider":"radio","playlist":"p:0"}`)
	handleNext(t, d) // takes up the job and must return while the lookup waits
	call := dir.nextCall(t)
	if call.id != "p:0" {
		t.Fatalf("lookup id = %q", call.id)
	}

	// An unrelated control and a tick proceed while the lookup is pending.
	volumeJob := submitJob(t, dispatcher, "volume", `{"value":-20}`)
	handleNext(t, d)
	if job := jobState(t, jobs, volumeJob); job.State != ipc.JobSucceeded {
		t.Fatalf("volume job = %#v while a lookup was pending", job)
	}
	d.tick()
	if job := jobState(t, jobs, lookupJob); job.State != ipc.JobRunning {
		t.Fatalf("lookup job = %s, want running", job.State)
	}

	// Cancelling the job (job.cancel) reaches the lookup.
	if err := jobs.Cancel(lookupJob); err != nil {
		t.Fatal(err)
	}
	select {
	case <-call.ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("job cancellation did not reach the lookup")
	}
	handleNext(t, d) // the lookup's result returns to the loop and is dropped
	if job := jobState(t, jobs, lookupJob); job.State != ipc.JobCanceled {
		t.Fatalf("lookup job = %s, want canceled", job.State)
	}
}

func TestDaemonDirectoryLoadCommitsOnTheControlLoop(t *testing.T) {
	d, dir, jobs, dispatcher := newDirectoryDaemon(t)
	before := d.playlist.Revision()

	loadJob := submitJob(t, dispatcher, "provider.load", `{"provider":"radio","playlist":"p:1"}`)
	handleNext(t, d)
	call := dir.nextCall(t)
	call.release <- []playlist.Track{{Path: "https://example.com/station", Title: "Station", Stream: true, Realtime: true}}

	// The answer is in, but nothing changes until the loop takes it up.
	var message any
	select {
	case message = <-d.control:
	case <-time.After(5 * time.Second):
		t.Fatal("the lookup's result did not return to the control loop")
	}
	if d.playlist.Revision() != before || jobState(t, jobs, loadJob).State != ipc.JobRunning {
		t.Fatal("the load committed off the control loop")
	}
	d.handleMessage(message)

	job := jobState(t, jobs, loadJob)
	if job.State != ipc.JobSucceeded {
		t.Fatalf("load job = %#v", job)
	}
	var response ipc.Response
	if err := json.Unmarshal(job.Result, &response); err != nil {
		t.Fatal(err)
	}
	if response.Total != 1 || response.Playlist != "p:1" || len(response.Tracks) != 1 {
		t.Fatalf("load response = %#v", response)
	}
	if d.playlist.Len() != 1 || d.loadedPlaylist != "radio:p:1" {
		t.Fatalf("playlist len=%d loaded=%q", d.playlist.Len(), d.loadedPlaylist)
	}
	if job.Snapshot == nil || job.Snapshot.Total != 1 {
		t.Fatalf("snapshot = %#v", job.Snapshot)
	}
}

func TestDaemonDirectoryLoadSupersededByANewerLoadNeverCommits(t *testing.T) {
	d, dir, jobs, dispatcher := newDirectoryDaemon(t)

	first := submitJob(t, dispatcher, "provider.load", `{"provider":"radio","playlist":"p:0"}`)
	handleNext(t, d)
	firstCall := dir.nextCall(t)

	second := submitJob(t, dispatcher, "provider.load", `{"provider":"radio","playlist":"p:1"}`)
	handleNext(t, d)
	secondCall := dir.nextCall(t)

	select {
	case <-firstCall.ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("a newer load did not cancel the older lookup")
	}
	handleNext(t, d) // the older lookup's (cancelled) result
	secondCall.release <- []playlist.Track{{Path: "https://example.com/two", Title: "Two", Stream: true}}
	handleNext(t, d)

	if job := jobState(t, jobs, first); job.State != ipc.JobCanceled {
		t.Fatalf("superseded load = %s, want canceled", job.State)
	}
	if job := jobState(t, jobs, second); job.State != ipc.JobSucceeded {
		t.Fatalf("newer load = %#v", job)
	}
	if d.loadedPlaylist != "radio:p:1" || d.playlist.Len() != 1 {
		t.Fatalf("loaded=%q len=%d", d.loadedPlaylist, d.playlist.Len())
	}
}

func TestDaemonDirectorySearchAndCatalogRunOffTheLoop(t *testing.T) {
	d, dir, jobs, dispatcher := newDirectoryDaemon(t)

	searchJob := submitJob(t, dispatcher, "provider.search", `{"provider":"radio","query":"jazz","limit":1}`)
	handleNext(t, d)
	call := dir.nextCall(t)
	if call.id != "search:jazz" {
		t.Fatalf("search lookup = %q", call.id)
	}
	call.release <- []playlist.Track{
		{Path: "https://example.com/a", Title: "A", Stream: true},
		{Path: "https://example.com/b", Title: "B", Stream: true},
	}
	handleNext(t, d)
	job := jobState(t, jobs, searchJob)
	var response ipc.Response
	if err := json.Unmarshal(job.Result, &response); err != nil {
		t.Fatal(err)
	}
	if job.State != ipc.JobSucceeded || len(response.Tracks) != 1 || response.Tracks[0].Title != "A" || response.Total != 1 {
		t.Fatalf("search job=%s response=%#v", job.State, response)
	}

	catalogJob := submitJob(t, dispatcher, "provider.catalog", `{"provider":"radio","limit":50}`)
	handleNext(t, d)
	call = dir.nextCall(t)
	close(call.release)
	handleNext(t, d)
	if job := jobState(t, jobs, catalogJob); job.State != ipc.JobFailed || job.Error == nil || job.Error.Detail != "directory unavailable" {
		t.Fatalf("catalog job = %#v", job)
	}
}
