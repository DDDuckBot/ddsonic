package player

// ddsonic: the evidence the player publishes with a stream title. A title
// carries the pipeline that reported it, the playback generation that
// pipeline was installed under, its path and a per-pipeline revision, read
// as one value. Synthetic WAV radio over httptest with ICY metadata; no live
// station.

import (
	"net/http"
	"testing"
	"time"
)

func waitEvidence(t *testing.T, p *Player, ok func(StreamTitleEvidence) bool, what string) StreamTitleEvidence {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		e := p.StreamTitleEvidence()
		if ok(e) {
			return e
		}
		if time.Now().After(deadline) {
			t.Fatalf("StreamTitleEvidence() = %+v, want %s", e, what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// playingAtGeneration starts station A for generation 1, as the UI does, and
// waits until its first title is published.
func playingAtGeneration(t *testing.T) (*Player, *icyStation, StreamTitleEvidence) {
	t.Helper()
	p, _ := newModelPlayer(t, r12BufferMs, 2, 0, false)
	t.Cleanup(p.Stop)
	a := newIcyStation(t, readFixture(t, "a.wav"), false, http.StatusOK)
	a.send("Artist A - First Song", 1)
	p.SetPlaybackGeneration(1)
	if err := p.PlayAtForGeneration(a.url(), 0, 0, 1); err != nil {
		t.Fatal(err)
	}
	e := waitEvidence(t, p, func(e StreamTitleEvidence) bool { return e.Title == "Artist A - First Song" }, "A's first title")
	return p, a, e
}

// startAtGeneration starts station b for generation gen in the background and
// returns the channel that reports the start's result.
func startAtGeneration(t *testing.T, p *Player, b *icyStation, gen uint64) chan error {
	t.Helper()
	p.SetPlaybackGeneration(gen)
	done := make(chan error, 1)
	go func() { done <- p.PlayAtForGeneration(b.url(), 0, 0, gen) }()
	return done
}

func TestStreamTitleEvidenceNamesThePlayingPipeline(t *testing.T) {
	_, a, e := playingAtGeneration(t)
	if e.Generation != 1 || e.Path != a.url() || !e.Installed || e.Pipeline == 0 || e.Revision == 0 {
		t.Errorf("A playing: evidence = %+v, want generation 1, A's path, installed, a pipeline and a revision", e)
	}
}

// A song station A reports while B connects is never published as B's: the
// pending start publishes nothing installed, and once B plays, A's pipeline
// and generation are gone from the evidence.
func TestStreamTitleEvidenceOfALateOldSongIsNotTheNewStations(t *testing.T) {
	p, a, ea := playingAtGeneration(t)
	b := newIcyStation(t, readFixture(t, "b.wav"), true, http.StatusOK)
	done := startAtGeneration(t, p, b, 2)
	<-b.connecting

	a.send("Artist A - Late Song", 1)
	a.send("", 2)
	time.Sleep(200 * time.Millisecond) // A's reader parses it while B connects
	if e := p.StreamTitleEvidence(); e.Installed || e.Title != "" || e.Pipeline == ea.Pipeline {
		t.Errorf("while B connects, evidence = %+v, want a pending start with no title", e)
	}

	b.send("Artist B - Opening Song", 1)
	b.send("", 4)
	close(b.hold)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	e := waitEvidence(t, p, func(e StreamTitleEvidence) bool { return e.Title != "" }, "B's title")
	if e.Generation != 2 || e.Path != b.url() || !e.Installed || e.Pipeline == ea.Pipeline || e.Title != "Artist B - Opening Song" {
		t.Errorf("B playing: evidence = %+v, want B's own title under generation 2", e)
	}
}

// The evidence names the path the start was asked for, not the address a
// source resolver turned it into, so it can be matched to the request.
func TestStreamTitleEvidenceNamesTheRequestedPathOfAResolvedSource(t *testing.T) {
	p, _ := newModelPlayer(t, r12BufferMs, 2, 0, false)
	t.Cleanup(p.Stop)
	a := newIcyStation(t, readFixture(t, "a.wav"), false, http.StatusOK)
	a.send("Artist A - First Song", 1)
	p.RegisterSourceResolver("synthetic://", func(string) (ResolvedSource, error) {
		return ResolvedSource{URL: a.url()}, nil
	})
	p.SetPlaybackGeneration(1)
	if err := p.PlayAtForGeneration("synthetic://station/a", 0, 0, 1); err != nil {
		t.Fatal(err)
	}
	e := waitEvidence(t, p, func(e StreamTitleEvidence) bool { return e.Title != "" }, "A's title")
	if e.Path != "synthetic://station/a" || e.Generation != 1 || !e.Installed {
		t.Errorf("evidence = %+v, want the requested path under generation 1", e)
	}
}

// When B fails to start, A plays on and its titles are shown again, but
// under A's own pipeline and generation, never B's.
func TestStreamTitleEvidenceAfterAFailedSwitchIsTheOldStations(t *testing.T) {
	p, a, ea := playingAtGeneration(t)
	b := newIcyStation(t, nil, false, http.StatusServiceUnavailable)
	if err := <-startAtGeneration(t, p, b, 2); err == nil {
		t.Fatal("the start of an unavailable station succeeded")
	}
	a.send("Artist A - Next Song", 1)
	a.send("", 2)
	e := waitEvidence(t, p, func(e StreamTitleEvidence) bool { return e.Title == "Artist A - Next Song" }, "A's next title")
	if e.Pipeline != ea.Pipeline || e.Generation != 1 || e.Path != a.url() || e.Revision <= ea.Revision {
		t.Errorf("after B failed: evidence = %+v, want A's pipeline under generation 1 with a later revision", e)
	}
}

// B reporting the same text as A is still B's title: its own pipeline,
// generation and revision.
func TestStreamTitleEvidenceOfTheSameTitleOnTheNextStationIsItsOwn(t *testing.T) {
	p, _, ea := playingAtGeneration(t)
	b := newIcyStation(t, readFixture(t, "b.wav"), false, http.StatusOK)
	b.send("Artist A - First Song", 1)
	b.send("", 4)
	if err := <-startAtGeneration(t, p, b, 2); err != nil {
		t.Fatal(err)
	}
	e := waitEvidence(t, p, func(e StreamTitleEvidence) bool { return e.Generation == 2 && e.Title != "" }, "B's title")
	if e.Pipeline == ea.Pipeline || e.Path != b.url() || e.Title != ea.Title {
		t.Errorf("B playing: evidence = %+v, want B's pipeline with the same text", e)
	}
}

// A gapless swap installs the preloaded pipeline before the UI names its
// generation, so its evidence names none and matches no request.
func TestStreamTitleEvidenceAfterAGaplessSwapNamesNoGeneration(t *testing.T) {
	p := newTestPlayer()
	p.SetPlaybackGeneration(1)
	next := p.newStreamTitleSlotFor("https://next.example/stream")
	next.set("Artist B - Preloaded Song")
	p.nextPipeline = &trackPipeline{gaplessToken: 1, title: next, path: "https://next.example/stream"}
	p.handleGaplessSwap(1)
	e := p.StreamTitleEvidence()
	if e.Pipeline != next.id || !e.Installed || e.Generation != 0 || e.Path != "https://next.example/stream" || e.Title != "Artist B - Preloaded Song" {
		t.Errorf("after the gapless swap: evidence = %+v, want the next pipeline, installed, with no generation", e)
	}
}

// A start that installed and was then superseded never shows its title over
// its successor's. B installs for generation 2 and is held as it returns;
// C installs and shows for generation 3; when B then returns, the evidence
// still names C, and C's later titles are still published.
func TestStreamTitleEvidenceOfASupersededInstallIsNeverShown(t *testing.T) {
	p, _, ea := playingAtGeneration(t)
	b := newIcyStation(t, readFixture(t, "b.wav"), false, http.StatusOK)
	b.send("Artist B - Opening Song", 1)
	b.send("", 4)
	c := newIcyStation(t, readFixture(t, "a.wav"), false, http.StatusOK)
	c.send("Artist C - Opening Song", 1)

	bInstalled, releaseB := make(chan struct{}), make(chan struct{})
	testHookAfterInstall = func(tp *trackPipeline) {
		if tp.path == b.url() {
			close(bInstalled)
			<-releaseB
		}
	}
	t.Cleanup(func() { testHookAfterInstall = nil })

	doneB := startAtGeneration(t, p, b, 2)
	<-bInstalled
	if err := <-startAtGeneration(t, p, c, 3); err != nil {
		t.Fatal(err)
	}
	ec := waitEvidence(t, p, func(e StreamTitleEvidence) bool { return e.Title == "Artist C - Opening Song" }, "C's title")
	close(releaseB)
	if err := <-doneB; err != nil {
		t.Fatal(err)
	}
	if e := p.StreamTitleEvidence(); e.Pipeline != ec.Pipeline || e.Generation != 3 || !e.Installed {
		t.Fatalf("after superseded B returned: evidence = %+v, want C's (%+v)", e, ec)
	}
	c.send("Artist C - Next Song", 1)
	c.send("", 4)
	e := waitEvidence(t, p, func(e StreamTitleEvidence) bool { return e.Title == "Artist C - Next Song" }, "C's next title")
	if e.Pipeline != ec.Pipeline || e.Pipeline == ea.Pipeline || e.Generation != 3 || e.Path != c.url() || !e.Installed {
		t.Errorf("C playing: evidence = %+v, want C's pipeline under generation 3", e)
	}
}
