package player

// ddsonic: the now-playing poller (NTS, FIP) belongs to the pipeline that is
// p.current. Fake in-process feeds stand in for the providers; the stations
// are synthetic WAV radio over httptest. No live provider is called.

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const fakeFeedInterval = 5 * time.Millisecond

// fakeFeed is one station's now-playing API: it counts its fetches.
type fakeFeed struct {
	name    string
	fetches atomic.Int64
}

func (f *fakeFeed) fetch(ctx context.Context) (string, error) {
	n := f.fetches.Add(1)
	return fmt.Sprintf("%s - Poll %d", f.name, n), nil
}

// registerFakeFeeds makes the player poll feeds[url] for a station at url.
func registerFakeFeeds(p *Player, feeds map[string]*fakeFeed) {
	p.RegisterStreamMetadataResolver(func(url string) (func(context.Context) (string, error), time.Duration, bool) {
		f, ok := feeds[url]
		if !ok {
			return nil, 0, false
		}
		return f.fetch, fakeFeedInterval, true
	})
}

func waitFetches(t *testing.T, f *fakeFeed, atLeast int64, what string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for f.fetches.Load() < atLeast {
		if time.Now().After(deadline) {
			t.Fatalf("%s: %d fetches, want at least %d", what, f.fetches.Load(), atLeast)
		}
		time.Sleep(time.Millisecond)
	}
}

// silentStation is a station with no ICY titles of its own.
func silentStation(t *testing.T, fixture string) *icyStation {
	s := newIcyStation(t, readFixture(t, fixture), false, http.StatusOK)
	s.send("", 8)
	return s
}

// holdInstallOf holds the install of the station at url as it returns, after
// it has released its locks, until the returned release is called.
func holdInstallOf(t *testing.T, url string) (installed <-chan struct{}, release func()) {
	in, rel := make(chan struct{}), make(chan struct{})
	testHookAfterInstall = func(tp *trackPipeline) {
		if tp.path == url {
			close(in)
			<-rel
		}
	}
	t.Cleanup(func() { testHookAfterInstall = nil })
	return in, func() { close(rel) }
}

// A start that installed and was then superseded never restarts its poller
// over its successor's. B installs for generation 2 and is held as it
// returns; C installs for generation 3 and polls; when B returns, C's feed is
// still polled and shown, and B's is not polled again.
func TestPollerOfASupersededInstallNeverReplacesItsSuccessors(t *testing.T) {
	p, _, _ := playingAtGeneration(t)
	b, c := silentStation(t, "b.wav"), silentStation(t, "a.wav")
	fb, fc := &fakeFeed{name: "Artist B"}, &fakeFeed{name: "Artist C"}
	registerFakeFeeds(p, map[string]*fakeFeed{b.url(): fb, c.url(): fc})
	bInstalled, releaseB := holdInstallOf(t, b.url())

	doneB := startAtGeneration(t, p, b, 2)
	<-bInstalled
	if err := <-startAtGeneration(t, p, c, 3); err != nil {
		t.Fatal(err)
	}
	waitFetches(t, fc, 1, "C's feed after C installed")
	releaseB()
	if err := <-doneB; err != nil {
		t.Fatal(err)
	}

	bAfter, cAfter := fb.fetches.Load(), fc.fetches.Load()
	waitFetches(t, fc, cAfter+10, "C's feed after superseded B returned")
	if got := fb.fetches.Load(); got != bAfter {
		t.Errorf("replaced B's feed was fetched %d more times after B returned, want 0", got-bAfter)
	}
	e := waitEvidence(t, p, func(e StreamTitleEvidence) bool {
		return strings.HasPrefix(e.Title, "Artist C - Poll ") && e.Title != fmt.Sprintf("Artist C - Poll %d", cAfter)
	}, "a later title from C's feed")
	if e.Generation != 3 || e.Path != c.url() || !e.Installed {
		t.Errorf("C playing: evidence = %+v, want C under generation 3", e)
	}
}

// A start that installed and was then stopped never starts its poller after
// the stop: B installs and is held as it returns, Stop runs, and when B
// returns its feed is not polled again.
func TestPollerOfAStoppedInstallNeverRestarts(t *testing.T) {
	p, _, _ := playingAtGeneration(t)
	b := silentStation(t, "b.wav")
	fb := &fakeFeed{name: "Artist B"}
	registerFakeFeeds(p, map[string]*fakeFeed{b.url(): fb})
	bInstalled, releaseB := holdInstallOf(t, b.url())

	doneB := startAtGeneration(t, p, b, 2)
	<-bInstalled
	p.Stop()
	stopped := fb.fetches.Load()
	releaseB()
	if err := <-doneB; err != nil {
		t.Fatal(err)
	}
	time.Sleep(40 * fakeFeedInterval)
	if got := fb.fetches.Load(); got != stopped {
		t.Errorf("stopped B's feed was fetched %d more times after Stop, want 0", got-stopped)
	}
}

// A gapless swap replaces p.current, so the replaced pipeline's poller stops
// with it. The swap starts none: resolver-backed streams are live radio,
// never preloaded as a gapless next track.
func TestPollerOfThePipelineAGaplessSwapReplacesStops(t *testing.T) {
	p := newTestPlayer()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p.metaCancel = cancel // the playing radio's poller
	p.nextPipeline = &trackPipeline{gaplessToken: 1, title: p.newStreamTitleSlotFor("https://next.example/track")}
	p.handleGaplessSwap(1)
	if ctx.Err() == nil {
		t.Error("the replaced pipeline's poller is still running after the gapless swap")
	}
}
