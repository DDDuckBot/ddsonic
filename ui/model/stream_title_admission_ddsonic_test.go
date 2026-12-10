package model

// ddsonic: a stream title is admitted, as the input to any station-dependent
// decision, only from the player's evidence for the request the UI started
// and saw start. The display copy (m.streamTitle) is presentation and is not
// admission. The engine's evidence is set by hand as the player publishes it;
// synthetic stations, no network.

import (
	"errors"
	"testing"

	"github.com/bjarneo/cliamp/player"
	"github.com/bjarneo/cliamp/playlist"
	"github.com/bjarneo/cliamp/ui"
)

// synthStation is a directory station whose stream address differs from its
// station URL, as a wrapper station's does.
func synthStation(name string) playlist.Track {
	return playlist.Track{
		Title: name, Path: "https://" + name + ".example/stream", Stream: true, Realtime: true,
		ProviderMeta: map[string]string{"radio.name": name, "radio.url": "https://" + name + ".example/station"},
	}
}

func newAdmissionModel(engine *playbackFakeEngine, tracks ...playlist.Track) Model {
	pl := playlist.New()
	pl.Add(tracks...)
	pl.SetIndex(0)
	m := Model{player: engine, playlist: pl, vis: ui.NewVisualizer(float64(engine.SampleRate()))}
	m.SetVisualizer("none")
	return m
}

// start plays track and returns the model and the start's result message,
// not yet delivered.
func start(t *testing.T, m Model, track playlist.Track) (Model, streamPlayedMsg) {
	t.Helper()
	msg := streamPlayedFrom(t, m.playTrack(track))
	return m, msg
}

func deliverStart(m Model, msg streamPlayedMsg) Model {
	updated, _ := m.Update(msg)
	return updated.(Model)
}

// installed is the evidence the player publishes for a pipeline installed
// for path under gen, its title revision rev: a title change moves both
// revisions.
func installed(pipeline, gen uint64, path string, rev uint64, title string) player.StreamTitleEvidence {
	return player.StreamTitleEvidence{Pipeline: pipeline, Installed: true, Generation: gen, Path: path, Revision: rev, TitleRevision: rev, Title: title}
}

// playingStation starts track and delivers its success, with the player
// publishing title for it as pipeline.
func playingStation(t *testing.T, m Model, engine *playbackFakeEngine, track playlist.Track, pipeline uint64, title string) Model {
	t.Helper()
	m, msg := start(t, m, track)
	m = deliverStart(m, msg)
	engine.titleEvidence = installed(pipeline, m.requests.stream, track.Path, 1, title)
	return m
}

func wantAdmitted(t *testing.T, m Model, station string, pipeline, rev uint64, title string) admittedStreamTitle {
	t.Helper()
	got, ok := m.admitStreamTitle()
	want := admittedStreamTitle{station: station, gen: m.requests.stream, pipeline: pipeline, rev: rev, titleRev: rev, title: title}
	if !ok || got != want {
		t.Fatalf("admitStreamTitle() = %+v, %v; want %+v, true", got, ok, want)
	}
	return got
}

func wantNotAdmitted(t *testing.T, m Model, when string) {
	t.Helper()
	if got, ok := m.admitStreamTitle(); ok {
		t.Fatalf("%s: admitStreamTitle() = %+v, true; want nothing admitted", when, got)
	}
}

// Positive control: the station's own installed title, once its start has
// succeeded, is admitted under the station URL of the request.
func TestStreamTitleAdmittedForTheStartedStation(t *testing.T) {
	a := synthStation("alpha")
	engine := &playbackFakeEngine{}
	m := playingStation(t, newAdmissionModel(engine, a), engine, a, 11, "Artist A - First Song")
	wantAdmitted(t, m, "https://alpha.example/station", 11, 1, "Artist A - First Song")
}

// While B's start is pending nothing is admitted: not A's title, still
// shown, nor B's own before its success reaches the UI.
func TestStreamTitleNotAdmittedWhileTheNextStationIsPending(t *testing.T) {
	a, b := synthStation("alpha"), synthStation("bravo")
	engine := &playbackFakeEngine{}
	m := playingStation(t, newAdmissionModel(engine, a, b), engine, a, 11, "Artist A - First Song")
	genA := m.requests.stream

	m, msgB := start(t, m, b)
	wantNotAdmitted(t, m, "B pending, A's title still published")
	engine.titleEvidence = installed(11, genA, a.Path, 2, "Artist A - Late Song")
	wantNotAdmitted(t, m, "B pending, A's next song")
	engine.titleEvidence = installed(12, m.requests.stream, b.Path, 1, "Artist B - Opening Song")
	wantNotAdmitted(t, m, "B installed before its success reached the UI")

	m = deliverStart(m, msgB)
	wantAdmitted(t, m, "https://bravo.example/station", 12, 1, "Artist B - Opening Song")
}

// When B fails to start, A plays on and its title is published again, but
// nothing is admitted for the failed request, even when the text is the
// failed station's name.
func TestStreamTitleNotAdmittedAfterAFailedStart(t *testing.T) {
	a, b := synthStation("alpha"), synthStation("bravo")
	engine := &playbackFakeEngine{}
	m := playingStation(t, newAdmissionModel(engine, a, b), engine, a, 11, "Artist A - First Song")
	genA := m.requests.stream

	m, msgB := start(t, m, b)
	msgB.err = errors.New("synthetic: station unavailable")
	m = deliverStart(m, msgB)
	engine.titleEvidence = installed(11, genA, a.Path, 1, "Artist A - First Song")
	wantNotAdmitted(t, m, "B failed, A's title restored")
	engine.titleEvidence = installed(11, genA, a.Path, 2, "bravo")
	wantNotAdmitted(t, m, "B failed, A's next song is B's name")
}

// A song A reports late, after B has started, is not admitted; B's is.
func TestStreamTitleNotAdmittedForALateSongOfThePreviousStation(t *testing.T) {
	a, b := synthStation("alpha"), synthStation("bravo")
	engine := &playbackFakeEngine{}
	m := playingStation(t, newAdmissionModel(engine, a, b), engine, a, 11, "Artist A - First Song")
	genA := m.requests.stream
	m = playingStation(t, m, engine, b, 12, "Artist B - Opening Song")

	engine.titleEvidence = installed(11, genA, a.Path, 2, "Artist A - Late Song")
	wantNotAdmitted(t, m, "A's late song while B plays")
	engine.titleEvidence = installed(12, m.requests.stream, b.Path, 2, "Artist B - Second Song")
	wantAdmitted(t, m, "https://bravo.example/station", 12, 2, "Artist B - Second Song")
}

// The same text on B, or on A again after returning to it, is admitted only
// from the playing request's own pipeline, never from the old one's evidence.
func TestStreamTitleWithTheSameTextIsAdmittedOnlyFromItsOwnRequest(t *testing.T) {
	a, b := synthStation("alpha"), synthStation("bravo")
	const same = "Artist X - Shared Song"
	engine := &playbackFakeEngine{}
	m := playingStation(t, newAdmissionModel(engine, a, b), engine, a, 11, same)
	genA := m.requests.stream
	first := wantAdmitted(t, m, "https://alpha.example/station", 11, 1, same)

	m = playingStation(t, m, engine, b, 12, same)
	onB := wantAdmitted(t, m, "https://bravo.example/station", 12, 1, same)
	if onB == first {
		t.Fatal("B's title was admitted as A's")
	}

	m, msgA := start(t, m, a) // back to A
	engine.titleEvidence = installed(11, genA, a.Path, 1, same)
	wantNotAdmitted(t, m, "returning to A, pending, A's old pipeline")
	m = deliverStart(m, msgA)
	wantNotAdmitted(t, m, "back on A, A's old pipeline")
	engine.titleEvidence = installed(13, m.requests.stream, a.Path, 1, same)
	if again := wantAdmitted(t, m, "https://alpha.example/station", 13, 1, same); again == first {
		t.Fatal("the return to A admitted the first visit's title")
	}
}

// A late success for an older start cannot mark the current one started.
func TestStreamTitleNotAdmittedOnAStaleStartSuccess(t *testing.T) {
	a, b := synthStation("alpha"), synthStation("bravo")
	engine := &playbackFakeEngine{}
	m := newAdmissionModel(engine, a, b)
	m, msgA := start(t, m, a)
	m, _ = start(t, m, b)
	m = deliverStart(m, msgA)
	engine.titleEvidence = installed(12, m.requests.stream, b.Path, 1, "Artist B - Opening Song")
	wantNotAdmitted(t, m, "after A's stale success, B still pending")
}

// The display copy is presentation: it is unchanged by admission, and it
// admits nothing by itself.
func TestStreamTitleDisplayIsNotAdmission(t *testing.T) {
	a, b := synthStation("alpha"), synthStation("bravo")
	engine := &playbackFakeEngine{}
	m := playingStation(t, newAdmissionModel(engine, a, b), engine, a, 11, "Artist A - First Song")
	genA := m.requests.stream
	m, _ = start(t, m, b)
	engine.titleEvidence = installed(11, genA, a.Path, 2, "Artist A - Late Song")
	m.streamTitle = "Artist A - Late Song"
	wantNotAdmitted(t, m, "B pending with A's song displayed")
}

// Evidence under the current generation for another path is not the
// request's.
func TestStreamTitleNotAdmittedForAnotherPathUnderTheSameGeneration(t *testing.T) {
	a := synthStation("alpha")
	engine := &playbackFakeEngine{}
	m := playingStation(t, newAdmissionModel(engine, a), engine, a, 11, "Artist A - First Song")
	engine.titleEvidence = installed(11, m.requests.stream, "https://other.example/stream", 1, "Artist A - First Song")
	wantNotAdmitted(t, m, "the generation's evidence for another path")
}
