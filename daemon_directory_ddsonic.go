package main

// ddsonic (#297): headless directory lookups off the control loop.
//
// A v2 library job whose provider answers from a remote directory (Radio
// Browser: a country's or region's stations, a catalog page, a station
// search) would otherwise hold the control loop for the whole lookup, up to
// the directory's call budget, and stall every other control, state read and
// tick. Such a job's lookup runs in its own goroutine with the job's
// context, so job.cancel reaches the request. Its result comes back to the
// control loop, which alone checks whether the job was cancelled or a later
// control superseded it (supersedeDirectoryLoad), commits any playlist change, and finishes the job, as
// the loop does for every other job. Providers without the directory
// interfaces, and every other operation, keep the synchronous path.

import (
	"context"

	"github.com/bjarneo/cliamp/ipc"
	"github.com/bjarneo/cliamp/playlist"
	providerapi "github.com/bjarneo/cliamp/provider"
	"github.com/bjarneo/cliamp/ui/model"
)

// daemonDirectoryResult is a finished directory lookup, delivered to the
// control loop.
type daemonDirectoryResult struct {
	job    daemonV2JobRequest
	ctx    context.Context // the job's context
	params ipc.Request
	entry  model.ProviderEntry
	tracks []playlist.Track
	added  int
	err    error
	// load is the provider.load's sequence number (directoryLoadSeq), or 0.
	load uint64
}

// directoryLookup returns the off-loop lookup for params on entry, or nil
// when the request takes the synchronous path.
func directoryLookup(entry model.ProviderEntry, params ipc.Request) func(context.Context) daemonDirectoryResult {
	switch params.Cmd {
	case "provider.tracks", "provider.load":
		loader, ok := entry.Provider.(providerapi.DirectoryTracksLoader)
		if !ok {
			return nil
		}
		return func(ctx context.Context) daemonDirectoryResult {
			tracks, err := loader.TracksContext(ctx, params.Playlist)
			return daemonDirectoryResult{tracks: tracks, err: err}
		}
	case "provider.search":
		// A track searcher is searched as before (searchProvider).
		if _, ok := entry.Provider.(providerapi.Searcher); ok {
			return nil
		}
		searcher, ok := entry.Provider.(providerapi.DirectorySearcher)
		if !ok {
			return nil
		}
		fetchLimit := min(100, params.Offset+daemonSearchLimit(params.Limit))
		return func(ctx context.Context) daemonDirectoryResult {
			tracks, err := searcher.SearchDirectoryContext(ctx, params.Query)
			if len(tracks) > fetchLimit {
				tracks = tracks[:fetchLimit]
			}
			return daemonDirectoryResult{tracks: tracks, err: err}
		}
	case "provider.catalog":
		loader, ok := entry.Provider.(providerapi.DirectoryCatalogLoader)
		if !ok {
			return nil
		}
		limit := daemonCatalogLimit(params.Limit)
		return func(ctx context.Context) daemonDirectoryResult {
			added, err := loader.LoadCatalogPageContext(ctx, params.Offset, limit)
			return daemonDirectoryResult{added: added, err: err}
		}
	}
	return nil
}

func daemonSearchLimit(limit int) int {
	if limit <= 0 || limit > 100 {
		return 25
	}
	return limit
}

func daemonCatalogLimit(limit int) int {
	if limit <= 0 || limit > 200 {
		return 50
	}
	return limit
}

// startDirectoryJob takes up msg, a started job with context ctx, when it is
// a directory lookup, and reports whether it did. Runs on the control loop.
func (d *daemon) startDirectoryJob(ctx context.Context, msg daemonV2JobRequest) bool {
	params, protocolErr := daemonV2OperationRequest(msg.request)
	if protocolErr != nil {
		return false
	}
	entry, ok := d.provider(params.Provider)
	if !ok {
		return false
	}
	lookup := directoryLookup(entry, params)
	if lookup == nil {
		return false
	}
	lookupCtx := ctx
	var load uint64
	if params.Cmd == "provider.load" {
		// A newer load replaces the playlist, so the older one is stopped
		// and can no longer commit.
		d.supersedeDirectoryLoad()
		load = d.directoryLoadSeq
		var cancel context.CancelFunc
		lookupCtx, cancel = context.WithCancel(ctx)
		d.directoryLoadCancel = cancel
	}
	run := func() daemonDirectoryResult {
		result := lookup(lookupCtx)
		result.job, result.ctx, result.params, result.entry, result.load = msg, ctx, params, entry, load
		return result
	}
	if d.control == nil {
		d.finishDirectoryJob(run())
		return true
	}
	go func() { d.control <- run() }()
	return true
}

// supersedeDirectoryLoad stops the directory load in flight, if any, so it
// cannot replace the playlist or restart playback after a later control.
// Each accepted later load, live-queue change (queue, url.load, queue.*,
// track.*, playnext.* edits) and conflicting playback intent (stop, a pause or
// a toggle that pauses, next, a prev that acts) calls it once it has applied;
// rejected and no-op controls, and controls a load does not undo (volume,
// seek, play, modes), leave the load alone. Runs on the control loop.
func (d *daemon) supersedeDirectoryLoad() {
	d.directoryLoadSeq++
	if d.directoryLoadCancel != nil {
		d.directoryLoadCancel()
		d.directoryLoadCancel = nil
	}
}

// finishDirectoryJob commits a directory lookup's result and finishes its
// job. Runs on the control loop.
func (d *daemon) finishDirectoryJob(r daemonDirectoryResult) {
	jobs, jobID := r.job.jobs, r.job.jobID
	if r.load != 0 {
		if r.load != d.directoryLoadSeq {
			_ = jobs.Cancel(jobID)
			return
		}
		if d.directoryLoadCancel != nil {
			d.directoryLoadCancel()
			d.directoryLoadCancel = nil
		}
	}
	if r.ctx.Err() != nil {
		_ = jobs.Cancel(jobID)
		return
	}
	d.finishV2Job(r.ctx, jobs, jobID, d.directoryResponse(r), nil)
}

func (d *daemon) directoryResponse(r daemonDirectoryResult) ipc.Response {
	if r.err != nil {
		return ipc.Response{OK: false, Error: r.err.Error()}
	}
	params := r.params
	switch params.Cmd {
	case "provider.load":
		d.mu.Lock()
		d.playlist.Replace(r.tracks)
		d.loadedPlaylist = r.entry.Key + ":" + params.Playlist
		d.playCurrent()
		d.mu.Unlock()
		return ipc.Response{OK: true, Tracks: trackInfos(r.tracks), Playlist: params.Playlist, Total: len(r.tracks)}
	case "provider.tracks":
		page, total := daemonPage(r.tracks, params.Offset, params.Limit, 200)
		return ipc.Response{OK: true, Tracks: trackInfos(page), Playlist: params.Playlist, Total: total}
	case "provider.search":
		page, total := daemonPage(r.tracks, params.Offset, daemonSearchLimit(params.Limit), 100)
		return ipc.Response{OK: true, Tracks: trackInfos(page), Total: total}
	case "provider.catalog":
		items, err := providerPlaylistInfos(r.entry)
		if err != nil {
			return ipc.Response{OK: false, Error: err.Error()}
		}
		return ipc.Response{OK: true, Playlists: items, Total: r.added}
	}
	return ipc.Response{OK: false, Error: "unknown provider operation"}
}
