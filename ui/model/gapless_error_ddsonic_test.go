package model

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/bjarneo/cliamp/history"
	"github.com/bjarneo/cliamp/player"
	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/ui"
)

// scrobbleProv records playback-complete reports.
type scrobbleProv struct {
	plainProv
	scrobbles chan scrobbleReport
}

type scrobbleReport struct {
	path              string
	elapsed, duration time.Duration
}

func (p *scrobbleProv) CanReportPlayback(playlist.Track) bool { return true }
func (p *scrobbleProv) ReportNowPlaying(playlist.Track, time.Duration, bool) error {
	return nil
}
func (p *scrobbleProv) ReportScrobble(t playlist.Track, elapsed, duration time.Duration, _ bool) error {
	p.scrobbles <- scrobbleReport{t.Path, elapsed, duration}
	return nil
}

var errOldSourceLost = errors.New("source lost")

type gaplessRig struct {
	m      Model
	engine *playbackFakeEngine
	store  *history.Store
	prov   *scrobbleProv
}

func newGaplessRig(t *testing.T, tracks ...playlist.Track) *gaplessRig {
	t.Helper()
	engine := &playbackFakeEngine{playing: true}
	pl := playlist.New()
	pl.Replace(tracks)
	pl.SetIndex(0)
	r := &gaplessRig{
		engine: engine,
		store:  history.NewAt(filepath.Join(t.TempDir(), "history.toml")),
		prov:   &scrobbleProv{scrobbles: make(chan scrobbleReport, 4)},
	}
	r.m = Model{
		player:       engine,
		playlist:     pl,
		historyStore: r.store,
		providers:    []ProviderEntry{{Key: "p", Name: "P", Provider: r.prov}},
		vis:          ui.NewVisualizer(float64(engine.SampleRate())),
	}
	r.m.SetVisualizer("none")
	return r
}

func (r *gaplessRig) tick() {
	updated, _ := r.m.Update(tickMsg(time.Now()))
	r.m = updated.(Model)
}

func (r *gaplessRig) scrobble(t *testing.T) scrobbleReport {
	t.Helper()
	select {
	case got := <-r.prov.scrobbles:
		return got
	case <-time.After(2 * time.Second):
		t.Fatal("no playback-complete report")
		return scrobbleReport{}
	}
}

func (r *gaplessRig) historyPaths(t *testing.T) []string {
	t.Helper()
	entries, err := r.store.Recent(10)
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, e := range entries {
		paths = append(paths, e.Track.Path)
	}
	return paths
}

var (
	oldTrack  = playlist.Track{Artist: "Band", Title: "Old", Path: "/music/old.flac", DurationSecs: 180}
	nextTrack = playlist.Track{Artist: "Band", Title: "Next", Path: "/music/next.flac", DurationSecs: 200}
	lastTrack = playlist.Track{Artist: "Band", Title: "Last", Path: "/music/last.flac", DurationSecs: 60}
)

// The regression: the old track fails while the preloaded next one is
// already audible. The queue moves on as before, but the failure is shown
// against the old track, and it is reported played only as far as it got.
func TestGaplessAdvanceReportsTheOldTracksFailure(t *testing.T) {
	r := newGaplessRig(t, oldTrack, nextTrack)
	r.engine.gaplessAdvanced = true
	r.engine.lastPlayedFinished = player.FinishedTrack{
		Path: oldTrack.Path, Elapsed: 144 * time.Second, Duration: 180 * time.Second, Err: errOldSourceLost,
	}

	r.tick()

	if got := r.m.playlist.Index(); got != 1 {
		t.Fatalf("playlist index = %d, want the gapless advance to 1", got)
	}
	if track, _ := r.m.currentPlaybackTrack(); track.Path != nextTrack.Path {
		t.Fatalf("current track = %q, want %q", track.Path, nextTrack.Path)
	}
	if !errors.Is(r.m.err, errOldSourceLost) {
		t.Fatalf("shown error = %v, want the old track's failure", r.m.err)
	}
	if msg := r.m.err.Error(); !strings.Contains(msg, "Band - Old") || strings.Contains(msg, "Next") {
		t.Fatalf("shown error = %q, want it named for the old track only", msg)
	}
	if got := r.historyPaths(t); len(got) != 1 || got[0] != nextTrack.Path {
		t.Fatalf("history = %v, want only the started next track", got)
	}
	want := scrobbleReport{oldTrack.Path, 144 * time.Second, 180 * time.Second}
	if got := r.scrobble(t); got != want {
		t.Fatalf("playback-complete report = %+v, want %+v (the elapsed time it reached)", got, want)
	}
}

// A clean end stays a normal transition: no error, reported fully played,
// and an earlier error is cleared as before.
func TestGaplessAdvanceKeepsNormalEndReporting(t *testing.T) {
	for _, tc := range []struct {
		name     string
		finished player.FinishedTrack
	}{
		{"clean end", player.FinishedTrack{Path: oldTrack.Path, Elapsed: 180 * time.Second, Duration: 180 * time.Second}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newGaplessRig(t, oldTrack, nextTrack)
			r.m.err = errors.New("earlier boundary error")
			r.engine.gaplessAdvanced = true
			r.engine.lastPlayedFinished = tc.finished

			r.tick()

			if r.m.err != nil {
				t.Fatalf("shown error = %v, want none after a normal end", r.m.err)
			}
			if got := r.m.playlist.Index(); got != 1 {
				t.Fatalf("playlist index = %d, want 1", got)
			}
			want := scrobbleReport{oldTrack.Path, 180 * time.Second, 180 * time.Second}
			if got := r.scrobble(t); got != want {
				t.Fatalf("playback-complete report = %+v, want %+v", got, want)
			}
		})
	}
}

// Detached playback (a track played outside the queue) keeps returning to
// the queue's current track, and the failure is shown for the detached one.
func TestDetachedGaplessAdvanceReportsTheDetachedTracksFailure(t *testing.T) {
	detached := playlist.Track{Artist: "Guest", Title: "Detached", Path: "/music/detached.flac", DurationSecs: 100}
	r := newGaplessRig(t, oldTrack, nextTrack)
	r.m.setPlaybackTrack(detached)
	r.m.detachPlaybackTrack()
	r.engine.gaplessAdvanced = true
	r.engine.lastPlayedFinished = player.FinishedTrack{
		Path: detached.Path, Elapsed: 10 * time.Second, Duration: 100 * time.Second, Err: errOldSourceLost,
	}

	r.tick()

	if got := r.m.playlist.Index(); got != 0 {
		t.Fatalf("playlist index = %d, want the queue's current track (0) resumed", got)
	}
	if r.m.playbackDetached {
		t.Fatal("playback still detached after the transition")
	}
	if track, _ := r.m.currentPlaybackTrack(); track.Path != oldTrack.Path {
		t.Fatalf("current track = %q, want the queue's %q", track.Path, oldTrack.Path)
	}
	if !errors.Is(r.m.err, errOldSourceLost) || !strings.Contains(r.m.err.Error(), "Guest - Detached") {
		t.Fatalf("shown error = %v, want the detached track's failure", r.m.err)
	}
	if got := r.historyPaths(t); len(got) != 1 || got[0] != oldTrack.Path {
		t.Fatalf("history = %v, want only the resumed queue track", got)
	}
}

// When the next track fails as soon as it starts, its own failure still
// surfaces: it is not taken for the old track's, and it is not hidden by the
// transition.
func TestNextTrackFailingImmediatelyStaysObservable(t *testing.T) {
	errNextFailed := errors.New("next failed")
	r := newGaplessRig(t, oldTrack, lastTrack)
	r.engine.gaplessAdvanced = true
	r.engine.lastPlayedFinished = player.FinishedTrack{
		Path: oldTrack.Path, Elapsed: 30 * time.Second, Duration: 180 * time.Second, Err: errOldSourceLost,
	}
	// The next track already failed and drained before this tick.
	r.engine.streamErr = errNextFailed
	r.engine.drained = true

	r.tick()
	if !errors.Is(r.m.err, errOldSourceLost) || errors.Is(r.m.err, errNextFailed) {
		t.Fatalf("shown error = %v, want the old track's own failure on the transition tick", r.m.err)
	}
	if r.engine.stopCalls != 0 {
		t.Fatal("the transition tick also drained the next track")
	}

	r.tick()
	if !errors.Is(r.m.err, errNextFailed) {
		t.Fatalf("shown error = %v, want the next track's failure", r.m.err)
	}
	if r.engine.stopCalls == 0 || r.engine.playing {
		t.Fatal("the failed last track did not end the queue")
	}
	if got := r.historyPaths(t); len(got) != 1 || got[0] != lastTrack.Path {
		t.Fatalf("history = %v, want only the started next track", got)
	}
}

// Any terminal error is the old track's failure, however close to its end:
// it is shown, and the report carries the true elapsed time for the existing
// 50% rule to judge. (#330 F2 review B1)
func TestGaplessAdvanceReportsEveryOutgoingError(t *testing.T) {
	podcast := playlist.Track{Artist: "Show", Title: "Episode", Path: "https://example.invalid/episode.mp3", DurationSecs: 1800}
	for _, tc := range []struct {
		name     string
		track    playlist.Track
		finished player.FinishedTrack
		shown    string
		want     scrobbleReport
	}{
		{
			"0.9 s before an exact length", oldTrack,
			player.FinishedTrack{Path: oldTrack.Path, Elapsed: 179100 * time.Millisecond, Duration: 180 * time.Second, Err: errOldSourceLost},
			"Band - Old",
			scrobbleReport{oldTrack.Path, 179100 * time.Millisecond, 180 * time.Second},
		},
		{
			"past an understated length hint", podcast,
			player.FinishedTrack{Path: podcast.Path, Elapsed: 35 * time.Minute, Duration: 30 * time.Minute, Err: errOldSourceLost},
			"Show - Episode",
			scrobbleReport{podcast.Path, 35 * time.Minute, 30 * time.Minute},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newGaplessRig(t, tc.track, nextTrack)
			r.engine.gaplessAdvanced = true
			r.engine.lastPlayedFinished = tc.finished

			r.tick()

			if !errors.Is(r.m.err, errOldSourceLost) || !strings.Contains(r.m.err.Error(), tc.shown) {
				t.Fatalf("shown error = %v, want the old track's failure named %q", r.m.err, tc.shown)
			}
			if got := r.m.playlist.Index(); got != 1 {
				t.Fatalf("playlist index = %d, want 1", got)
			}
			if got := r.scrobble(t); got != tc.want {
				t.Fatalf("playback-complete report = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// An error before half the track still reaches the existing 50% rule with
// its true elapsed time, so no playback-complete report is made.
func TestGaplessAdvanceErrorBeforeHalfIsNotReportedPlayed(t *testing.T) {
	r := newGaplessRig(t, oldTrack, nextTrack)
	r.engine.gaplessAdvanced = true
	r.engine.lastPlayedFinished = player.FinishedTrack{
		Path: oldTrack.Path, Elapsed: 60 * time.Second, Duration: 180 * time.Second, Err: errOldSourceLost,
	}

	r.tick()

	if !errors.Is(r.m.err, errOldSourceLost) {
		t.Fatalf("shown error = %v, want the old track's failure", r.m.err)
	}
	select {
	case got := <-r.prov.scrobbles:
		t.Fatalf("playback-complete report = %+v for a track that failed at a third", got)
	case <-time.After(100 * time.Millisecond):
	}
}

// When nothing follows in the queue (it changed after the preload was armed),
// the queue still ends, and the old track's failure is still shown.
// (#330 F2 review N1)
func TestGaplessAdvanceWithNoNextTrackShowsTheFailure(t *testing.T) {
	r := newGaplessRig(t, oldTrack)
	r.engine.gaplessAdvanced = true
	r.engine.lastPlayedFinished = player.FinishedTrack{
		Path: oldTrack.Path, Elapsed: 144 * time.Second, Duration: 180 * time.Second, Err: errOldSourceLost,
	}

	r.tick()

	if r.engine.stopCalls == 0 || r.engine.playing {
		t.Fatal("the queue did not end")
	}
	if !errors.Is(r.m.err, errOldSourceLost) || !strings.Contains(r.m.err.Error(), "Band - Old") {
		t.Fatalf("shown error = %v, want the old track's failure", r.m.err)
	}
	want := scrobbleReport{oldTrack.Path, 144 * time.Second, 180 * time.Second}
	if got := r.scrobble(t); got != want {
		t.Fatalf("playback-complete report = %+v, want %+v", got, want)
	}
}
